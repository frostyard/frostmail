// Attaching a file by its bytes (draft.attachData; docs/specs/compose-ui.md,
// Attachments): for files whose path maild cannot open in its sandbox.

import type { Client, DraftAttachment } from "../rpc/gen/api";

/** UPLOAD_CHUNK is one chunk's bytes: its base64 stays within maild's 4 MiB a chunk. */
export const UPLOAD_CHUNK = 3 << 20;

/** base64 encodes bytes with the standard alphabet, padded. */
export function base64(bytes: Uint8Array): string {
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(s);
}

/** One chunk of a file, with the file's total size and the chunk's base64 bytes. */
export type UploadChunk = { size: number; data: string };

/** uploadFile attaches a file the page can read, reporting progress after each chunk. */
export async function uploadFile(
  client: Client,
  draftId: number,
  file: Blob & { name: string },
  onProgress?: (received: number) => void,
): Promise<DraftAttachment> {
  const size = file.size;
  if (size === 0) throw new Error(`${file.name} is empty`);
  return uploadChunks(
    client,
    draftId,
    file.name,
    async (offset) => {
      const bytes = new Uint8Array(await file.slice(offset, Math.min(offset + UPLOAD_CHUNK, size)).arrayBuffer());
      return { size, data: base64(bytes) };
    },
    onProgress,
  );
}

/** uploadChunks forwards a file's chunks to maild on the draft's connection. */
export async function uploadChunks(
  client: Client,
  draftId: number,
  filename: string,
  read: (offset: number) => Promise<UploadChunk>,
  onProgress?: (received: number) => void,
): Promise<DraftAttachment> {
  let size: number | undefined;
  let uploadId: string | undefined;
  let offset = 0;
  for (;;) {
    const chunk = await read(offset);
    size ??= chunk.size;
    if (size !== chunk.size) throw new Error("the file changed while being attached");
    const r = await client.draft.attachData({
      id: draftId,
      filename,
      size,
      offset,
      data: chunk.data,
      ...(uploadId === undefined ? {} : { uploadId }),
    });
    if (r.attachment) return r.attachment;
    if (r.received <= offset) throw new Error(`maild took nothing of ${filename} at ${offset}`);
    uploadId = r.uploadId;
    offset = r.received;
    onProgress?.(offset);
  }
}
