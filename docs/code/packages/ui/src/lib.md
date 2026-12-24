# packages/ui/src/lib

## use-mobile.ts

### `useIsMobile`

useIsMobile — returns true when viewport width \< 768px.

For primitives that change shape on small screens: Sidebar becomes a sheet and CommandDialog does not open the keyboard. Consumers can also use it directly.

## utils.ts

### `cn`

cn() — class-name composition helper used by every @tokevo/ui component.

Wraps clsx (conditional class joining) and tailwind-merge (conflict resolution for Tailwind utilities — e.g. `cn("p-2", "p-4")` yields `"p-4"`, not `"p-2 p-4"`). Standard shadcn-style helper.
