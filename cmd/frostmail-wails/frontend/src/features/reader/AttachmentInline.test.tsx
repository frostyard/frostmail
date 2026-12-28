// Files marked inline are listed as attachments; images marked inline are not.
import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import type { Part } from "../../rpc/gen/api";
import { AttachmentStrip } from "./MessageHeader";

const inline = (path: string, contentType: string, filename: string, contentId = ""): Part => ({
  path,
  contentType,
  filename,
  disposition: "inline",
  contentId,
  size: 1000,
});

describe("AttachmentStrip's files marked inline", () => {
  it("lists each one that has a file name and is not an image", () => {
    const parts = [
      inline("1", "text/plain", ""),
      inline("2", "application/pdf", "plan.pdf"),
      inline("3", "image/jpeg", "photo.jpg"),
      inline("4", "image/png", "logo.png", "logo@x"),
      inline("5", "text/plain", "notes.txt"),
    ];
    render(<AttachmentStrip parts={parts} onOpen={() => {}} />);
    const chips = within(screen.getByRole("list", { name: "Attachments" })).getAllByRole("button");
    expect(chips.map((c) => c.textContent)).toEqual(["plan.pdf", "notes.txt"]);
  });
});
