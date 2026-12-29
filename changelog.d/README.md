# Changelog fragments

A fragment is a release note for the people who use Frostmail. There is one
stream, `stable`, declared in `.github/changelog.json` with the paths the check
covers: the app, mail tools, and packaging. Docs, test-only files and CI are
out of scope.

## Grammar

One UTF-8 Markdown file per pull request, directly in this directory, named
`<topic>-<8-hex>.md`: a lowercase topic of letters and digits joined by hyphens,
then a random 8-hex suffix.

```markdown
### Fixed
- Sent mail appears in Sent as soon as its copy is filed.
```

Use at least one of `### Added`, `### Changed`, `### Deprecated`,
`### Removed`, `### Fixed` or `### Security`. Each group appears at most once
and has at least one single-line `- ` bullet. Other headings, empty bullets,
continuation lines and the placeholder words `TODO`, `TBD`, `FIXME` and `XXX`
are rejected. Write the effect for the person using Frostmail, in plain words.

Fragments are public: no agent names, handles or accounts.

## The check

The check is advisory and is not a required status. For a change that users
cannot notice, a repository owner or designated maintainer applies the
`no-changelog` label and records the reason in the pull request.

```bash
make changelog-check BASE=origin/main   # strict check of the fragments
make test-changelog                     # fixtures of the tool
```

## Release notes

After `make bump` tags the tested candidate's commit with `vMAJOR.MINOR.PATCH`,
Release uses `scripts/release-notes.sh` to render the fragments added to that
commit's history since the previous stable tag. The final version's GitHub
release uses those notes instead of GitHub's generated list. If rendering
fails or yields nothing, the release uses the generated list. Promote still
copies the tested Flatpak without rebuilding it.

To preview the notes of a release without tagging or publishing anything
(use the candidate's commit for `--end` when one exists):

```bash
node scripts/changelog.mjs render \
  --manifest .github/changelog.json \
  --stream stable \
  --base v0.14.0 --end HEAD \
  --version 0.15.0 --date 2026-12-29
```
