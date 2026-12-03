// An image put into a draft's text (docs/specs/compose-ui.md): a PNG, JPEG
// or GIF of at most 6 MiB and 32 megapixels, held in the draft's HTML as a
// data: URL, with the draft staying under 8 MiB. The file's type and size
// are read from its bytes, not from its name or what the picker says.
import { base64 } from "../lib/upload";

/** MAX_IMAGE_BYTES is the largest image file a draft takes inline. */
export const MAX_IMAGE_BYTES = 6 << 20;
/** MAX_IMAGE_PIXELS is the most pixels an inline image may have. */
export const MAX_IMAGE_PIXELS = 32_000_000;
/** MAX_DRAFT_BYTES bounds a draft's HTML with its inline images. */
export const MAX_DRAFT_BYTES = 8 << 20;

export interface ImageInfo {
  type: "image/png" | "image/jpeg" | "image/gif";
  width: number;
  height: number;
}

const be16 = (b: Uint8Array, i: number) => ((b[i] ?? 0) << 8) | (b[i + 1] ?? 0);
const be32 = (b: Uint8Array, i: number) => be16(b, i) * 0x10000 + be16(b, i + 2);
const starts = (b: Uint8Array, magic: number[]) => magic.every((byte, i) => b[i] === byte);

/** jpegSize reads a JPEG's size from its first start-of-frame segment, or null. */
function jpegSize(b: Uint8Array): { width: number; height: number } | null {
  let i = 2;
  while (i + 9 < b.length) {
    if (b[i] !== 0xff) return null;
    const marker = b[i + 1] ?? 0;
    // Fill bytes before a marker, and markers that stand alone.
    if (marker === 0xff) {
      i++;
      continue;
    }
    if (marker === 0xd8 || marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) {
      i += 2;
      continue;
    }
    const length = be16(b, i + 2);
    if (length < 2) return null;
    // SOF0 to SOF15, without DHT (C4), JPG (C8) and DAC (CC).
    if (marker >= 0xc0 && marker <= 0xcf && marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc) {
      return { height: be16(b, i + 5), width: be16(b, i + 7) };
    }
    i += 2 + length;
  }
  return null;
}

/** imageInfo reads an image's type and size from its bytes; null for anything that is no PNG, JPEG or GIF. */
export function imageInfo(b: Uint8Array): ImageInfo | null {
  if (starts(b, [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]) && b.length >= 24) {
    // The first chunk is IHDR: width and height follow its name.
    if (!starts(b.subarray(12), [0x49, 0x48, 0x44, 0x52])) return null;
    return { type: "image/png", width: be32(b, 16), height: be32(b, 20) };
  }
  if (
    (starts(b, [0x47, 0x49, 0x46, 0x38, 0x37, 0x61]) || starts(b, [0x47, 0x49, 0x46, 0x38, 0x39, 0x61])) &&
    b.length >= 10
  ) {
    return { type: "image/gif", width: (b[6] ?? 0) | ((b[7] ?? 0) << 8), height: (b[8] ?? 0) | ((b[9] ?? 0) << 8) };
  }
  if (starts(b, [0xff, 0xd8, 0xff])) {
    const size = jpegSize(b);
    return size ? { type: "image/jpeg", ...size } : null;
  }
  return null;
}

/** TOO_LARGE_DRAFT is said when an image would take the draft over MAX_DRAFT_BYTES. */
export const TOO_LARGE_DRAFT = "The image would make this draft too large";

/**
 * inlineImage reads file as the data: URL a draft holds it as. It refuses,
 * with what to choose instead, a file that is too large, is no PNG, JPEG or
 * GIF, or has too many pixels. Whether the draft has room for it is asked
 * where it goes in (composeEditor.ts, insertImage): the read takes time, and
 * the draft can change under it.
 */
export async function inlineImage(file: Blob): Promise<string> {
  if (file.size <= 0 || file.size > MAX_IMAGE_BYTES) throw new Error("Choose a PNG, JPEG or GIF smaller than 6 MiB");
  const bytes = new Uint8Array(await file.arrayBuffer());
  const info = imageInfo(bytes);
  if (!info || info.width <= 0 || info.height <= 0 || info.width * info.height > MAX_IMAGE_PIXELS)
    throw new Error("Choose a PNG, JPEG or GIF up to 32 megapixels");
  return `data:${info.type};base64,${base64(bytes)}`;
}
