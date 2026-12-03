// The Sign-In pane of the settings window (docs/specs/settings-ui.md,
// OAuthClientForm): shows whether a provider's OAuth client is stored and
// lets the user enter its ID and secret. Google has no client until the
// user registers one; Microsoft has maild's built-in one (ADR-0039), which
// a client entered here replaces.
import { useEffect, useState } from "react";

import type { OAuthClient, OAuthProvider } from "../../rpc/gen/api";
import { ALERT, FIELD, GRID, LABEL, PRIMARY_BUTTON } from "./labels";

/** OAuthClientFormProps are a provider's client form's inputs. */
export interface OAuthClientFormProps {
  /** Whose client the form edits; Google's by default. */
  provider?: OAuthProvider;
  /** The stored client, or null when there is none. */
  client: OAuthClient | null;
  busy: boolean;
  error: string | null;
  /** Saves the client; an empty secret keeps the stored one. */
  onSave: (clientId: string, clientSecret: string) => void;
}

function statusText(client: OAuthClient | null, provider: OAuthProvider): string {
  if (!client) return provider === "microsoft" ? "Frostmail's built-in client" : "No client stored";
  return client.hasSecret ? "Client and secret stored" : "Client stored without a secret";
}

/** What the form says of each provider. */
const PROVIDERS: Record<OAuthProvider, { name: string; about: string }> = {
  google: {
    name: "Google",
    about:
      "Gmail sign-in uses your own Google OAuth client until Frostmail has a verified one. Create a Desktop app client in Google Cloud and enter it here.",
  },
  microsoft: {
    name: "Microsoft",
    about:
      "Outlook.com and Hotmail sign-in uses Frostmail's built-in client. To use your own app registration instead, enter its client here.",
  },
};

/** OAuthClientForm edits a provider's client. */
export function OAuthClientForm({ provider = "google", client, busy, error, onSave }: OAuthClientFormProps) {
  const { name, about } = PROVIDERS[provider];
  // Google's fields keep the ids they had; another provider's are its own.
  const prefix = provider === "google" ? "oauth-client" : `oauth-client-${provider}`;
  const storedId = client?.clientId ?? "";
  const [clientId, setClientId] = useState(storedId);
  const [secret, setSecret] = useState("");

  useEffect(() => setClientId(storedId), [storedId]);

  const trimmed = clientId.trim();
  const disabled = busy || trimmed === "" || (trimmed === storedId && secret === "");

  function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    onSave(trimmed, secret);
    setSecret("");
  }

  return (
    <form
      aria-label={`${name} client`}
      data-setting={`oauth-${provider}`}
      className="flex max-w-[560px] flex-col px-6 py-5"
      onSubmit={submit}
    >
      <h2 className="mb-4 text-[15px] leading-5 font-semibold">{name} Client</h2>
      <p className="mb-4 text-[12px] leading-4 text-secondary">{about}</p>
      <div className={GRID}>
        <label className={LABEL} htmlFor={`${prefix}-id`}>
          Client ID:
        </label>
        <input
          id={`${prefix}-id`}
          className={FIELD}
          type="text"
          autoComplete="off"
          spellCheck={false}
          value={clientId}
          onChange={(e) => setClientId(e.target.value)}
        />
        <label className={LABEL} htmlFor={`${prefix}-secret`}>
          Client Secret:
        </label>
        <input
          id={`${prefix}-secret`}
          className={FIELD}
          type="password"
          autoComplete="off"
          placeholder={client?.hasSecret ? "Stored" : undefined}
          value={secret}
          onChange={(e) => setSecret(e.target.value)}
        />
      </div>
      <p className="mt-3 text-[12px] leading-4 text-secondary">{statusText(client, provider)}</p>
      {error ? (
        <p role="alert" className={ALERT}>
          {error}
        </p>
      ) : null}
      <button type="submit" className={`${PRIMARY_BUTTON} mt-5 self-end`} disabled={disabled}>
        Save
      </button>
    </form>
  );
}
