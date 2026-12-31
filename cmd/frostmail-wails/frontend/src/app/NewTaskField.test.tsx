// New Task keeps its text until maild answers, in the Tasks module and Mail's
// To-Do bar. These tests use only the existing window so they also run on main.
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { today } from "../lib/calendarDates";
import { ErrorCode } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { type MockData, MockTransport } from "../rpc/mock/mock";
import { RPCError } from "../rpc/session";
import { MainWindow } from "./MainWindow";

type Placement = "tasks" | "todo";

const NO_LIST = "No task list can accept a new task.";
const createCalls = (mock: MockTransport) => mock.calls.filter((call) => call.method === "tasks.create");
const listCalls = (mock: MockTransport) =>
  mock.calls.filter(
    (call) => call.method === "account.collections" && (call.params as { kind?: string }).kind === "tasklist",
  );
const field = () => screen.getByRole("textbox", { name: "New Task" }) as HTMLInputElement;

function withoutWritableLists(readOnly: boolean): MockData {
  const data = mockData({ inbox: 3, now: new Date() });
  if (data.pim) {
    data.pim.collections = data.pim.collections
      .filter((collection) => readOnly || collection.kind !== "tasklist")
      .map((collection) =>
        readOnly && collection.kind === "tasklist" ? { ...collection, readOnly: true } : collection,
      );
  }
  data.tasks = { tasks: [], now: new Date().toISOString() };
  return data;
}

async function renderWindow(
  placement: Placement,
  data = mockData({ inbox: 3, now: new Date() }),
  connections?: MockTransport[],
) {
  const mock = connections?.[0] ?? new MockTransport(data);
  let next = 0;
  const connect = () => {
    const connection = connections ? connections[Math.min(next, connections.length - 1)] : mock;
    next += 1;
    return Promise.resolve(connection ?? mock);
  };
  useUI.setState({
    ...useUI.getInitialState(),
    module: placement === "tasks" ? "tasks" : "mail",
    todoBar: placement === "todo",
  });
  render(
    <Session connect={connect} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  if (placement === "tasks") await screen.findByRole("listbox", { name: "Today" });
  else await screen.findByRole("complementary", { name: "To-Do Bar" });
  return mock;
}

async function setup(placement: Placement, data?: MockData, connections?: MockTransport[]) {
  const mock = await renderWindow(placement, data, connections);
  await waitFor(() => expect(listCalls(mock).length).toBeGreaterThan(0));
  await act(async () => {});
  await waitFor(() => expect(field().disabled).toBe(false));
  return mock;
}

function refuseCreate(mock: MockTransport, error: Error) {
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
    if (method === "tasks.create") {
      mock.calls.push({ method, params });
      return Promise.reject(error);
    }
    return call(method, params);
  });
}

function holdCreate(mock: MockTransport) {
  const call = mock.call.bind(mock);
  let resolve!: (value: unknown) => void;
  const pending = new Promise((done) => (resolve = done));
  vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
    if (method === "tasks.create") {
      mock.calls.push({ method, params });
      return pending;
    }
    return call(method, params);
  });
  return async () => {
    await act(async () => {
      resolve({});
      await pending;
    });
  };
}

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

afterEach(() => vi.restoreAllMocks());

describe.each<Placement>(["tasks", "todo"])("New Task in %s", (placement) => {
  it("keeps the text and says why when maild refuses the create", async () => {
    const user = userEvent.setup();
    const mock = await setup(placement);
    refuseCreate(mock, new RPCError(ErrorCode.conflict, "the task list is read-only on the server"));
    const input = field();
    await user.type(input, "Call Ann{Enter}");
    await waitFor(() => expect(createCalls(mock)).toHaveLength(1));
    expect(input.value).toBe("Call Ann");
    expect((await screen.findByRole("alert")).textContent).toBe(
      "The task was not added: the task list is read-only on the server",
    );
    await act(async () => {});
    expect(createCalls(mock)).toHaveLength(1);
  });

  it("says when no list can take a task, before offering the field", async () => {
    const mock = await renderWindow(placement, withoutWritableLists(false));
    await waitFor(() => expect(listCalls(mock).length).toBeGreaterThan(0));
    await act(async () => {});
    expect(screen.queryByRole("textbox", { name: "New Task" })).toBeNull();
    expect(screen.getByText(NO_LIST)).toBeTruthy();
    expect(createCalls(mock)).toHaveLength(0);
  });

  it("also says so when every list is read-only", async () => {
    const mock = await renderWindow(placement, withoutWritableLists(true));
    await waitFor(() => expect(listCalls(mock).length).toBeGreaterThan(0));
    await act(async () => {});
    expect(screen.queryByRole("textbox", { name: "New Task" })).toBeNull();
    expect(screen.getByText(NO_LIST)).toBeTruthy();
  });

  it("holds one create through another Enter and preserves text typed while it waits", async () => {
    const user = userEvent.setup();
    const mock = await setup(placement);
    const resolve = holdCreate(mock);
    const input = field();
    await user.type(input, "Call Ann{Enter}{Enter}");
    await waitFor(() => expect(createCalls(mock)).toHaveLength(1));
    expect(input.value).toBe("Call Ann");
    await user.type(input, " after lunch{Enter}");
    expect(createCalls(mock)).toHaveLength(1);
    expect(input.value).toBe("Call Ann after lunch");
    await resolve();
    expect(input.value).toBe("Call Ann after lunch");
    expect(createCalls(mock)).toHaveLength(1);
  });

  it("ignores repeated and input-method Enter without losing the title", async () => {
    const mock = await setup(placement);
    const input = field();
    fireEvent.change(input, { target: { value: "Call Ann" } });
    fireEvent.keyDown(input, { key: "Enter", repeat: true });
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    fireEvent.keyDown(input, { key: "Enter", keyCode: 229 });
    expect(createCalls(mock)).toHaveLength(0);
    expect(input.value).toBe("Call Ann");
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(createCalls(mock)).toHaveLength(1));
  });

  it("keeps the title and unconfirmed warning through a real reconnect", async () => {
    const first = new MockTransport(mockData({ inbox: 3, now: new Date() }));
    const second = new MockTransport(mockData({ inbox: 3, now: new Date() }));
    await setup(placement, undefined, [first, second]);
    const input = field();
    fireEvent.change(input, { target: { value: "Call Ann" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(createCalls(first)).toHaveLength(1);
    act(() => first.close("network drop"));
    expect(screen.queryByRole("textbox", { name: "New Task" })).toBeNull();
    const restored = (await screen.findByRole("textbox", { name: "New Task" }, { timeout: 5000 })) as HTMLInputElement;
    expect(restored.value).toBe("Call Ann");
    expect((await screen.findByRole("alert")).textContent).toBe(
      "Frostmail couldn't confirm that the task was added. Check your tasks before adding it again: the connection closed: network drop",
    );
    expect(createCalls(second)).toHaveLength(0);
    await act(async () => {});
    expect(createCalls(second)).toHaveLength(0);
  });

  it("empties only after success and keeps the source's create parameters", async () => {
    const user = userEvent.setup();
    const mock = await setup(placement);
    const resolve = holdCreate(mock);
    const input = field();
    await user.type(input, "  Call Ann  {Enter}");
    await waitFor(() => expect(createCalls(mock)).toHaveLength(1));
    expect(input.value).toBe("  Call Ann  ");
    expect(createCalls(mock)[0]?.params).toEqual(
      placement === "tasks" ? { title: "Call Ann", due: today("UTC", new Date()) } : { title: "Call Ann" },
    );
    await resolve();
    await waitFor(() => expect(input.value).toBe(""));
    expect(document.activeElement).toBe(input);
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

it("does not flash the no-list reason or accept typing while lists load", async () => {
  const data = withoutWritableLists(false);
  const mock = new MockTransport(data);
  const call = mock.call.bind(mock);
  let release!: (value: unknown) => void;
  const pending = new Promise((resolve) => (release = resolve));
  vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
    if (method === "account.collections" && (params as { kind?: string }).kind === "tasklist") {
      mock.calls.push({ method, params });
      return pending;
    }
    return call(method, params);
  });
  useUI.setState({ ...useUI.getInitialState(), module: "tasks" });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("listbox", { name: "Today" });
  await waitFor(() => expect(listCalls(mock).length).toBeGreaterThan(0));
  expect(screen.queryByText(NO_LIST)).toBeNull();
  expect(field().disabled).toBe(true);
  await act(async () => {
    release([]);
    await pending;
  });
  expect(screen.queryByRole("textbox", { name: "New Task" })).toBeNull();
  expect(screen.getByText(NO_LIST)).toBeTruthy();
});

it("leaves Escape to Mail in the To-Do bar without clearing typed or refused text", async () => {
  const mock = await setup("todo");
  const input = field();
  fireEvent.change(input, { target: { value: "Call Ann" } });
  act(() => {
    useUI.getState().setSearchDraft("Ann");
    useUI.getState().commitSearch("Ann");
  });
  fireEvent.keyDown(input, { key: "Escape" });
  expect(input.value).toBe("Call Ann");
  expect(useUI.getState().search).toBe("");
  expect(useUI.getState().searchDraft).toBe("");

  refuseCreate(mock, new RPCError(ErrorCode.conflict, "the task list is read-only on the server"));
  fireEvent.keyDown(input, { key: "Enter" });
  await screen.findByRole("alert");
  act(() => {
    useUI.getState().setSearchDraft("Ann");
    useUI.getState().commitSearch("Ann");
  });
  fireEvent.keyDown(input, { key: "Escape" });
  expect(input.value).toBe("Call Ann");
  expect(useUI.getState().search).toBe("");
  expect(useUI.getState().searchDraft).toBe("");
  expect(screen.getByRole("alert").textContent).toBe(
    "The task was not added: the task list is read-only on the server",
  );
  expect(createCalls(mock)).toHaveLength(1);
});

it("keeps Escape as an intentional clear in Tasks", async () => {
  const mock = await setup("tasks");
  const input = field();
  fireEvent.change(input, { target: { value: "Discard this" } });
  fireEvent.keyDown(input, { key: "Escape" });
  expect(input.value).toBe("");
  expect(createCalls(mock)).toHaveLength(0);
});
