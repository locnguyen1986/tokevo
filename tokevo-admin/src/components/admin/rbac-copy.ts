// Single source of truth for RBAC admin UX strings. Every new component or
// modified part of rbac-management.tsx that references user-facing copy
// MUST import from here — no inline literals.

export const RBAC_COPY = {
  rolesTab: {
    viewModeList: "List",
    viewModeTree: "Hierarchy",
    viewModeDiagram: "Diagram",
    subtitle:
      "Roles are reusable templates. Assign them to people on the Assignments tab.",
    helpPanelTitle: "How RBAC works here",
    helpPanelBody:
      "A role is a named bundle of permissions, scoped to either platform or organization. The role set is fixed: head to the Assignments tab to bind one of the existing roles to a specific person on a specific scope. Permissions themselves are defined in code.",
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
