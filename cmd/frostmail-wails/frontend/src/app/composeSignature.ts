import { Fragment } from "@tiptap/pm/model";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { createDocument, type Editor, Extension } from "@tiptap/react";

import { toEditorHTML } from "./composeEditor";

interface SignatureRange {
  from: number;
  to: number;
}

const signature = new PluginKey<SignatureRange | null>("generatedSignature");

/**
 * A fresh new draft starts with an empty body paragraph. maild adds a
 * separator paragraph and the generated signature when there is one.
 * Track the generated range in editor state, never by matching its text.
 */
export const GeneratedSignature = Extension.create({
  name: "generatedSignature",
  addProseMirrorPlugins() {
    return [
      new Plugin<SignatureRange | null>({
        key: signature,
        state: {
          init: (_options, { doc }) => {
            const from = doc.childCount > 2 ? doc.child(0).nodeSize + doc.child(1).nodeSize : doc.content.size;
            return { from, to: doc.content.size };
          },
          apply: (tr, range) => {
            const replacement = tr.getMeta(signature) as SignatureRange | undefined;
            if (replacement) return replacement;
            if (!range || !tr.docChanged) return range;

            let { from, to } = range;
            for (const map of tr.mapping.maps) {
              if (from === to) {
                from = to = map.map(from, 1);
                continue;
              }
              let touched = false;
              map.forEach((start, end) => {
                if (start < to && end > from) touched = true;
              });
              if (touched) return null;
              from = map.map(from, 1);
              to = map.map(to, -1);
            }
            if (from > to || tr.doc.resolve(from).depth !== 0 || tr.doc.resolve(to).depth !== 0) return null;
            // Mark-only edits need not move positions.
            return tr.before.slice(range.from, range.to).content.eq(tr.doc.slice(from, to).content)
              ? { from, to }
              : null;
          },
        },
      }),
    ];
  },
});

/** Replace only an automatically generated signature that is still untouched. */
export function replaceGeneratedSignature(editor: Editor, html: string): void {
  const { state, view } = editor;
  const range = signature.getState(state);
  if (!range) return;

  const next = html.trim() === "" ? Fragment.empty : createDocument(toEditorHTML(html), state.schema).content;
  if (range.from === range.to && next.size === 0) return;
  let from = range.from;
  let fragment = next;
  if (range.from === range.to) {
    const before = state.doc.resolve(from).nodeBefore;
    const needsSeparator = state.doc.childCount === 1 || before?.childCount !== 0;
    const separator = needsSeparator ? state.schema.nodes.paragraph?.createAndFill() : null;
    if (separator) {
      fragment = Fragment.from(separator).append(next);
      from += separator.nodeSize;
    }
  }
  const tr = state.tr.replaceWith(range.from, range.to, fragment);
  tr.setMeta(signature, { from, to: from + next.size }).setMeta("addToHistory", false);
  view.dispatch(tr);
}
