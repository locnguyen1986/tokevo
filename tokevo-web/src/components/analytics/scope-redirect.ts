interface ScopeRedirectInput {
  contextMatches: boolean;
  requestedScope: "me" | "team" | "org" | undefined;
  memberOrgAvailable: boolean | null;
  memberId: string | undefined;
}

export function shouldFallBackToOwnUsage({ contextMatches, requestedScope, memberOrgAvailable, memberId }: ScopeRedirectInput): boolean {
  return contextMatches && requestedScope === "org" && memberOrgAvailable === false && !memberId;
}
