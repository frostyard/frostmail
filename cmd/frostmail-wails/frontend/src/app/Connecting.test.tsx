import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useMail } from "../data/stores";
import { Connecting } from "./App";

describe("the connection screen", () => {
  it("shows the reason rather than an empty mailbox when a legacy server was selected", () => {
    const prior = useMail.getState().connection;
    try {
      useMail.setState({ connection: { state: "lost", reason: "server mode was removed. Move app.json aside" } });
      render(<Connecting />);
      expect(screen.getByRole("status").textContent).toContain("server mode was removed. Move app.json aside");
      expect(screen.queryByRole("button", { name: "Server Settings…" })).toBeNull();
    } finally {
      useMail.setState({ connection: prior });
    }
  });
});
