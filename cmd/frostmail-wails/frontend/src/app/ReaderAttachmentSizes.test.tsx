import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { Part, PartFile, Rendering } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

function attachment(path: string, filename: string, size: number): Part {
  return { path, filename, size, disposition: "attachment", contentId: "", contentType: "application/octet-stream" };
}

it("shows decoded sizes and leaves an omitted attachment's size out until its file is opened", async () => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  const mock = new MockTransport(mockData({ inbox: 3 }));
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown): Promise<T> => {
    const result = await call<T>(method, params);
    if (method === "message.render") {
      const reply: Rendering = { ...(result as Rendering), attachmentSizes: { "2": 7, "3": 0 } };
      return reply as T;
    }
    if (method === "message.part") return { ...(result as PartFile), size: 300_000 } as T;
    return result;
  });
  const open = vi.spyOn(window, "open").mockImplementation(() => null);
  try {
    render(
      <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
        <MainWindow />
      </Session>,
    );
    const rows = await screen.findByRole("listbox", { name: "Messages" });
    const [row] = await within(rows).findAllByRole("option");
    if (!row) throw new Error("no rows");
    const message = mock.message(Number(row.getAttribute("data-message-id")));
    if (!message) throw new Error("no message");
    message.parts = [
      attachment("2", "bytes.bin", 14),
      attachment("3", "empty.bin", 4),
      attachment("4", "report.pdf", 400_000),
    ];
    fireEvent.click(row);

    const strip = within(await screen.findByRole("list", { name: "Attachments" }));
    await waitFor(() => expect(strip.getByRole("button", { name: /bytes\.bin/ }).textContent).toBe("bytes.bin7 bytes"));
    expect(strip.getByRole("button", { name: /empty\.bin/ }).textContent).toBe("empty.bin0 bytes");
    const report = strip.getByRole("button", { name: /report\.pdf/ });
    expect(report.textContent).toBe("report.pdf");
    expect(mock.calls.filter((c) => c.method === "message.part")).toEqual([]);

    fireEvent.click(report);
    await waitFor(() => expect(report.textContent).toBe("report.pdf300 KB"));
    expect(open).toHaveBeenCalledOnce();
    expect(mock.calls.filter((c) => c.method === "message.part")).toEqual([
      { method: "message.part", params: { id: message.summary.id, path: "4" } },
    ]);
  } finally {
    vi.restoreAllMocks();
  }
});
