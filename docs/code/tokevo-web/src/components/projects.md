# tokevo-web/src/components/projects

## projects-page.tsx

### `ProjectsPage`

Nothing is read before the permissions are known, so an administrator does not see the member view for a moment. The key holds the person and the organization, so a late answer cannot appear under another account.

## project-breakdown.tsx

### `ProjectBreakdownSheet`

`openedFrom`: The sheet has no trigger element, so the dialog would drop the focus when it closes. It goes back to what opened it.

## project-sheet.tsx

### `ProjectSheet`

The name of an API key is saved with the project, because core does not know key names and the key may be deleted later.

## project-model.ts

### `explanationText`

Leaves out a part below half a cent.

### `weekWindow`

The end of the weekly summary is the next Monday at midnight. The report endpoints take dates and include the last one, so the window ends on Sunday.
