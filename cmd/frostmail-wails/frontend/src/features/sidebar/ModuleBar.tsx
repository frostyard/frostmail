// The module bar at the bottom of every sidebar (docs/specs/pim-ui.md,
// Module bar), with a button and shortcut tooltip for each built module.
import { Calendar, ListChecks, type LucideIcon, Mail, Users } from "lucide-react";

import { MODULE_LABEL, MODULE_SHORTCUT, type Module } from "../../lib/modules";

/** MODULE_ICONS is each module's icon, here and in a narrow window's tabs (ModuleTabs). */
export const MODULE_ICONS: Record<Module, LucideIcon> = {
  mail: Mail,
  calendar: Calendar,
  people: Users,
  tasks: ListChecks,
};

/** ModuleBarProps are the module bar's inputs. */
export interface ModuleBarProps {
  /** The modules that are built, in module order. */
  modules: readonly Module[];
  current: Module;
  onSelect: (m: Module) => void;
  /** Keep the old pane focused until a pointer click actually switches modules. */
  preserveFocus?: boolean;
}

/** ModuleBar switches between the window's modules. */
export function ModuleBar({ modules, current, onSelect, preserveFocus }: ModuleBarProps) {
  return (
    <div
      role="toolbar"
      aria-label="Modules"
      className="flex h-[44px] shrink-0 items-center gap-1 border-t border-separator bg-sidebar px-3"
    >
      {modules.map((module) => {
        const Icon = MODULE_ICONS[module];
        return (
          <button
            key={module}
            type="button"
            aria-label={MODULE_LABEL[module]}
            title={`${MODULE_LABEL[module]} (${MODULE_SHORTCUT[module]})`}
            aria-pressed={module === current}
            onMouseDown={(event) => {
              if (preserveFocus && module !== current && event.button === 0) event.preventDefault();
            }}
            onClick={() => onSelect(module)}
            className="flex h-7 w-9 items-center justify-center rounded-md hover:bg-selection-inactive"
          >
            <Icon size={18} aria-hidden="true" className={module === current ? "text-accent" : "text-secondary"} />
          </button>
        );
      })}
    </div>
  );
}
