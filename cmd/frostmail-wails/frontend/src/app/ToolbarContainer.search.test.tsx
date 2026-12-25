import { act, render, screen } from "@testing-library/react";
import { beforeEach, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
});

async function setup() {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
}

it("uses the singular for one matching message, but not for zero", async () => {
  await setup();
  act(() => useUI.getState().commitSearch("signed contract"));
  expect((await screen.findByText(/^1 results?$/)).textContent).toBe("1 result");
  act(() => useUI.getState().commitSearch("zzzqqq"));
  expect(await screen.findByText("0 results")).toBeTruthy();
});

it("uses the singular for one matching contact, but not for two", async () => {
  await setup();
  act(() => useUI.getState().setModule("people"));
  await screen.findByRole("tree", { name: "Address Books" });
  act(() => useUI.getState().commitPeopleSearch("ann smith"));
  expect((await screen.findByText(/^1 results?$/)).textContent).toBe("1 result");
  act(() => useUI.getState().commitPeopleSearch("north"));
  expect(await screen.findByText("2 results")).toBeTruthy();
});
