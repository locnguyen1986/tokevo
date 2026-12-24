import type { LoginBootstrap, OrganizationList, UserOrganization } from "@/services/organization-service";

declare const TOKEVO_API_BASE_URL: string;

let completedToken: string | null = null;
let completedWarning: string | null = null;
let completedExcluded = false;
let completedRestored = false;

interface BootstrapResult {
  activeOrganizationChanged: boolean;
  warning?: string;
  organizations?: UserOrganization[];
}

interface BootstrapOptions {
  returnTo?: string;
  signal?: AbortSignal;
  previousOrganizationId?: number | null;
  knownOrganizations?: UserOrganization[];
  workspaceOnly?: boolean;
}

export function bootstrapWarning(accessToken: string): string | null {
  return completedToken === accessToken ? completedWarning : null;
}

export function hasCompletedBootstrap(accessToken: string): boolean {
  return completedToken === accessToken;
}

export function isExcludedBootstrap(accessToken: string): boolean {
  return completedToken === accessToken && completedExcluded;
}

const BOOTSTRAP_MEMORY_KEY = "tokevo-bootstrap-completed";
export const BOOTSTRAP_MEMORY_TTL_MS = 30 * 60 * 1000;

interface BootstrapMemory {
  identity: string;
  at: number;
  warning: string | null;
  excluded: boolean;
}

function readBootstrapMemory(): BootstrapMemory | null {
  try {
    const value = JSON.parse(localStorage.getItem(BOOTSTRAP_MEMORY_KEY) ?? "null") as Partial<BootstrapMemory> | null;
    if (!value || typeof value.identity !== "string" || typeof value.at !== "number") return null;
    return { identity: value.identity, at: value.at, warning: typeof value.warning === "string" ? value.warning : null, excluded: value.excluded === true };
  } catch {
    return null;
  }
}

export function rememberBootstrap(identity: string, accessToken: string, now = Date.now()): void {
  if (!identity || completedToken !== accessToken || completedRestored) return;
  if (completedWarning !== null && !completedExcluded) return;
  try {
    localStorage.setItem(BOOTSTRAP_MEMORY_KEY, JSON.stringify({ identity, at: now, warning: completedWarning, excluded: completedExcluded }));
  } catch {
  }
}

export function recallBootstrap(identity: string, now = Date.now()): { warning: string | null; excluded: boolean } | null {
  const memory = readBootstrapMemory();
  if (!identity || !memory || memory.identity !== identity) return null;
  if (now < memory.at || now - memory.at >= BOOTSTRAP_MEMORY_TTL_MS) return null;
  return { warning: memory.warning, excluded: memory.excluded };
}

export function adoptBootstrap(accessToken: string, recalled: { warning: string | null; excluded: boolean }): void {
  completedToken = accessToken;
  completedWarning = recalled.warning;
  completedExcluded = recalled.excluded;
  completedRestored = true;
}

export function forgetBootstrap(): void {
  try {
    localStorage.removeItem(BOOTSTRAP_MEMORY_KEY);
  } catch {
  }
}

export function isSafeInviteDestination(destination?: string): boolean {
  if (!destination?.startsWith("/invites/") || [...destination].some((character) => character === "\\" || character.charCodeAt(0) <= 32)) return false;
  try {
    const parsed = new URL(destination, "https://tokevo.invalid");
    return parsed.origin === "https://tokevo.invalid" && /^\/invites\/[^/]+\/?$/.test(parsed.pathname);
  } catch {
    return false;
  }
}

function effectiveOrganizationId(organizations: UserOrganization[]): number | null {
  return (organizations.find((organization) => organization.active) ?? organizations[0])?.id ?? null;
}

function organizationRequestSignal(signal: AbortSignal): AbortSignal {
  return AbortSignal.any([AbortSignal.timeout(10_000), signal]);
}

export async function bootstrapLogin(accessToken: string, options: BootstrapOptions = {}): Promise<BootstrapResult> {
  const signal = AbortSignal.any([AbortSignal.timeout(100_000), ...(options.signal ? [options.signal] : [])]);
  const headers = { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" };
  let beforeOrganizationId: number | null = null;
  let onboardingExcluded = false;
  let workspaceOnly = options.workspaceOnly === true;

  async function readMemberships(response: Response): Promise<UserOrganization[]> {
    const result = await response.json() as OrganizationList;
    workspaceOnly = result.workspace_only === true;
    return result.data;
  }

  async function memberships(requestSignal = signal): Promise<UserOrganization[]> {
    const response = await fetch(`${TOKEVO_API_BASE_URL}v1/me/organizations`, { headers, signal: organizationRequestSignal(requestSignal) });
    if (!response.ok) {
      await throwIfSSORefused(response);
      throw new SetupError(`Your organizations could not be verified (${response.status}). Please try again.`);
    }
    return readMemberships(response);
  }

  async function select(organizationId: number, requestSignal = signal) {
    requestSignal.throwIfAborted();
    const response = await fetch(`${TOKEVO_API_BASE_URL}v1/me/active-organization`, {
      method: "PUT", headers, signal: requestSignal, body: JSON.stringify({ organization_id: organizationId }),
    });
    if (!response.ok || (await response.json() as { active_organization_id: number }).active_organization_id !== organizationId) {
      throw new SetupError("Could not preserve your organization selection. Please try again.");
    }
  }

  async function finish(organizations: UserOrganization[], warning?: string, requestSignal = signal): Promise<BootstrapResult> {
    requestSignal.throwIfAborted();
    const observedId = effectiveOrganizationId(organizations);
    const prior = organizations.find((organization) => organization.id === beforeOrganizationId);
    const selected = prior ?? organizations.find((organization) => organization.active)
      ?? organizations.find((organization) => organization.is_personal) ?? organizations[0];
    const selects = Boolean(selected && (selected.id !== observedId || !organizations.some((organization) => organization.active)));
    if (selected && selects) {
      await select(selected.id, requestSignal);
    }
    requestSignal.throwIfAborted();
    completedToken = accessToken;
    completedWarning = warning ?? null;
    completedExcluded = false;
    completedRestored = false;
    return {
      activeOrganizationChanged: observedId !== beforeOrganizationId
        || (selected?.id ?? null) !== beforeOrganizationId
        || (options.previousOrganizationId !== undefined && options.previousOrganizationId !== beforeOrganizationId),
      ...(warning ? { warning } : {}),
      ...(options.knownOrganizations && !selects ? { organizations } : {}),
    };
  }

  async function recover(warning: string, allowEmpty = false): Promise<BootstrapResult> {
    options.signal?.throwIfAborted();
    const recoverySignal = AbortSignal.any([AbortSignal.timeout(5000), ...(options.signal ? [options.signal] : [])]);
    const organizations = await memberships(recoverySignal);
    if (workspaceOnly && organizations.length === 0 && !isSafeInviteDestination(options.returnTo)) {
      throw new SetupError("Your account needs an active workspace membership. Contact your administrator or retry account setup.");
    }
    if (allowEmpty || organizations.length || isSafeInviteDestination(options.returnTo)) return finish(organizations, warning, recoverySignal);
    throw new SetupError(warning);
  }

  let before: UserOrganization[] | null = options.knownOrganizations ?? null;
  if (!before) {
    const beforeResponse = await fetch(`${TOKEVO_API_BASE_URL}v1/me/organizations`, { headers, signal: organizationRequestSignal(signal) });
    if (beforeResponse.ok) {
      before = await readMemberships(beforeResponse);
    } else if (beforeResponse.status === 403) {
      await throwIfSSORefused(beforeResponse);
    } else {
      throw new SetupError(`Your organizations could not be verified (${beforeResponse.status}). Please try again.`);
    }
  }
  let beforeSelected = false;
  if (before) {
    beforeOrganizationId = effectiveOrganizationId(before);
    if (!workspaceOnly && beforeOrganizationId !== null && (!before.some((organization) => organization.is_personal) || !before.some((organization) => organization.active))) {
      await select(beforeOrganizationId);
      beforeSelected = true;
    }
  }

  let personal: LoginBootstrap["personal_org"];
  for (let attempt = 0; attempt < 61; attempt += 1) {
    try {
      signal.throwIfAborted();
      if (personal?.state !== "active") {
        const response = await fetch(`${TOKEVO_API_BASE_URL}v1/me/bootstrap`, { method: "POST", headers, signal });
        if (!response.ok) {
          if (response.status !== 408 && response.status !== 429 && response.status < 500) {
            throw new SetupError(`Post-login setup failed (${response.status}). Please sign in again.`);
          }
          throw new Error("Account setup is temporarily unavailable. Please try again.");
        }
        const bootstrap = await response.json() as LoginBootstrap;
        onboardingExcluded = bootstrap.onboarding_eligible === false;
        if (!workspaceOnly && bootstrap.onboarding_eligible === true && !bootstrap.personal_org) {
          return recover("Personal account setup is unavailable. Please retry account setup.");
        }
        personal = bootstrap.onboarding_eligible === false ? undefined : bootstrap.personal_org;
      }
      if (workspaceOnly) {
        const organizations = await memberships();
        if (organizations.length || isSafeInviteDestination(options.returnTo)) return finish(organizations);
        if (onboardingExcluded || attempt === 6) {
          throw new SetupError("Your account needs an active workspace membership. Contact your administrator or retry account setup.");
        }
        await waitForPoll(1500, options.signal);
        continue;
      }
      if (!personal) {
        options.signal?.throwIfAborted();
        completedToken = accessToken;
        const warning = onboardingExcluded && beforeOrganizationId === null
          ? "Your account is not eligible for automatic organization setup. Join an organization or contact an administrator."
          : undefined;
        completedWarning = warning ?? null;
        completedExcluded = onboardingExcluded && beforeOrganizationId === null;
        completedRestored = false;
        return {
          activeOrganizationChanged: options.previousOrganizationId !== undefined && options.previousOrganizationId !== beforeOrganizationId,
          ...(warning ? { warning } : {}),
        };
      }
      if (personal.state === "failed" || personal.state === "unavailable") {
        return recover(`Personal account setup ${personal.state === "unavailable" ? "is unavailable" : "failed"}. Please retry account setup.`, personal.state === "unavailable");
      }
      if (personal.state === "active" && personal.organization_id) {
        const personalOrganizationId = personal.organization_id;
        const known = attempt === 0 && !beforeSelected ? options.knownOrganizations : undefined;
        const organizations = known?.some((organization) => organization.id === personalOrganizationId && organization.is_personal)
          ? known
          : await memberships();
        if (organizations.some((organization) => organization.id === personalOrganizationId && organization.is_personal)) {
          return finish(organizations);
        }
      }
    } catch (error) {
      options.signal?.throwIfAborted();
      if (error instanceof SetupError) throw error;
      if (signal.aborted || attempt === 60) return recover("Account setup has not finished. Please retry account setup shortly.");
    }
    if (attempt < 60) await waitForPoll(1500, options.signal);
  }
  return recover("Account setup has not finished. Please retry account setup shortly.");
}

function waitForPoll(delay: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    signal?.throwIfAborted();
    const abort = () => {
      clearTimeout(timer);
      reject(signal?.reason);
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", abort);
      resolve();
    }, delay);
    signal?.addEventListener("abort", abort, { once: true });
  });
}

class SetupError extends Error {}

async function throwIfSSORefused(response: Response): Promise<void> {
  if (response.status !== 403) return;
  const code = await response.clone().json().then((body: { code?: string }) => body?.code).catch(() => undefined);
  if (code === "sso_required" || code === "sso_domain_mismatch") throw new SSOLoginRefused(code);
}

export class SSOLoginRefused extends Error {
  readonly code: "sso_required" | "sso_domain_mismatch";
  constructor(code: "sso_required" | "sso_domain_mismatch") {
    super(code === "sso_required"
      ? "Your organization requires single sign-on for this email address. Choose “Continue with single sign-on” and enter your work email."
      : "Your organization's identity provider returned an email address outside the organization's verified domains, so the sign-in was refused.");
    this.name = "SSOLoginRefused";
    this.code = code;
  }
}
