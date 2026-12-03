// An image goes into a draft only while the draft, with the image in it,
// stays within its limit: the draft is measured where the image goes in,
// not when its file was picked.
import { Editor } from "@tiptap/react";
import { afterEach, describe, expect, it } from "vitest";

import { composeExtensions, insertImage, toEditorHTML, toMailHTML } from "./composeEditor";

let editor: Editor | undefined;
afterEach(() => editor?.destroy());

function edit(html: string): Editor {
  editor = new Editor({ extensions: composeExtensions(), content: toEditorHTML(html) });
  return editor;
}

const bytes = (e: Editor) => new TextEncoder().encode(toMailHTML(e.getHTML())).length;
const src = (length: number) => `data:image/png;base64,${"A".repeat(length)}`;

describe("an image's insertion", () => {
  it("puts the image in when the draft with it is within the limit, to the byte", () => {
    // What the draft would hold is measured on a copy first.
    const probe = edit("<p>Body</p>");
    expect(insertImage(probe, src(1000), "chart.png", 1 << 20)).toBe(true);
    const needed = bytes(probe);
    probe.destroy();

    const exact = edit("<p>Body</p>");
    expect(insertImage(exact, src(1000), "chart.png", needed)).toBe(true);
    expect(toMailHTML(exact.getHTML())).toContain('alt="chart.png"');
    exact.destroy();

    const short = edit("<p>Body</p>");
    const before = short.getHTML();
    expect(insertImage(short, src(1000), "chart.png", needed - 1)).toBe(false);
    // A refused image changes nothing.
    expect(short.getHTML()).toBe(before);
  });

  it("measures the draft as it is at the insertion, with the images it took meanwhile", () => {
    // Each of 2 images fits the draft as it was when both were picked;
    // the second no longer fits once the first is in.
    const e = edit("<p>Body</p>");
    const limit = bytes(e) + 1500;
    expect(insertImage(e, src(1000), "one.png", limit)).toBe(true);
    expect(insertImage(e, src(1000), "two.png", limit)).toBe(false);
    expect(e.getHTML()).toContain('alt="one.png"');
    expect(e.getHTML()).not.toContain('alt="two.png"');
    expect(bytes(e)).toBeLessThanOrEqual(limit);
  });

  it("counts text the user typed meanwhile, and counts bytes, not characters", () => {
    const e = edit("<p>Body</p>");
    const probe = edit("<p>Body</p>");
    insertImage(probe, src(1000), "a.png", 1 << 20);
    const limit = bytes(probe);
    probe.destroy();
    // 200 letters of 2 bytes each arrive before the image does.
    e.commands.insertContent("é".repeat(200));
    expect(insertImage(e, src(1000), "a.png", limit + 200)).toBe(false);
    expect(insertImage(e, src(1000), "a.png", limit + 400)).toBe(true);
    // The name is in the tag, and its bytes count too.
    const named = edit("<p>Body</p>");
    expect(insertImage(named, src(1000), "é".repeat(50), limit + 50 - "a.png".length)).toBe(false);
  });
});
