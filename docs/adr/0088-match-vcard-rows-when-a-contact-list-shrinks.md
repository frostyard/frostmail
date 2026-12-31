# 0088 — Match vCard rows when a contact list shrinks

- **Status:** Proposed
- **Date:** 2026-12-31

## Context

Under ADR-0030's positional rule, removing the first phone number can
rewrite its source line with the second number and delete the second
line. Preferences and provider parameters then follow the position, not
the surviving number. Contact lists carry values and labels, not row IDs.

## Decision

For email, phone, address and URL lists, keep positional rewriting when
the list stays the same length or grows. To decide whether an email list
shrank, count distinct source addresses after trimming whitespace and
folding case.

When a list shrinks, match source rows by value and label first, then by
value alone. Compare email values by the same normalized address and
compare address fields without the label. For a duplicate email the
patch does not explicitly repeat, use the first source line, borrowing a
later label if needed. Within unmatched gaps, match by nonempty label,
then pair by position. If the matches would leave the rows out of order,
fall back to positional rewriting.

Rewrite matched lines in place, insert unmatched values as new lines in
request order, and delete unmatched old lines. On this matching path,
remove a deleted line's group `X-AB*` lines only if no non-`X-AB*`
property in the group survives, including properties from other lists.
The positional path still removes a surplus line's group `X-AB*` lines.

## Consequences

Metadata such as `PREF` stays with distinguishable surviving rows on the
matching path. Without row IDs, a changed row can still be
indistinguishable from a removal and an addition.

## Alternatives considered

- **Always rewrite by position:** deleting an earlier row can transfer its
  metadata to a surviving value.

## References

- Shapes: [PIM design](../design/pim.md#editing)
- Supersedes in part [ADR-0030](0030-edit-contacts-and-events-as-patches.md):
  line matching and group cleanup when a contact list shrinks.
