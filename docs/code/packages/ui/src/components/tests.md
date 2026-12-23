# packages/ui/src/components: tests

## checkbox.stories.tsx

### `ToggleInteraction`

Interaction test: clicking toggles checked state and back, and a disabled checkbox ignores clicks. `test-storybook` runs it.

## command.stories.tsx

### `meta`

- `config: {`: cmdk renders CommandList as \<div role="listbox"> and CommandGroup as \<div cmdk-group role="presentation"> wrapping \<div cmdk-group-items role="group"> which contains the role="option" items. Per WAI-ARIA 1.2 listbox MAY contain groups that contain options, so this structure is valid. axe's `aria-required-children` rule looks only at direct children and flags it as a violation. Tracking upstream cmdk issue separately; for now disable just this rule for Command stories so the genuine a11y of the rest of the surface still gets enforced.

## dialog.stories.tsx

### `OpenCloseInteraction`

Interaction test: the trigger opens the dialog (rendered in a portal), and Cancel closes it. Uses `screen` because the content mounts on document.body.

## dropdown-menu.stories.tsx

### `OpenMenuInteraction`

Interaction test: the trigger opens the menu (portalled), items are reachable, and Escape closes it.

## progress.stories.tsx

### `meta`

- `args: { value: 60, "aria-label": "Loading progress" },`: aria-progressbar-name: progressbar role requires an accessible name. In real product code, consumers should pass aria-label or wrap with a visible label; the demo provides a generic label so axe doesn't fail the stories.

## select.stories.tsx

### `SelectOptionInteraction`

Interaction test: opening the trigger reveals the listbox (portalled), and choosing an option updates the trigger's displayed value.

## sidebar.stories.tsx

### `Default`

Canonical desktop sidebar — fixed-width left rail with menu, badges, and an active item. The active item shows the Blaze Orange accent on its left edge.

### `IconCollapsed`

Collapsed icon-only mode. Tooltips on hover reveal the labels of icon buttons — wired automatically via the `tooltip` prop on SidebarMenuButton.

### `WithSubmenu`

Nested menus (one level deep) — useful for grouping related routes under a section header. The sub-menu collapses with the parent when the sidebar goes icon-only.

### `InsetVariant`

Inset variant — main content sits in a rounded card adjacent to the sidebar instead of flush against the viewport. Used when you want the content to feel like an inset panel within a larger app shell.

## switch.stories.tsx

### `meta`

- `args: { "aria-label": "Toggle setting" },`: Bare Switch stories need an accessible name; in real product code consumers wrap in a \<Label>, but the standalone demo needs aria-label so axe doesn't fail button-name.

## table.stories.tsx

### `FullBleedInCard`

Canonical full-bleed table card — the list-page pattern (e.g. the console's API-keys table). Card's default `py-6` is meant for prose-like content; a table should fill the card edge-to-edge instead. `py-0 gap-0` remove the padding bands, `overflow-hidden` clips rows to the rounded corners, and `CardContent p-0` lets the table own its spacing.

## tabs.stories.tsx

### `SwitchTabsInteraction`

Interaction test: clicking a tab activates it and swaps the visible panel. `test-storybook` runs it, with the axe scan.

## toggle-group.stories.tsx

### `Segmented`

Brand-tinted segmented control — the canonical pattern for picking ONE view mode from a small bordered set (List / Gantt / Calendar etc.). Soft Blaze Orange active state keeps the selection visible without making each chip scream like a primary CTA.

### `SegmentedDefault`

Same segmented variant but at `default` size (~h-9) and four options. Demonstrates the variant scales from tight filter rows to comfortable view-picker rows without changing the class string.

### `SegmentedMultiple`

Multi-select filter chips — each priority/tag can be toggled independently. Uses type="multiple"; ToggleGroup keeps the array of active values.

## utilities.stories.tsx

### `TextEyebrow`

`text-eyebrow` typography utility across multiple surfaces. Use for above-headline small-caps section labels.

## workspace-account-menu.stories.tsx

### `InShell`

The menu reads the rail's state, so it only renders inside a shell.

### `OnAccountPage`

On one of the person's own pages the row reads as the current place.

## command-palette.test.tsx

cmdk relies on scrollIntoView and ResizeObserver, and the dialog on matchMedia (mobile detection); jsdom lacks all three.

## workspace-account-menu.test.tsx

The sidebar primitive reads a media query for its mobile branch.

Radix positions menus with floating-ui, which observes element size.

## workspace-shell.test.tsx

The sidebar primitive reads a media query for its mobile branch.

### `WorkspaceShell`

- `expect(screen.getByRole("link", { name: "Acme" })).toBeTruthy();`: Breadcrumb trail: the last crumb is the current page, the first is a link.
- `const visibleTrigger = () => {`: jsdom applies no stylesheet, so "visible on desktop" means not `md:hidden`. The edge rail also answers to "Toggle Sidebar" but is out of the tab order.
- `expect(document.activeElement).toBe(expand);`: Focus follows the toggle to where it now lives, so a keyboard user can toggle straight back.
