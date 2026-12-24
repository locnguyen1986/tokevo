import { Search } from "lucide-react";
import * as React from "react";

import { cn } from "../lib/utils";
import { Button } from "./button";
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandShortcut,
} from "./command";
import { Kbd, KbdGroup } from "./kbd";

interface CommandPaletteItem {
  id: string;
  group: string;
  title: string;
  hint?: string;
  icon?: React.ReactNode;
  shortcut?: string;
  keywords?: string[];
  onSelect: () => void;
}

interface CommandPaletteProps {
  items: CommandPaletteItem[];
  placeholder?: string;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  hotkey?: boolean;
}

function CommandPalette({
  items,
  placeholder = "Search pages and actions…",
  open: controlledOpen,
  onOpenChange,
  hotkey = true,
}: CommandPaletteProps) {
  const [uncontrolledOpen, setUncontrolledOpen] = React.useState(false);
  const open = controlledOpen ?? uncontrolledOpen;
  const setOpen = React.useCallback(
    (next: boolean) => {
      setUncontrolledOpen(next);
      onOpenChange?.(next);
    },
    [onOpenChange],
  );

  React.useEffect(() => {
    if (!hotkey) return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setOpen(!open);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [hotkey, open, setOpen]);

  const groups = React.useMemo(() => {
    const order: string[] = [];
    const byGroup = new Map<string, CommandPaletteItem[]>();
    for (const item of items) {
      if (!byGroup.has(item.group)) {
        order.push(item.group);
        byGroup.set(item.group, []);
      }
      byGroup.get(item.group)?.push(item);
    }
    return order.map((g) => ({ group: g, items: byGroup.get(g) ?? [] }));
  }, [items]);

  return (
    <CommandDialog open={open} onOpenChange={setOpen} title="Command palette" description={placeholder}>
      <CommandInput placeholder={placeholder} aria-label="Search pages and actions" />
      <CommandList>
        <CommandEmpty>Nothing matches.</CommandEmpty>
        {groups.map(({ group, items: groupItems }) => (
          <CommandGroup key={group} heading={group}>
            {groupItems.map((item) => (
              <CommandItem
                key={item.id}
                value={[item.title, item.hint, ...(item.keywords ?? [])].filter(Boolean).join(" ")}
                onSelect={() => {
                  setOpen(false);
                  item.onSelect();
                }}
                data-slot="command-palette-item"
              >
                {item.icon}
                <span className="truncate">{item.title}</span>
                {item.hint && <span className="truncate text-muted-foreground">{item.hint}</span>}
                {item.shortcut && <CommandShortcut>{item.shortcut}</CommandShortcut>}
              </CommandItem>
            ))}
          </CommandGroup>
        ))}
      </CommandList>
    </CommandDialog>
  );
}

function CommandPaletteTrigger({
  onClick,
  className,
  label = "Search",
}: {
  onClick: () => void;
  className?: string;
  label?: string;
}) {
  const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={onClick}
      data-slot="command-palette-trigger"
      className={cn(
        "h-8 justify-start gap-2 px-2 text-muted-foreground font-normal sm:w-56 sm:pr-1.5",
        className,
      )}
      aria-label={`${label} (${isMac ? "⌘" : "Ctrl"}+K)`}
    >
      <Search />
      <span className="hidden flex-1 text-left sm:inline">{label}</span>
      <KbdGroup className="hidden sm:flex">
        <Kbd>{isMac ? "⌘" : "Ctrl"}</Kbd>
        <Kbd>K</Kbd>
      </KbdGroup>
    </Button>
  );
}

export { CommandPalette, CommandPaletteTrigger, type CommandPaletteItem, type CommandPaletteProps };
