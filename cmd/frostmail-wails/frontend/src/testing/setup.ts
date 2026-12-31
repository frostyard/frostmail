// Vitest setup for component tests (happy-dom, Testing Library). Globals are
// off, so cleanup is registered here.
import { cleanup, configure } from "@testing-library/react";
import { afterEach, vi } from "vitest";

import { useSettingsPane } from "../app/settingsPane";
import { resetNewTaskDrafts } from "../data/newTaskDrafts";
import { browserAltGraph } from "./altgraph";

// The desktop shell's runtime talks to the Go program as it loads; a test
// has none. Each test that needs an answer from the shell mocks the app's
// own shell modules (src/shell).
vi.mock("@wailsio/runtime", () => {
  const nothing = async () => null;
  return {
    Call: { ByName: vi.fn(nothing) },
    Dialogs: { Question: vi.fn(nothing), Warning: vi.fn(nothing), OpenFile: vi.fn(nothing), SaveFile: vi.fn(nothing) },
    Events: { On: vi.fn(() => () => {}), Emit: vi.fn(nothing) },
    Window: new Proxy({}, { get: () => vi.fn(nothing) }),
    Stream: vi.fn(() => {
      throw new Error("no shell in tests");
    }),
  };
});

// Testing Library prints the DOM with a failed query; keep it short enough
// that the failure itself stays in view.
process.env.DEBUG_PRINT_LIMIT ??= "1500";

// The main window's integration tests switch modules and wait for the
// next one's panes; with every worker busy that can take over the default
// second.
configure({ asyncUtilTimeout: 5000 });

afterEach(cleanup);

// A press with Alt is not a press with AltGr (testing/altgraph.ts).
browserAltGraph();

// These stores deliberately outlive a remount, so reset them for each test.
afterEach(() => {
  useSettingsPane.setState(useSettingsPane.getInitialState());
  resetNewTaskDrafts();
});
