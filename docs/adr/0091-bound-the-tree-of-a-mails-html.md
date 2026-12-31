# 0091 — Bound the tree of a mail's HTML

- **Status:** Proposed
- **Date:** 2026-12-31

## Context

The sanitizer works on the tree that `golang.org/x/net/html` makes of a
mail's HTML, and the parser puts no limit on its size. The size of the mail
does not bound it, and neither does the number of its tags: a formatting
element that is still open when its paragraph ends is opened again, as a copy,
in what follows. With 500 of them open, each later `<p>x` adds 500 nodes. A
mail of 50 KB took 2.6 GB to render, and one of 1 MB ended a `maild` that was
limited to 9 GB of address space.

Which elements come back depends on the parser's state. The parser has no
option for a limit and no callback.

## Decision

`mimex.ParseHTML` replaces `html.Parse` for mail. It gives the parser one
token at a time, through the reader the parser reads from. Before each token
it adds what the last one cost, and it stops at a limit. To see which
elements were opened again it looks, by reflection, at the parser's 2
unexported lists: the open elements and the active formatting elements. It
only reads them. A parse option gives it the parser.

A mail over the limit is shown as text, made without a tree
([rendering design](../design/rendering.md)).

## Consequences

- Below the limit the tree is the one `html.Parse` makes, so the sanitizer's
  output does not change. A test and a fuzz test compare the 2.
- Parsing takes longer: a generated newsletter of 5 MB opened in about 0.3 s
  instead of 0.2 s.
- An update of `golang.org/x/net` can rename the fields. `ParseHTML` then
  returns an error for all HTML, so the tests of the update fail.
- A dense HTML table of more than about 10 MB loses its formatting.

## Alternatives considered

- **A limit on bytes or tokens:** the mail of 50 KB above has 25,000 tokens,
  fewer than a large newsletter.
- **An estimate from the tags alone:** it has to follow the parser's rules for
  scopes, tables and misnested tags, and an error in it is either a way past
  the limit or a newsletter without its formatting.
- **A copy of the parser with a limit in it:** about 3,000 lines to keep, which
  would no longer get the fixes of `golang.org/x/net`.

## References

- Shapes: [design/rendering.md](../design/rendering.md)
- Builds on: [ADR-0005](0005-html-mail-rendering.md), [ADR-0090](0090-read-attached-mail-in-the-desktop-reader.md)
- Code: `internal/mimex/htmltree.go`
