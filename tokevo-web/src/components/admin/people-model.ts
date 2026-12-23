import type { OrgInvite } from "@/services/admin-service";

export const organizationRoleLabels: Record<string, string> = {
  owner: "Owner", admin: "Admin", billing_admin: "Billing admin", member: "Member",
};
export const organizationRoleHelp: Record<string, string> = {
  member: "Use permitted models, manage personal API keys and inspect personal usage.",
  admin: "Manage this organization's people and settings, subject to its permissions.",
  billing_admin: "Manage credit and budgets. Cannot administer members or organization settings.",
};
export function invitationStatus(invite: OrgInvite, now = Date.now()): string {
  if (invite.used_at || invite.status === "used") return invite.acceptance_completed_at || invite.delivery_status === undefined ? "Accepted" : "Joining in progress";
  if (invite.status === "revoked" || invite.status === "rejected") return "Revoked";
  if (invite.expires_at && new Date(invite.expires_at).getTime() <= now) return "Expired";
  return "Awaiting acceptance";
}

export function invitationDelivery(invite: OrgInvite): string {
  switch (invite.delivery_status) {
    case "delivered": return "Email sent";
    case "failed": return "Email failed — retry delivery or share the link";
    case "pending": return "Email delivery pending";
    default: return "Email is not configured — share the invitation link";
  }
}

export type PeopleRole = "admin" | "billing_admin" | "member";
export const PEOPLE_ROLES: PeopleRole[] = ["member", "admin", "billing_admin"];
export const ADVANCED_ROLES: PeopleRole[] = ["billing_admin"];

export interface PeopleActor {
  userId: number | null;
  isOwner: boolean;
  isAdmin: boolean;
}

type MemberLock = null | "owner" | "self" | "owner_only" | "not_admin" | "suspended";

export const MEMBER_LOCK_REASON: Record<Exclude<MemberLock, null>, string> = {
  owner: "Ownership moves only by transfer.",
  self: "You cannot change your own membership here.",
  owner_only: "Only the owner can change an admin",
  not_admin: "Only the owner or an admin can manage people",
  suspended: "Account suspended (platform). A platform operator restores it.",
};

export function peopleActor(roster: readonly Pick<OrganizationMember, "user_id" | "role" | "is_owner" | "disabled_at" | "is_self">[] | null | undefined): PeopleActor {
  const me = roster?.find((m) => m.is_self);
  return {
    userId: me?.user_id ?? null,
    isOwner: Boolean(me?.is_owner),
    isAdmin: Boolean(me?.is_owner || (me?.role === "admin" && !me?.disabled_at)),
  };
}

export function memberLock(actor: PeopleActor, member: Pick<OrganizationMember, "user_id" | "role" | "is_owner" | "suspended">): MemberLock {
  if (member.suspended) return "suspended";
  if (member.is_owner) return "owner";
  if (actor.userId != null && actor.userId === member.user_id) return "self";
  if (!actor.isOwner && !actor.isAdmin) return "not_admin";
  if (!actor.isOwner && member.role === "admin") return "owner_only";
  return null;
}

export function assignableRoles(actor: PeopleActor): PeopleRole[] {
  return actor.isOwner ? PEOPLE_ROLES : PEOPLE_ROLES.filter((r) => r !== "admin");
}

export function activeMembersOnly<T extends Pick<OrganizationMember, "disabled_at" | "suspended">>(members: T[]): T[] {
  return members.filter((m) => !m.disabled_at && !m.suspended);
}

export type PeopleStatus = "active" | "disabled" | "suspended";
export type PeopleQuickFilter = "no_team" | "admins" | "disabled" | "never_signed_in" | "idle_14d";

export interface PeopleFilters {
  search: string;
  teamId: number | null;
  includeSubTeams: boolean;
  role: "owner" | PeopleRole | null;
  status: PeopleStatus | null;
  quick: PeopleQuickFilter | null;
}

export const EMPTY_PEOPLE_FILTERS: PeopleFilters = { search: "", teamId: null, includeSubTeams: true, role: null, status: null, quick: null };

export function memberStatus(m: Pick<OrganizationMember, "disabled_at" | "suspended">): PeopleStatus {
  if (m.suspended) return "suspended";
  return m.disabled_at ? "disabled" : "active";
}

const IDLE_MS = 14 * 24 * 60 * 60 * 1000;

export function filterPeople(
  members: OrganizationMember[],
  filters: PeopleFilters,
  teamPaths: ReadonlyMap<number, readonly number[]>,
  now = Date.now(),
): OrganizationMember[] {
  const q = filters.search.trim().toLowerCase();
  return members.filter((m) => {
    if (q && !`${m.name ?? ""} ${m.email ?? ""}`.toLowerCase().includes(q)) return false;
    if (filters.teamId != null) {
      const target = filters.teamId;
      const inTeam = (m.teams ?? []).some((t) =>
        t.id === target || (filters.includeSubTeams && (teamPaths.get(t.id) ?? []).includes(target)),
      );
      if (!inTeam) return false;
    }
    if (filters.role === "owner" && !m.is_owner) return false;
    if (filters.role && filters.role !== "owner" && (m.is_owner || m.role !== filters.role)) return false;
    if (filters.status && memberStatus(m) !== filters.status) return false;
    switch (filters.quick) {
      case "no_team": return (m.teams ?? []).length === 0;
      case "admins": return m.is_owner || m.role === "admin";
      case "disabled": return Boolean(m.disabled_at);
      case "never_signed_in": return !m.last_login_at;
      case "idle_14d": return !m.last_login_at || now - new Date(m.last_login_at).getTime() >= IDLE_MS;
      default: return true;
    }
  });
}

export function teamPathLabel(path: string): string {
  return path.split(" / ").join(" › ");
}
