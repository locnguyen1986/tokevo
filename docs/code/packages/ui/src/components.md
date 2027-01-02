# packages/ui/src/components

## brand-logo.tsx

### `BrandLogoProps`

`BrandLogo` is the one lockup every Tokevo surface shares: the Tokevo wordmark. It is a design-system primitive so the customer app and the admin console render the same brand from the same code.

The first letter is Tok, the mascot ([brand](../../../../brand.md)), painted with `--brand-mark`. The other letters are painted with `currentColor`, so they follow the surrounding text colour: a dark sidebar, a hard-coded light card and the docs site all read correctly without shipping per-theme assets.

- `wordmark` — pass `null` to collapse to Tok alone (collapsed sidebars). Any other value renders the full wordmark; a string value is also used as the accessible label.
- `product` — a quiet secondary label ("Admin", "Console") rendered after the wordmark, for surfaces that must say which product they are.

### `BrandLogoProps.size`

Height of the wordmark.

### `TOK_PLACE`, `LETTER_PATHS`

Tok, head on the x-height and foot on the baseline, then the letters o, k, e, v, o. The eyes are holes, so the surface shows through. `TOK_BOLD` makes them a little larger, because the wordmark is small.

### `LogoTok`

Only the eyes move, and only now and then, because the logo is on screen all day.

### `TokevoWordmark`

The full "Tokevo" wordmark.

### `TokevoMark`

Tok alone, for collapsed rails.

## command-palette.tsx

### `CommandPaletteItem`

`CommandPalette` is the ⌘K / Ctrl+K jump box a workspace expects: a searchable list of destinations and actions, grouped, opened from a keyboard shortcut or the trigger button in the navbar.

It is data-driven so the host app owns the items (routes, permissions) and this primitive owns the behaviour (shortcut, dialog, search, grouping).

### `CommandPaletteItem.group`

Group heading the item sits under, e.g. "Organization" or "Actions".

### `CommandPaletteItem.hint`

Extra text shown quietly beside the title and searched too.

### `CommandPaletteItem.shortcut`

Right-aligned shortcut label, e.g. "G then K". Display only.

### `CommandPaletteProps.open`

Controlled open state; omit to let the palette manage it.

### `CommandPaletteProps.hotkey`

Set false to disable the global ⌘K / Ctrl+K binding.

### `CommandPaletteTrigger`

`CommandPaletteTrigger` is the navbar button that opens the palette: a quiet search field look on wide screens, an icon on narrow ones.

## index.ts

Barrel — all @tokevo/ui primitives.

## page-header.tsx

### `PageHeaderProps`

`PageHeader` is the page-level intro block rendered inside a layout's main content area — title, description, and an optional actions slot on the right. Pair with a layout chrome strip (top navbar + tabs) so the `PageHeader` sits \*below\* navigation, not as a replacement for it. Use one per page (or one per active tab within a page).

Composition rules:

- `title` renders as an `<h2>` by default. Pass `as="h1"` for layout-level usage (a column-spanning page title above section content) so the page keeps a real `<h1>` for assistive tech.
- `icon` is a slot — any ReactNode. Consumers typically pass a lucide icon at `size-6 text-muted-foreground` size.
- `actions` sit top-right and align to the title row, not the description.

### `PageHeaderProps.as`

Heading level for the title. Default `h2` for section-level use.

## second-factor.tsx

Shared by the sign-in pages of both apps and the account settings. It holds no API calls: the caller passes them in, and an Error they throw is shown as its message. The key is text, because the workspace has no QR code library; `otpauth_uri` opens an app on the same device.

### `SecondFactorForm`

The code is emptied after every attempt, because no code works twice.

### `SecondFactorSignIn`

The set-up starts with a button and not when the page opens: every start replaces the key, and React may run an effect twice.

## sidebar.tsx

### `SidebarProvider`

- `const [_open, _setOpen] = React.useState(defaultOpen);`: Internal state for open. Cookie-persisted across sessions so the user's "I collapsed the sidebar" preference survives reload — same mechanism shadcn's canonical sidebar uses. Server starts with `defaultOpen`; the mount-time effect below hydrates from the cookie if present (SPA + SSR-safe both work this way).

Hydrate from cookies on mount. Runs once (no deps) — re-hydration on re-renders would clobber user toggles. If the cookie is missing or malformed, the state stays at the `defaultOpen` initial value. Guarded by `typeof document` so SSR doesn't crash.

- `}, [isMobile, setOpen]);`: setOpenMobile is a stable useState setter, so it is intentionally not a dependency.
- `React.useEffect(() => {`: Cmd/Ctrl+B toggles. Matches Notion / Linear / VS Code convention.
- `const state = open ? "expanded" : "collapsed";`: data-state for Tailwind variant selectors (expanded vs collapsed).
- `[`: setOpenMobile is a stable useState setter and intentionally omitted.

### `Sidebar`

- `<div`: Sidebar gap that pushes the inset content over.

### `SidebarRail`

- `"hover:after:bg-sidebar-border absolute inset-y-0 z-20 hidden w-4 -translate-x-1/2 cursor-pointer transitio...`: A click target, not a resize handle: it only toggles, so it must not wear a resize cursor that promises dragging.

### `SidebarGroupAction`

- `"after:absolute after:-inset-2 md:after:hidden",`: Bigger hit target on mobile.

### `sidebarMenuButtonVariants`

- `"peer/menu-button relative flex w-full items-center gap-2 overflow-hidden rounded-md p-2 text-left text-sm ...`: Active state ships with a 2px brand left accent (::before), bg-tint, and font-medium. focus-visible ring is 3px (matches Button) with a ring-offset against the sidebar surface so it's visible on cream bg.

### `SidebarMenuSkeleton`

- `const width = React.useMemo(`: Random width 50%–90% so a stack of skeleton rows looks like real text (which doesn't end at the same column). Memoized so the row doesn't re-randomize on re-render — Math.random()'s non-determinism is the whole point here.

## sonner.tsx

### `Toaster`

Themed sonner Toaster wired to brand tokens.

Defaults `theme` to "system" so the toaster follows the OS preference unless overridden. Consumers that already have a theme provider can pass `theme={resolvedTheme}` explicitly to keep them in sync.

## stat-card.tsx

### `StatCardProps`

`StatCard` is the KPI tile every dashboard in Tokevo used to hand-roll: an eyebrow label, a large tabular number, an optional hint line and an optional icon. One primitive means one density, one type ramp and one loading skeleton across the overview pages.

- `value` renders in `tabular-nums` so columns of tiles line up.
- `loading` swaps the value for a skeleton of the same height, so the grid does not jump when data lands.
- `tone` colours the icon well with a semantic token, never a palette hue.

## table.tsx

### `Table`

`tabIndex={scrolls ? 0 : undefined}`: A table wider than its place scrolls sideways, and a keyboard can scroll only what it can focus. A table that fits is no extra stop.

## theme.tsx

### `Theme`

Theme handling for every Tokevo surface.

The design tokens switch on a `.dark` class on `<html>` (see tokens.css), so a surface that never adds that class is permanently light no matter what the user's OS says — which is exactly what happened to the admin console. This provider is the one place that class is managed:

- `theme` is `light | dark | system`; `system` follows `prefers-color-scheme` and re-evaluates when the OS setting changes.
- the choice persists under `storageKey` (default `theme`);
- `legacyValues` maps retired stored values onto a current one, once, so an app that used to ship extra themes can migrate silently.

`ThemeToggle` is the matching control: a quiet icon button with a three-way menu. It uses the View Transitions API for a circular reveal when the browser supports it and degrades to an instant switch otherwise. `ThemeMenuRow` is the same choice as a row inside an existing menu (the workspace account menu), for a host that folds the theme in there instead.

### `ThemeContextValue.resolvedTheme`

The theme actually applied: `system` resolved against the OS.

### `ThemeProviderProps.legacyValues`

Retired stored values → the theme they should become.

### `ThemeProvider`

- `}`: Storage can be unavailable (private mode, blocked); the in-memory choice still applies for this session.

### `revealTheme`

Applies `next` as a circle growing from `origin` where the browser has the View Transitions API, instantly otherwise.

- `});`: The theme is already applied; the reveal is decoration.

### `ThemeToggleProps.size`

Button size; `icon-sm` fits a 52px navbar.

### `ThemeMenuRow`

Render inside a `DropdownMenuContent`: one row, "Theme" beside a Light / Dark / System segmented control. A submenu would need room beside the menu, and a full-width menu on a phone has none. Picking keeps the menu open so the change is visible, and the reveal grows from the option picked.

## toggle-group.tsx

### `ToggleGroup`

- `"data-[variant=segmented]:border data-[variant=segmented]:border-border data-[variant=segmented]:overflow-h...`: segmented: bordered group container. Internal dividers are added on each ITEM via `border-l` + `first:border-l-0` (see ToggleGroupItem below) — Tailwind's `divide-x` utility didn't compose reliably with the data-variant modifier, so the divider lives on the item.

### `ToggleGroupItem`

- `"shrink-0 rounded-none shadow-none first:rounded-l-md last:rounded-r-md focus:z-10 focus-visible:z-10",`: Items size to their content (drop `flex-1`). With flex-1, all items were forced to the widest item's basis-0 distribution, so longer text labels like "Calendar" overflowed their cell and `justify-center` shoved the icon up against the divider. Content-sized items grow naturally and stay aligned with their padding.
- `"data-[variant=outline]:border-l-0 data-[variant=outline]:first:border-l",`: outline variant has a border on every item; cancel the doubled-up border between items by removing the left border on non-first.
- `"data-[variant=segmented]:border-l data-[variant=segmented]:border-border data-[variant=segmented]:first:bo...`: segmented variant has no per-item border; we add a 1px left divider to every item EXCEPT the first so neighbors are visually separated without doubling up.

## toggle.tsx

### `toggleVariants`

- `segmented:`: Brand-tinted active state, used for segmented controls / filter chips. Inactive reads as muted text; active is soft brand tint + brand text so multiple active chips don't fight for attention.
- `xs: "h-7 px-2 min-w-7 text-xs gap-1",`: Tighter than `sm` — matches the h-7 / text-[11px] segmented toggles used for view switchers and filters.

## workspace-account-menu.tsx

### `WorkspaceAccountMenuItem`

`WorkspaceAccountMenu` is the signed-in person's row at the foot of the workspace rail, where Claude, ChatGPT and most workspace apps keep it. Pass it through `WorkspaceShell`'s `footer` slot, after any quiet links.

It answers "who am I": avatar, name and email on the row; the host's own account pages, the theme and Log out in the menu. "Which organization am I acting in" belongs to the switcher at the top of the rail, so organization actions do not go here.

In the icon rail it shrinks to the avatar (the name becomes a tooltip) and the menu opens to the right; expanded, it opens upward at the row's width. On mobile the row sits in the drawer, and picking a page closes the drawer.

Needs a `ThemeProvider` above it.

### `WorkspaceAccountMenuProps.items`

Account pages, in order, between the identity and the theme choice.

### `WorkspaceAccountMenuProps.active`

The person is on one of their own account pages. The row then reads as the current place, the way an active rail item does.

### `accountInitials`

Two letters: first and second word, or the start of a single word. An email uses its local part, so "ada.lovelace@…" reads "AL". Exported so a host's account page shows the same letters as the row.

## workspace-shell.tsx

### `WorkspaceNavItem`

`WorkspaceShell` is the one application frame every Tokevo console renders: a collapsible rail on the left (icon mode on desktop, a drawer on mobile, ⌘B / Ctrl+B to toggle), a 52px navbar across the top of the content area carrying breadcrumbs and page-level controls, and a centred content column.

It is data-driven and router-agnostic:

- `nav` describes the rail as groups of items; the host passes `renderLink` so items become its router's `<Link>` (with prefetching, active state…) rather than plain anchors.
- `brand`, `header`, `footer` are slots into the rail; `navbarStart`, `breadcrumbs`, `navbarEnd` are slots into the top bar.

The rail collapses to icons; `SidebarMenuButton` shows each item's title as a tooltip in that state, so nothing is lost. Nested items (a section with sub-pages) render as a sub-menu when expanded and fold into their parent when collapsed.

### `WorkspaceNavItem.badge`

Rendered as a small trailing badge (count, "new").

### `WorkspaceShellProps.brand`

Rail header: the brand lockup. Rendered beside the collapse trigger.

### `WorkspaceShellProps.brandCollapsed`

What the brand collapses to (usually the mark alone).

### `WorkspaceShellProps.header`

Below the brand, above the nav: an org switcher, a search field…

### `WorkspaceShellProps.footer`

Rail footer: quiet links, then the signed-in person (`WorkspaceAccountMenu`).

### `WorkspaceShellProps.breadcrumbs`

Navbar: crumbs for where the user is. Rendered when non-empty.

### `WorkspaceShellProps.navbarStart`

Navbar: left slot (rare — a back button).

### `WorkspaceShellProps.navbarEnd`

Navbar: right slot — page-level controls and the command palette trigger.

### `WorkspaceShellProps.contentWidth`

Content column width. `wide` for dense management tables.

### `WorkspaceShellProps.defaultOpen`

Default open state on first visit (cookie wins afterwards).

### `WorkspaceSidebarTrigger`

The rail toggle sits beside the brand while the rail is expanded and in the navbar while it is collapsed (the icon-width rail has no room for it), so collapsing never leaves the desktop without a visible way back. On mobile the navbar one opens the drawer and the rail one, inside it, closes it.

Toggling swaps which of the two is shown, so `focusHandoff` carries focus across — a keyboard user can toggle straight back instead of landing on \<body>.

- `focusHandoff.current = !isMobile && document.activeElement === event.currentTarget;`: The mobile drawer manages its own focus (trap, then restore).

## tok.tsx

### `useTok`

Gives a path to a `TokPlayer`. React draws the path once, in its still form, and the player changes `d` after that, so a moving Tok causes no renders.

### `Tok`

`cheer` plays `happy` once and goes back to `state`. A sleeping Tok opens its eyes when the pointer is on it.
