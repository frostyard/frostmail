import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { OutboxItem } from "../../rpc/gen/api";
import { OutboxStatus } from "./Outbox";

const now = new Date("2026-10-07T12:00:00Z");
const message: OutboxItem = {
  id: 1,
  accountId: 1,
  subject: "Lunch",
  to: [{ name: "Ann", address: "ann@x.test" }],
  state: "queued",
  sendAt: "2026-10-07T12:04:30Z",
  scheduled: false,
  attempts: 2,
};

function show(over: Partial<OutboxItem>) {
  return render(<OutboxStatus items={[{ ...message, ...over }]} now={now} onRetry={vi.fn()} onEdit={vi.fn()} />);
}

describe("Outbox send failures", () => {
  it.each([
    {
      name: "no TCP connection",
      error: "smtp mail.test: dial tcp 127.0.0.1:587: connect: connection refused",
      serverUnreachable: true,
      summary: "Frostmail couldn’t reach the outgoing mail server. Retrying in 5 min.",
    },
    ...(
      [
        ["SMTP 421", "smtp RCPT TO ann@x.test: SMTP error 421: Please try again later"],
        ["TLS alert", "smtp mail.test: remote error: tls: handshake failure"],
        ["keyring socket failure", "keyring: dial tcp 127.0.0.1:5555: connect: connection refused"],
      ] as const
    ).map(([name, error]) => ({
      name,
      error,
      serverUnreachable: undefined,
      summary: "Couldn’t send this message. Retrying in 5 min.",
    })),
  ])("explains a queued retry after $name and keeps the error below", ({ error, serverUnreachable, summary }) => {
    show({ error, serverUnreachable });
    expect(screen.getByText(summary).nextElementSibling).toBe(screen.getByText(error));
  });

  it.each([
    "smtp mail.test: auth: smtpx: login rejected: SMTP error 535: bad credentials",
    "smtp RCPT TO ann@x.test: SMTP error 550: No such user",
  ])("shows a plain failure summary above %s", (error) => {
    show({ state: "failed", error });
    expect(screen.getByText("Couldn’t send this message.").nextElementSibling).toBe(screen.getByText(error));
  });
});
