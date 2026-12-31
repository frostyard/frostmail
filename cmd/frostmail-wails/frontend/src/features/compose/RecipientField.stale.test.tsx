import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import type { Address } from "../../rpc/gen/api";
import { RecipientField } from "./RecipientField";

const alice: Address = { name: "Alice Adams", address: "alice@x.test" };
const alistair: Address = { name: "Alistair", address: "alistair@x.test" };

function Harness(props: { suggest: (prefix: string) => Promise<Address[]>; onChange?: (next: Address[]) => void }) {
  const [value, setValue] = useState<Address[]>([]);
  return (
    <div>
      <RecipientField
        label="To"
        value={value}
        onChange={(next) => {
          props.onChange?.(next);
          setValue(next);
        }}
        suggest={props.suggest}
      />
      <input aria-label="Subject" />
    </div>
  );
}

function input(): HTMLInputElement {
  return screen.getByRole("combobox", { name: "To" }) as HTMLInputElement;
}

describe("RecipientField stale suggestions", () => {
  it("cannot choose an earlier lookup's person while the lookup for the new text is held", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const pending = new Map<string, (list: Address[]) => void>();
    const suggest = (prefix: string) =>
      new Promise<Address[]>((resolve) => {
        pending.set(prefix, resolve);
      });
    render(<Harness suggest={suggest} onChange={onChange} />);
    await user.click(input());
    await user.type(input(), "ali");
    await act(async () => {
      pending.get("ali")?.([alice]);
    });
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["Alice Adamsalice@x.test"]);
    await user.type(input(), "s@x.test");
    await user.keyboard("{ArrowDown}{Enter}");
    expect(onChange).toHaveBeenLastCalledWith([{ name: "", address: "alis@x.test" }]);
    expect(screen.queryByRole("button", { name: "Alice Adams" })).toBeNull();
    expect(screen.queryByRole("listbox")).toBeNull();
  });

  it("does not move the highlight to a new person when a reply arrives after ArrowDown", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const pending = new Map<string, (list: Address[]) => void>();
    const suggest = (prefix: string) =>
      new Promise<Address[]>((resolve) => {
        pending.set(prefix, resolve);
      });
    render(<Harness suggest={suggest} onChange={onChange} />);
    await user.click(input());
    await user.type(input(), "ali");
    await act(async () => {
      pending.get("ali")?.([alice]);
    });
    await user.type(input(), "s");
    await user.keyboard("{ArrowDown}");
    await act(async () => {
      pending.get("alis")?.([alistair]);
    });
    expect(screen.queryByRole("option", { selected: true })).toBeNull();
    await user.keyboard("{Enter}");
    expect(onChange).toHaveBeenLastCalledWith([{ name: "", address: "alis" }]);
    expect(screen.queryByRole("button", { name: "Alistair" })).toBeNull();
  });

  it("cannot choose from the old list after a failed lookup", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const pending = new Map<string, { resolve: (list: Address[]) => void; reject: (error: Error) => void }>();
    const suggest = (prefix: string) =>
      new Promise<Address[]>((resolve, reject) => {
        pending.set(prefix, { resolve, reject });
      });
    render(<Harness suggest={suggest} onChange={onChange} />);
    await user.click(input());
    await user.type(input(), "ali");
    await act(async () => {
      pending.get("ali")?.resolve([alice]);
    });
    await user.type(input(), "s");
    await act(async () => {
      pending.get("alis")?.reject(new Error("lookup failed"));
    });
    await user.keyboard("{ArrowDown}{Tab}");
    expect(onChange).toHaveBeenLastCalledWith([{ name: "", address: "alis" }]);
    expect(screen.queryByRole("button", { name: "Alice Adams" })).toBeNull();
    expect(screen.queryByRole("listbox")).toBeNull();
  });
});
