import "./shell/boot";
import "./styles/app.css";

import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import { App } from "./app/App";
import type { Connect } from "./data/session";
import { connectDesktop } from "./rpc/transport/wails";
import { startChrome } from "./shell/chrome";

// VITE_MOCK=1 supplies fixtures for local UI development.
async function connector(): Promise<Connect> {
  if (import.meta.env.VITE_MOCK === "1") {
    return async () => {
      const [{ MockTransport }, { mockData }] = await Promise.all([
        import("./rpc/mock/mock"),
        import("./rpc/mock/fixture"),
      ]);
      const rows = Number(import.meta.env.VITE_MOCK_ROWS ?? 60);
      return new MockTransport(mockData({ inbox: rows, invitation: true }), { latency: 15 });
    };
  }
  return connectDesktop;
}

startChrome();

const root = document.getElementById("root");
if (!root) throw new Error("missing #root");
void connector().then((connect) =>
  createRoot(root).render(
    <StrictMode>
      <App connect={connect} />
    </StrictMode>,
  ),
);
