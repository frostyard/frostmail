// An image attachment's small picture in the desktop app's reader: the
// shell draws it (Shell.PartThumbnail), and the strip shows only that.
import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Part } from "../../rpc/gen/api";
import { AttachmentStrip } from "./MessageHeader";

const part = (path: string, contentType: string, filename: string): Part => ({
  path,
  contentType,
  filename,
  disposition: "attachment",
  contentId: "",
  size: 1000,
});
const photo = part("2", "image/jpeg", "beach.jpg");
const pdf = part("3", "application/pdf", "contract.pdf");
const PNG = "data:image/png;base64,iVBORw0KGgo=";

describe("AttachmentStrip's thumbnails", () => {
  it("shows the picture the shell drew for an image part, and asks for none of another part", async () => {
    const thumbnail = vi.fn(async () => PNG);
    const { container } = render(<AttachmentStrip parts={[photo, pdf]} onOpen={() => {}} thumbnail={thumbnail} />);
    await waitFor(() => expect(container.querySelectorAll("img")).toHaveLength(1));
    expect(container.querySelector("img")?.getAttribute("src")).toBe(PNG);
    expect(thumbnail).toHaveBeenCalledExactlyOnceWith(photo);
    // The attachment's own button stays.
    expect(screen.getByRole("button", { name: /beach\.jpg/ })).toBeTruthy();
  });

  it("shows nothing that is not a PNG the shell made: the part's own URL, an SVG, another origin", async () => {
    for (const answer of ["/mailpart/m/1/2.jpg", "data:image/svg+xml;base64,PHN2Zz4=", "https://example.test/x.png"]) {
      const thumbnail = vi.fn(async () => answer);
      const { container, unmount } = render(
        <AttachmentStrip parts={[photo]} onOpen={() => {}} thumbnail={thumbnail} />,
      );
      await waitFor(() => expect(thumbnail).toHaveBeenCalled());
      await Promise.resolve();
      expect(container.querySelector("img"), answer).toBeNull();
      unmount();
    }
  });

  it("shows no picture when the shell has none, and none outside the desktop app", async () => {
    const failing = vi.fn(async () => {
      throw new Error("not a picture");
    });
    const first = render(<AttachmentStrip parts={[photo]} onOpen={() => {}} thumbnail={failing} />);
    await waitFor(() => expect(failing).toHaveBeenCalled());
    expect(first.container.querySelector("img")).toBeNull();
    first.unmount();
    const second = render(<AttachmentStrip parts={[photo]} onOpen={() => {}} />);
    expect(second.container.querySelector("img")).toBeNull();
  });
});
