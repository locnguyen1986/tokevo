import type { MyTeam } from "@/services/analytics-service";

export type TeamChoice = number | null;

type TeamDecision =
  | { kind: "loading"; teamId: null }
  | { kind: "unavailable"; teamId: 0 }
  | { kind: "none"; teamId: 0 }
  | { kind: "single"; teamId: number }
  | { kind: "undecided"; teamId: null }
  | { kind: "declined"; teamId: 0 }
  | { kind: "chosen"; teamId: number };

export function decideTeam(
  teams: MyTeam[] | null,
  choice: TeamChoice,
  loadFailed: boolean,
): TeamDecision {
  if (loadFailed) return { kind: "unavailable", teamId: 0 };
  if (teams === null) return { kind: "loading", teamId: null };
  if (teams.length === 0) return { kind: "none", teamId: 0 };
  if (teams.length === 1) {
    if (choice === 0) return { kind: "declined", teamId: 0 };
    return { kind: "single", teamId: teams[0].id };
  }
  if (choice === null) return { kind: "undecided", teamId: null };
  if (choice === 0) return { kind: "declined", teamId: 0 };
  return { kind: "chosen", teamId: choice };
}

export function teamDecisionBlocks(decision: TeamDecision): boolean {
  return decision.kind === "loading" || decision.kind === "undecided";
}

type TeamAttribution =
  | { mode: "fixed"; teamId: number; name?: string }
  | { mode: "derived"; teamId: number; name?: string }
  | { mode: "none" };

export function teamAttribution(
  key: Pick<ApiKey, "default_team_id" | "attributed_team_id" | "organization_id">,
  teams: readonly MyTeam[],
): TeamAttribution {
  const name = (teamId: number) =>
    teams.find(
      (team) => team.id === teamId && team.organization_id === key.organization_id,
    )?.name;
  if (key.default_team_id) {
    return { mode: "fixed", teamId: key.default_team_id, name: name(key.default_team_id) };
  }
  if (key.attributed_team_id) {
    return { mode: "derived", teamId: key.attributed_team_id, name: name(key.attributed_team_id) };
  }
  return { mode: "none" };
}

export function teamNameOrganizations(
  keys: readonly Pick<ApiKey, "organization_id">[],
  activeOrganizationId: number | null | undefined,
): number[] {
  const ids = new Set<number>();
  if (activeOrganizationId) ids.add(activeOrganizationId);
  for (const key of keys) if (key.organization_id) ids.add(key.organization_id);
  return [...ids].sort((a, b) => a - b);
}
