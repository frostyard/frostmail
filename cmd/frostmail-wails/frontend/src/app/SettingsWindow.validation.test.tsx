import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { type AccountCreateParams, ErrorCode } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { RPCError } from "../rpc/transport";
import { SettingsWindow } from "./SettingsWindow";

async function setup(reject: (method: string, params: unknown) => RPCError | undefined) {
  const mock = new MockTransport(mockData({ inbox: 1 }));
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method, params) => {
    const error = reject(method, params);
    return error ? Promise.reject(error) : call(method, params);
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <SettingsWindow />
    </Session>,
  );
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Add Account" }));
  const email = screen.getByLabelText("Email Address:");
  await user.type(email, "new@x.test");
  const imap = within(screen.getByRole("group", { name: "Incoming Mail (IMAP)" }));
  const smtp = within(screen.getByRole("group", { name: "Outgoing Mail (SMTP)" }));
  const form = email.closest("form");
  if (!form) throw new Error("no account form");
  const submit = () => user.click(within(form).getByRole("button", { name: "Add Account" }));
  return { user, email, imap, smtp, submit };
}

// Like maild, reject the value that actually arrived, not a prearranged first call.
function invalidAccount(method: string, params: unknown) {
  if (method !== "account.create") return;
  const { email, imap, smtp } = params as AccountCreateParams;
  const invalid = (message: string) => new RPCError(ErrorCode.invalidParams, message);
  if (email === "") return invalid('email "" is not a bare address');
  for (const [name, server] of [
    ["imap", imap],
    ["smtp", smtp],
  ] as const) {
    if (!server) return invalid(`${name} is required for imap accounts`);
    if (server.port === 0) return invalid(`${name}.port 0 is out of range`);
    if (server.username === "") return invalid(`${name}.username is empty`);
  }
}

it.each([
  ["Email Address", "Enter your email address."],
  ["IMAP Server", "Enter the incoming mail server."],
  ["IMAP Port", "Enter a port from 1 to 65535."],
  ["IMAP User Name", "Enter your incoming mail user name."],
  ["SMTP User Name", "Enter your outgoing mail user name."],
])("shows plain-language validation at %s and lets the user fix it", async (name, message) => {
  const { user, email, imap, smtp, submit } = await setup(invalidAccount);
  const values = new Map<HTMLElement, string>([
    [email, "new@x.test"],
    [imap.getByLabelText("Server:"), "imap.x.test"],
    [imap.getByLabelText("Port:"), "993"],
    [imap.getByLabelText("User Name:"), "incoming"],
    [smtp.getByLabelText("Server:"), "smtp.x.test"],
    [smtp.getByLabelText("User Name:"), "outgoing"],
  ]);
  const label = `${name.slice(5)}:`;
  const field = name.startsWith("IMAP")
    ? imap.getByLabelText(label)
    : name.startsWith("SMTP")
      ? smtp.getByLabelText(label)
      : email;
  for (const [input, value] of values) {
    await user.clear(input);
    if (input !== field) await user.type(input, value);
  }
  await submit();
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toBe(message);
  expect(field.getAttribute("aria-invalid")).toBe("true");
  expect(field.getAttribute("aria-describedby")).toBe(alert.id);
  expect(field.nextElementSibling).toBe(alert);
  expect(document.activeElement).toBe(field);
  await user.type(field, values.get(field) ?? "");
  expect(screen.queryByRole("alert")).toBeNull();
  await submit();
  expect((await screen.findByRole("button", { name: /new@x\.test/ })).getAttribute("aria-current")).toBe("true");
});

it("keeps Find Settings on one line next to a long failure message", async () => {
  const message = "The server lookup did not finish. Check your connection or enter the server settings below.";
  const { user } = await setup((method) =>
    method === "account.discover" ? new RPCError(ErrorCode.unavailable, message) : undefined,
  );
  const button = screen.getByRole("button", { name: "Find Settings" });
  await user.click(button);
  const status = await screen.findByText(message);
  expect(status.previousElementSibling).toBe(button);
  // The button keeps its intrinsic width; the status, not the label, wraps.
  expect(button.classList.contains("shrink-0")).toBe(true);
  expect(button.classList.contains("whitespace-nowrap")).toBe(true);
  expect(status.classList.contains("wrap-anywhere")).toBe(true);
});
