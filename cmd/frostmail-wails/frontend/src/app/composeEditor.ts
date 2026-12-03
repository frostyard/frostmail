// The compose window's TipTap editor (docs/specs/compose-ui.md, Body and
// Formatting): StarterKit (paragraphs, lists, quotes, bold, italic,
// underline, strike, links) and images limited to what the app can show
// without the network.
import Image from "@tiptap/extension-image";
import { type Editor, type Extensions, getHTMLFromFragment } from "@tiptap/react";
import StarterKit from "@tiptap/starter-kit";

import type { FormatCommand, FormatKey } from "../features/compose/ComposeToolbar";
import { isPartURL, toMaildParts, toPageParts } from "../lib/partURL";

/** LINK_PROTOCOLS are the only link targets the editor keeps. */
const LINK_URL = /^(https?:\/\/|mailto:)/i;

/** isAllowedLink reports whether a URL may be a link in a message. */
export function isAllowedLink(url: string): boolean {
  return LINK_URL.test(url.trim());
}

/**
 * SafeImage keeps only quoted inline images (the parts cache) and data: images.
 * Any other image, such as one pasted from a web page, is dropped when the
 * HTML is parsed, so the compose window never fetches remote content
 * (ADR-0005); the app's CSP would block it anyway.
 */
export const SafeImage = Image.extend({
  parseHTML() {
    return [
      {
        tag: "img[src]",
        getAttrs: (el: HTMLElement) => {
          const src = el.getAttribute("src") ?? "";
          return isPartURL(src) || /^data:image\//i.test(src) ? null : false;
        },
      },
    ];
  },
});

/** composeExtensions is the editor's schema. */
export function composeExtensions(): Extensions {
  return [
    StarterKit.configure({
      heading: false,
      code: false,
      codeBlock: false,
      horizontalRule: false,
      link: {
        openOnClick: false,
        autolink: true,
        protocols: ["mailto"],
        isAllowedUri: (url) => isAllowedLink(url),
      },
    }),
    SafeImage.configure({ inline: true }),
  ];
}

const KEYS: FormatKey[] = ["bold", "italic", "underline", "strike", "bulletList", "orderedList", "blockquote", "link"];

/** activeFormats reports which marks and nodes are active at the selection. */
export function activeFormats(editor: Editor): Partial<Record<FormatKey, boolean>> {
  const out: Partial<Record<FormatKey, boolean>> = {};
  for (const k of KEYS) out[k] = editor.isActive(k);
  return out;
}

/** runFormat applies a format bar command; link is handled by the caller (it asks for a URL). */
export function runFormat(editor: Editor, cmd: Exclude<FormatCommand, "link">): void {
  const c = editor.chain().focus();
  switch (cmd) {
    case "bold":
      c.toggleBold().run();
      break;
    case "italic":
      c.toggleItalic().run();
      break;
    case "underline":
      c.toggleUnderline().run();
      break;
    case "strike":
      c.toggleStrike().run();
      break;
    case "bulletList":
      c.toggleBulletList().run();
      break;
    case "orderedList":
      c.toggleOrderedList().run();
      break;
    case "blockquote":
      c.toggleBlockquote().run();
      break;
    case "clear":
      c.unsetAllMarks().clearNodes().run();
      break;
  }
}

/** setLink links the selection to url, or removes the link when url is empty; it returns false for a URL that is not allowed. */
export function setLink(editor: Editor, url: string): boolean {
  const href = url.trim();
  const c = editor.chain().focus().extendMarkRange("link");
  if (href === "") {
    c.unsetLink().run();
    return true;
  }
  if (!isAllowedLink(href)) return false;
  c.setLink({ href }).run();
  return true;
}

/** isBlank reports whether the editor holds no text and no images. */
export function isBlank(editor: Editor): boolean {
  let images = false;
  editor.state.doc.descendants((node) => {
    if (node.type.name === "image") images = true;
    return !images;
  });
  return !images && editor.state.doc.textContent.trim() === "";
}

/**
 * toEditorHTML prepares maild's HTML for the editor: mail marks an empty
 * line as <p><br></p>, which the editor would read as a paragraph holding a
 * line break, so the text typed into it would start on a second line; and
 * quoted images take the page's parts URLs (lib/partURL.ts).
 */
export function toEditorHTML(html: string): string {
  return toPageParts(html).replace(/<p>\s*<br\s*\/?>\s*<\/p>/gi, "<p></p>");
}

/**
 * toMailHTML is the editor's HTML as it is saved and sent: an empty
 * paragraph gets a <br>, without which mail clients draw no line at all;
 * and quoted images get maild's parts URLs back.
 */
export function toMailHTML(html: string): string {
  return toMaildParts(html).replace(/<p><\/p>/g, "<p><br></p>");
}

/**
 * insertImage puts an image at the selection as the draft holds it, a data:
 * URL, when the draft has room for it. It asks at the insertion, of the draft
 * as it is now with the image in it: the UTF-8 bytes of the HTML the draft
 * would save, the image's tag and attributes among them, against limit. It
 * answers false and changes nothing when the draft would be over it.
 */
export function insertImage(editor: Editor, src: string, alt: string, limit: number): boolean {
  const { state, view } = editor;
  const image = state.schema.nodes.image;
  if (!image) return false;
  const tr = state.tr.replaceSelectionWith(image.create({ src, alt }));
  const html = toMailHTML(getHTMLFromFragment(tr.doc.content, state.schema));
  if (new TextEncoder().encode(html).length > limit) return false;
  view.dispatch(tr.scrollIntoView());
  editor.commands.focus();
  return true;
}
