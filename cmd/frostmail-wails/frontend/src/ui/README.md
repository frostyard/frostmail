# Frostmail's web UI primitives

These are the parts Frostmail used from the MIT-licensed FrostUI web kit:
[`frostyard/frostui`, `suite/web` at `suite/v0.8.0`](https://github.com/frostyard/frostui/tree/0cef0967ce630533b53a4b92c36d702ae3149536/suite/web).
That release moved the code and history from Lodge's `ui/v0.7.0` without
changing its styles, API, or tokens. The applicable
[MIT license](../../public/licenses/frostui-web/LICENSE) and
[Inter font notice (OFL-1.1)](../../public/licenses/frostui-web/NOTICE) ship
in both frontend builds.

This directory holds `IconButton`, `Menu`, `Sheet`, `Splitter`, their class
helper, the narrow media query and hook, and the four stylesheets imported
by `src/styles/app.css`. It does not take the package's entry points,
unused components, base stylesheet, shell theme helpers, or build tooling.
Frostmail retains its existing window buttons and uses its existing Inter
pin. The relevant upstream component, media, token, and contrast tests run
in Frostmail's frontend check.
