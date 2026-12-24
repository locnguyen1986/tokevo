# tokevo-web/src/components/insights

## insights-member-page.tsx

### `ScopedMemberInsights`

- `const members = useOrgMembers(authority.canViewDirectory ? activeOrg?.id : null, authority.canViewDirectory);`: Identity from the directory where readable; the sessions carry name and email too, so a usage administrator without directory access still sees who this is.
- `const firstPage = useAnalyticsQuery(`: The member's own name from their sessions, for the header when the directory is not readable.

## insights-page.tsx

Insights (formerly Pulse): who is coding through Tokevo right now, and when the organisation, a team or one person works. An ADMINISTRATOR view the organisation has to switch on: it renders for holders of org.admin (owners and admins — not billing administrators) at the active organisation, once the organisation's `insights` feature resolves ON (a platform administrator toggles it in the platform console). Every scope is the organisation-admin analytics surface narrowed by a pinned filter, and the controls live in the URL so a drilled-in view is a link:

```text
/insights?scope=org
/insights?scope=team&team=3&grain=member_hour
/insights?scope=org&filter_team=3&model=claude-opus-5&client=claude-code&q=james
/insights?scope=me&session=<row id>
/insights/members/<user id>          — one person (insights_.members.$userId.tsx)
/activities?scope=org&session=<row id> — the sessions list alone (activities.tsx)
```

Activities is the same page at view="activities": the same scopes, range, filters and search in the same URL shape, showing only the Sessions list; a session opens in the side panel on either page.

The navbar's Simple / Advanced depth decides how much of each view shows: Simple is who is here, the digest and the People table; Advanced adds the trend, the counters, cost, rhythm and reliability.

### `serializeState`

- `if (state.filters.teamId) out.filter_team = String(state.filters.teamId);`: `team` is the Team scope's picker; the organization-scope Team filter travels as `filter_team` so the two never collide in one link.

### `InsightsPage`

- `const captureOn = orgFeatureOn(orgFeatures.features, ORG_FEATURE_DATA_CAPTURE) && authority.canViewInsights;`: Captured data joins the Insights tabs for administrators once the organization's `data_capture` feature is on (/insights/captures).
- `const directory = useTeamsDirectory(authority.canViewOrgUsage ? activeOrg?.id : null);`: Teams for the picker: administrators read the directory.
- `const orgMembers = useOrgMembers(authority.canViewDirectory ? activeOrg?.id : null, authority.canViewDirect...`: The roster names who sent nothing; read only where the caller may read the directory (usage authority alone does not open it).
