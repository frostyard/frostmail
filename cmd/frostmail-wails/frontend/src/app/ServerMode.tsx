// What a window shows while app.json still selects a Lodge server, which
// Frostmail no longer connects to (ADR-0085): the way to add accounts here.
import { useState } from "react";
import { ALERT, PRIMARY_BUTTON } from "../features/settings/labels";
import { invoke } from "../shell/core";

/** ServerMode asks before it opens this computer's mail. The session keeps
 * trying to connect, so once maild answers, the welcome or the mail already
 * here takes over. */
export function ServerMode() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const choose = () => {
    setBusy(true);
    setError("");
    invoke("use_this_computer")
      .catch((err: unknown) => setError(err instanceof Error ? err.message : String(err)))
      .finally(() => setBusy(false));
  };
  return (
    <section
      data-drag-region
      aria-label="Use This Computer"
      className="flex h-full items-center justify-center bg-window px-6"
    >
      <div className="w-full max-w-[420px]">
        <h1 className="text-[17px] leading-[22px] font-semibold">Frostmail now keeps mail on this computer</h1>
        <p className="mt-2 text-[13px] leading-[18px] text-secondary">
          It was set to use mail on a Lodge server, which it no longer does. Use this computer instead, and add your
          mail accounts here. Nothing on the server is moved or deleted.
        </p>
        <div className="mt-5">
          <button type="button" className={PRIMARY_BUTTON} disabled={busy} onClick={choose}>
            Use This Computer
          </button>
        </div>
        {error !== "" && (
          <p role="alert" className={ALERT}>
            {error}
          </p>
        )}
      </div>
    </section>
  );
}
