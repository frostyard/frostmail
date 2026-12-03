// Microsoft's sign-in client in the Sign-In pane: maild has a built-in one
// (ADR-0039), which a client entered here replaces.
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { OAuthClientForm } from "./OAuthClientForm";

describe("OAuthClientForm for Microsoft", () => {
  it("says maild's own client is in use when none is stored, and saves the one entered", () => {
    const onSave = vi.fn();
    render(<OAuthClientForm provider="microsoft" client={null} busy={false} error={null} onSave={onSave} />);
    expect(screen.getByRole("form", { name: "Microsoft client" })).toBeTruthy();
    expect(screen.getByRole("heading", { level: 2 }).textContent).toBe("Microsoft Client");
    expect(screen.getByText("Frostmail's built-in client")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Client ID:"), { target: { value: " 11111111-2222 " } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSave).toHaveBeenCalledExactlyOnceWith("11111111-2222", "");
  });

  it("shares no field id with Google's form on the same pane", () => {
    render(
      <>
        <OAuthClientForm client={null} busy={false} error={null} onSave={() => {}} />
        <OAuthClientForm provider="microsoft" client={null} busy={false} error={null} onSave={() => {}} />
      </>,
    );
    const ids = [...document.querySelectorAll("input")].map((input) => input.id);
    expect(ids).toHaveLength(4);
    expect(new Set(ids).size).toBe(4);
    expect(screen.getAllByLabelText("Client ID:")).toHaveLength(2);
  });
});
