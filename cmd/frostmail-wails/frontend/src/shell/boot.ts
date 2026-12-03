// The first module main.tsx loads: it applies the window's role before any
// other module reads it (some read it as they load, as the settings pane's
// store does).
import { applyRole } from "./role";

applyRole();
