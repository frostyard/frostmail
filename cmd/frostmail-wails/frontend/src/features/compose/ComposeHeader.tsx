// The compose window's header fields: To, Cc, Bcc, Subject and From
// (docs/specs/compose-ui.md, Layout: Header). Bcc shows only while it is
// shown and From only when there is a choice. The header is
// controlled: it renders from `content` and reports each edit through
// `onChange`; the compose container owns the draft.
import type { ReactNode } from "react";

import type { Address, DraftContent, Identity } from "../../rpc/gen/api";
import { RecipientField } from "./RecipientField";

/** ComposeHeaderProps are the header's inputs. */
export interface ComposeHeaderProps {
  content: DraftContent;
  /** The identities the draft may choose from. */
  identities: Identity[];
  showBcc: boolean;
  /** Shows the Bcc row without changing the draft. */
  onShowBcc?: () => void;
  /** A change asks the Bcc input to take the cursor. */
  bccFocusRequest?: number;
  /** A change asks the To input to take the cursor. */
  toFocusRequest?: number;
  /** Called with the fields that changed. */
  onChange: (patch: Partial<DraftContent>) => void;
  onFromChange?: (identityId: number) => void;
  /** Recipient suggestions, passed to each recipient field. */
  suggest: (prefix: string) => Promise<Address[]>;
  /** Focus the To field when the window opens. */
  autoFocusTo?: boolean;
}

/** identityText is an identity's option label: "Name <email>", or the email. */
function identityText(identity: Identity): string {
  return identity.name === "" ? identity.email : `${identity.name} <${identity.email}>`;
}

/** Row is one header row: the label column and the field beside it. */
function Row(props: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-[30px] items-center border-b border-separator px-4">
      <span
        data-header-label
        aria-hidden="true"
        className="w-16 shrink-0 self-start pt-[5px] pr-2 text-right text-[13px] leading-[18px] text-secondary"
      >
        {props.label}:
      </span>
      {props.children}
    </div>
  );
}

/** ComposeHeader is the stack of header rows above the editor. */
export function ComposeHeader(props: ComposeHeaderProps) {
  const { content, identities, showBcc, onShowBcc, bccFocusRequest, toFocusRequest, onChange, suggest, autoFocusTo } =
    props;
  const hasFrom = identities.some((identity) => identity.id === content.identityId);
  return (
    <div data-compose-header className="max-h-1/2 shrink-0 overflow-y-auto">
      <Row label="To">
        <div className="flex min-w-0 flex-1 items-start">
          <RecipientField
            label="To"
            value={content.to}
            suggest={suggest}
            scrollable
            autoFocus={autoFocusTo}
            focusRequest={toFocusRequest}
            onChange={(to) => onChange({ to })}
          />
          {!showBcc && (
            <button
              type="button"
              aria-label="Show Bcc"
              aria-keyshortcuts="Control+Shift+B"
              title="Show Bcc (Ctrl+Shift+B)"
              tabIndex={-1}
              className="mt-1 h-[22px] shrink-0 rounded px-1 text-[13px] leading-[18px] text-secondary hover:bg-selection-inactive"
              onClick={() => onShowBcc?.()}
            >
              Bcc
            </button>
          )}
        </div>
      </Row>
      <Row label="Cc">
        <RecipientField
          label="Cc"
          value={content.cc}
          suggest={suggest}
          scrollable
          onChange={(cc) => onChange({ cc })}
        />
      </Row>
      {showBcc && (
        <Row label="Bcc">
          <RecipientField
            label="Bcc"
            value={content.bcc}
            suggest={suggest}
            scrollable
            focusRequest={bccFocusRequest}
            onChange={(bcc) => onChange({ bcc })}
          />
        </Row>
      )}
      <Row label="Subject">
        <input
          type="text"
          aria-label="Subject"
          spellCheck
          value={content.subject}
          className="min-w-0 flex-1 border-none bg-transparent text-[13px] leading-[18px] text-primary outline-none"
          onChange={(event) => onChange({ subject: event.target.value })}
        />
      </Row>
      {(identities.length > 1 || (identities.length > 0 && !hasFrom)) && (
        <Row label="From">
          <select
            aria-label="From"
            value={hasFrom ? String(content.identityId) : ""}
            className="min-w-0 border-none bg-transparent text-[13px] leading-[18px] text-primary outline-none"
            onChange={(event) => {
              const identityId = Number(event.target.value);
              if (props.onFromChange) props.onFromChange(identityId);
              else onChange({ identityId });
            }}
          >
            {!hasFrom && (
              <option value="" disabled>
                Choose an address
              </option>
            )}
            {identities.map((identity) => (
              <option key={identity.id} value={String(identity.id)}>
                {identityText(identity)}
              </option>
            ))}
          </select>
        </Row>
      )}
    </div>
  );
}
