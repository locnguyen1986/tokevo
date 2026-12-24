# tokevo-web/src/routes/people

## members_.$userId.tsx

### `Route`

/people/members/$userId — one member. With ?team=\<id> the view is the usage attributed to that TEAM for this member (the roster drill-in); without it, the member's usage across the organization.

## teams_.$teamId.tsx

### `Route`

/people/teams/$teamId — one team: its roster and the usage attributed to it. The trailing underscore keeps it a sibling of /people/teams rather than a child rendered inside the teams table.

## teams_.$teamId_.settings.tsx

### `Route`

/people/teams/$teamId/settings — rename, retype, move, ownership, archive, delete, and the organization's team kinds. Structure writes need org.admin, the same gate team creation has always had.
