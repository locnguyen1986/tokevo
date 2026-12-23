// Single source of truth for RBAC admin UX strings. Every new component or
// modified part of rbac-management.tsx that references user-facing copy
// MUST import from here — no inline literals.

export const RBAC_COPY = {
  page: {
    subtitle:
      "Who can do what. Make someone an Admin to run things, or a Member to use them. Roles, permissions and the audit trail are under Advanced.",
    showAdvanced: "Advanced",
    hideAdvanced: "Hide advanced",
  },
  rolesTab: {
    viewModeList: "List",
    viewModeTree: "Hierarchy",
    viewModeDiagram: "Diagram",
    subtitle:
      "Roles are reusable templates. Assign them to people with Grant role.",
    helpPanelTitle: "How RBAC works here",
    helpPanelBody:
      "A role is a named bundle of permissions, scoped to either platform or organization. The role set is fixed: use Grant role to give a person one of these roles on a specific scope. Permissions themselves are defined in code.",
    helpPanelDismiss: "Got it",
  },
  permissionsTab: {
    grantedByTooltip:
      "How many roles include this permission directly (not via inheritance).",
    usedByLabel: (count: number) =>
      `Used by ${count} ${count === 1 ? "route" : "routes"}`,
    usedByZero: "Not used by any route",
    usedByTooltip:
      "Number of HTTP routes whose RoutePolicy.Permission is set to this permission. Counted at server boot from the route manifest.",
  },
  diagram: {
    loading: "Laying out diagram…",
    emptyRoles: "No roles to show",
    inheritsPrefix: "extends ",
    levelLabels: {
      platform: "Platform Level",
      org: "Organization Level",
    },
    rolesCount: (n: number) => `${n} role${n === 1 ? "" : "s"}`,
  },
} as const;

export const RBAC_LOCAL_STORAGE_KEYS = {
  rolesViewMode: "rbac.rolesViewMode",
  howRbacWorksDismissed: "rbac.howRbacWorksDismissed",
} as const;
