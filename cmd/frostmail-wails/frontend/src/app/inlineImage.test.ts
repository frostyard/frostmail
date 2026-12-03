import { describe, expect, it } from "vitest";

import { imageInfo, inlineImage, MAX_DRAFT_BYTES, MAX_IMAGE_BYTES } from "./inlineImage";

/** png makes the first bytes of a PNG of a size, padded to length. */
function png(width: number, height: number, length = 64): Uint8Array {
  const b = new Uint8Array(length);
  b.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52]);
  new DataView(b.buffer).setUint32(16, width);
  new DataView(b.buffer).setUint32(20, height);
  return b;
}

function gif(width: number, height: number): Uint8Array {
  const b = new Uint8Array(32);
  b.set([0x47, 0x49, 0x46, 0x38, 0x39, 0x61, width & 0xff, width >> 8, height & 0xff, height >> 8]);
  return b;
}

/** jpeg makes a JPEG's start: an APP0 segment, a fill byte, then a start of frame with the size. */
function jpeg(width: number, height: number): Uint8Array {
  const app0 = [0xff, 0xe0, 0x00, 0x10, ...new Array<number>(14).fill(0)];
  const sof = [0xff, 0xff, 0xc2, 0x00, 0x11, 0x08, height >> 8, height & 0xff, width >> 8, width & 0xff, 3];
  return new Uint8Array([0xff, 0xd8, ...app0, ...sof, ...new Array<number>(16).fill(0)]);
}

const blob = (bytes: Uint8Array) => new Blob([bytes as BlobPart]);

describe("an inline image", () => {
  it("is known by its bytes: PNG, GIF and JPEG, with their sizes", () => {
    expect(imageInfo(png(640, 480))).toEqual({ type: "image/png", width: 640, height: 480 });
    expect(imageInfo(gif(300, 200))).toEqual({ type: "image/gif", width: 300, height: 200 });
    expect(imageInfo(jpeg(1024, 768))).toEqual({ type: "image/jpeg", width: 1024, height: 768 });
  });

  it("is nothing else, whatever it is named", () => {
    const svg = new TextEncoder().encode('<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>');
    expect(imageInfo(svg)).toBeNull();
    expect(imageInfo(new TextEncoder().encode("<html><body>x</body></html>"))).toBeNull();
    expect(imageInfo(new Uint8Array(0))).toBeNull();
    // A PNG signature with no header chunk, and a JPEG with no frame.
    const bad = png(1, 1);
    bad[12] = 0x58;
    expect(imageInfo(bad)).toBeNull();
    expect(imageInfo(new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x04, 0, 0, 0, 0, 0, 0]))).toBeNull();
  });

  it("becomes the data: URL the draft holds", async () => {
    const url = await inlineImage(blob(png(2, 2)), 100);
    expect(url.startsWith("data:image/png;base64,iVBORw0KGgo")).toBe(true);
  });

  it("is refused when it is no image, too large, has too many pixels, or would overfill the draft", async () => {
    await expect(inlineImage(blob(new TextEncoder().encode("<svg></svg>")), 0)).rejects.toThrow("up to 32 megapixels");
    await expect(inlineImage(blob(new Uint8Array(0)), 0)).rejects.toThrow("smaller than 6 MiB");
    await expect(inlineImage(blob(png(10, 10, MAX_IMAGE_BYTES + 1)), 0)).rejects.toThrow("smaller than 6 MiB");
    await expect(inlineImage(blob(png(8000, 4001)), 0)).rejects.toThrow("up to 32 megapixels");
    await expect(inlineImage(blob(png(0, 10)), 0)).rejects.toThrow("up to 32 megapixels");
    await expect(inlineImage(blob(png(10, 10)), MAX_DRAFT_BYTES)).rejects.toThrow("make this draft too large");
    // 8000 by 4000 is 32 megapixels exactly, which passes.
    await expect(inlineImage(blob(png(8000, 4000)), 0)).resolves.toMatch(/^data:image\/png;base64,/);
  });
});
