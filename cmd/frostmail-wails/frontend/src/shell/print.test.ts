// Printing asks the shell first in the desktop app, and the engine where
// the shell shows no dialog of its own (plan 0022, Phase 3, row 10a).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const shell = vi.hoisted(() => ({ desktop: true, invoke: vi.fn() }));
vi.mock("./core", () => ({ isDesktop: () => shell.desktop, invoke: shell.invoke }));

import { printPage } from "./print";

const settled = () => new Promise((resolve) => setTimeout(resolve, 0));

describe("printPage", () => {
  const print = vi.fn();
  beforeEach(() => {
    shell.desktop = true;
    shell.invoke.mockReset();
    print.mockReset();
    vi.stubGlobal("print", print);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("leaves the page alone when the shell showed its dialog", async () => {
    shell.invoke.mockResolvedValue(true);
    printPage();
    await settled();
    expect(shell.invoke).toHaveBeenCalledWith("print");
    expect(print).not.toHaveBeenCalled();
  });

  it("prints by the engine when the shell shows none", async () => {
    shell.invoke.mockResolvedValue(false);
    printPage();
    await settled();
    expect(print).toHaveBeenCalledTimes(1);
  });

  it("prints by the engine when the shell fails", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    shell.invoke.mockRejectedValue(new Error("no web view"));
    printPage();
    await settled();
    expect(print).toHaveBeenCalledTimes(1);
  });

  it("never asks a shell in a browser, and prints at once", () => {
    shell.desktop = false;
    printPage();
    expect(shell.invoke).not.toHaveBeenCalled();
    expect(print).toHaveBeenCalledTimes(1);
  });
});
