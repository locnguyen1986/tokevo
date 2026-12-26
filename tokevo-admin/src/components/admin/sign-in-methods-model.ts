import type {
  SignInMethod,
  SignInMethodId,
  SignInMethodsPatch,
  SignInMethodsResponse,
} from "@/services/sign-in-methods-service";

export type Draft = Record<SignInMethodId, boolean>;

export const WAYS_IN: SignInMethodId[] = ["google", "microsoft", "password", "email_code"];

export const ALL_SWITCHES: SignInMethodId[] = [...WAYS_IN, "self_signup", "admin_second_factor"];

export function allMethods(resp: SignInMethodsResponse): SignInMethod[] {
  return [...resp.methods, resp.self_signup, resp.admin_second_factor];
}

export function stateToDraft(resp: SignInMethodsResponse): Draft {
  const draft = {} as Draft;
  for (const m of allMethods(resp)) draft[m.id] = m.enabled;
  return draft;
}

export function changedIds(resp: SignInMethodsResponse, draft: Draft): SignInMethodId[] {
  return allMethods(resp)
    .filter((m) => draft[m.id] !== m.enabled)
    .map((m) => m.id);
}

export function buildPatch(resp: SignInMethodsResponse, draft: Draft): SignInMethodsPatch {
  const patch: SignInMethodsPatch = {};
  for (const id of changedIds(resp, draft)) patch[id] = draft[id];
  return patch;
}

export function draftProblem(resp: SignInMethodsResponse, draft: Draft): string | null {
  const byId = new Map(allMethods(resp).map((m) => [m.id, m]));
  for (const id of changedIds(resp, draft)) {
    const m = byId.get(id);
    if (m && draft[id] && !m.available) {
      return `${m.label} cannot be turned on: ${m.reason || "the deployment is not configured for it"}`;
    }
  }
  const anyWayIn = WAYS_IN.some((id) => draft[id] && byId.get(id)?.available !== false);
  if (!anyWayIn) {
    return "At least one way to sign in must stay on, or nobody could sign in.";
  }
  return null;
}

export function describeChanges(resp: SignInMethodsResponse, draft: Draft): string[] {
  return allMethods(resp)
    .filter((m) => draft[m.id] !== m.enabled)
    .map((m) => `${draft[m.id] ? "Turn on" : "Turn off"}: ${m.label}`);
}

export function hasConsoleOverride(resp: SignInMethodsResponse): boolean {
  return allMethods(resp).some((m) => m.source === "console");
}

export function isRisky(resp: SignInMethodsResponse, draft: Draft): boolean {
  return changedIds(resp, draft).some((id) => !draft[id] && WAYS_IN.includes(id));
}
