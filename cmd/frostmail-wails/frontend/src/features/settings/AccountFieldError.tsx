import { ErrorCode } from "../../rpc/gen/api";
import { RPCError } from "../../rpc/transport";

export interface AccountFieldIssue {
  field: string;
  text: string;
}

/** Translate maild's account parameter errors without guessing which provider defaults it used. */
export function accountFieldIssue(err: unknown): AccountFieldIssue | null {
  if (!(err instanceof RPCError) || err.code !== ErrorCode.invalidParams) return null;
  const message = err.message;
  if (message === 'email "" is not a bare address')
    return { field: "account-email", text: "Enter your email address." };
  if (/^email ".*" is not a bare address$/.test(message))
    return { field: "account-email", text: "Enter a valid email address." };
  for (const [id, direction] of [
    ["imap", "incoming"],
    ["smtp", "outgoing"],
  ] as const) {
    if (message === `${id}.host is empty` || message === `${id} is required for imap accounts`)
      return { field: `${id}-host`, text: `Enter the ${direction} mail server.` };
    if (message === `${id}.username is empty`)
      return { field: `${id}-username`, text: `Enter your ${direction} mail user name.` };
    if (message.startsWith(`${id}.port `) && message.endsWith(" is out of range"))
      return { field: `${id}-port`, text: "Enter a port from 1 to 65535." };
  }
  return null;
}

export function accountFieldErrorAttrs(field: string, issue?: AccountFieldIssue | null) {
  return issue?.field === field ? { "aria-invalid": true, "aria-describedby": `${field}-error` } : {};
}

export function AccountFieldError({ field, issue }: { field: string; issue?: AccountFieldIssue | null }) {
  return issue?.field === field ? (
    <p className="col-start-2 text-[12px] leading-4 text-flag-1" id={`${field}-error`} role="alert">
      {issue.text}
    </p>
  ) : null;
}
