import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { toast } from "@tokevo/ui";
import { organizationTeamsService, type OrgTeam, type OrgTeamMember } from "@/services/admin-service";

export type AssignableRole = "admin" | "member";
export const ASSIGNABLE_ROLES: AssignableRole[] = ["admin", "member"];

export const MEMBER_DRAG_TYPE = "application/x-tokevo-team-member";

export interface MemberDragPayload {
  teamId: number;
  userId: number;
}

export function readMemberDrag(dt: DataTransfer | null): MemberDragPayload | null {
  if (!dt) return null;
  const raw = dt.getData(MEMBER_DRAG_TYPE);
  if (!raw) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (parsed && typeof parsed === "object") {
      const { teamId, userId } = parsed as Partial<MemberDragPayload>;
      if (typeof teamId === "number" && typeof userId === "number") return { teamId, userId };
    }
  } catch {
  }
  return null;
}

export function errorText(e: unknown): string {
  if (e && typeof e === "object" && "message" in e) {
    const m = (e as { message?: unknown }).message;
    if (typeof m === "string" && m.trim()) return m;
  }
  return e instanceof Error ? e.message : "Something went wrong";
}

export function isTeamOwner(team: OrgTeam | undefined, userId: number): boolean {
  return Boolean(team && team.owner_id !== null && team.owner_id === userId);
}

export function addableMembers(orgMembers: OrganizationMember[], roster: OrgTeamMember[] | null): OrganizationMember[] {
  const onTeam = new Set((roster ?? []).map((m) => m.user_id));
  return orgMembers
    .filter((m) => !onTeam.has(m.user_id))
    .sort((a, b) => (a.name || a.email || `User ${a.user_id}`).localeCompare(b.name || b.email || `User ${b.user_id}`));
}

export interface MoveApi {
  listMembers: (teamId: number) => Promise<{ data: OrgTeamMember[] }>;
  upsertMember: (teamId: number, userId: number, role: AssignableRole) => Promise<unknown>;
  removeMember: (teamId: number, userId: number) => Promise<unknown>;
}

type MoveOutcome = "moved" | "left-source";

export async function performMove(
  api: MoveApi,
  fromTeamId: number,
  toTeamId: number,
  userId: number,
  role: AssignableRole,
): Promise<MoveOutcome> {
  const destination = await api.listMembers(toTeamId);
  if ((destination.data ?? []).some((m) => m.user_id === userId)) {
    await api.removeMember(fromTeamId, userId);
    return "left-source";
  }
  await api.upsertMember(toTeamId, userId, role);
  await api.removeMember(fromTeamId, userId);
  return "moved";
}

interface TeamMembershipDeps {
  canManage: boolean;
  orgMembers: OrganizationMember[];
  reloadRoster: (teamId: number) => void;
  reloadTeams: () => void;
}

export interface TeamMembership {
  canManage: boolean;
  orgMembers: OrganizationMember[];
  isBusy: (teamId: number, userId: number) => boolean;
  isTeamBusy: (teamId: number) => boolean;
  addMember: (team: OrgTeam, userId: number, role: AssignableRole) => Promise<void>;
  setRole: (team: OrgTeam, member: OrgTeamMember, role: AssignableRole) => Promise<void>;
  removeMember: (team: OrgTeam, member: OrgTeamMember) => Promise<void>;
  moveMember: (from: OrgTeam, to: OrgTeam, member: OrgTeamMember) => Promise<void>;
  dragging: MemberDragPayload | null;
  setDragging: (v: MemberDragPayload | null) => void;
  getDragging: () => MemberDragPayload | null;
  announcement: string;
}

const key = (teamId: number, userId: number) => `${teamId}:${userId}`;

export function useTeamMembership({ canManage, orgMembers, reloadRoster, reloadTeams }: TeamMembershipDeps): TeamMembership {
  const [busy, setBusy] = useState<Set<string>>(new Set());
  const [dragging, setDraggingState] = useState<MemberDragPayload | null>(null);
  const draggingRef = useRef<MemberDragPayload | null>(null);
  const [announcement, setAnnouncement] = useState("");
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const setDragging = useCallback((v: MemberDragPayload | null) => {
    draggingRef.current = v;
    setDraggingState(v);
  }, []);
  const getDragging = useCallback(() => draggingRef.current, []);

  const mark = useCallback((k: string, on: boolean) => {
    setBusy((prev) => {
      const next = new Set(prev);
      if (on) next.add(k);
      else next.delete(k);
      return next;
    });
  }, []);

  const run = useCallback(
    async (k: string, teamIds: number[], announce: string, op: () => Promise<string | void>) => {
      mark(k, true);
      try {
        const said = (await op()) || announce;
        if (!mounted.current) return;
        for (const id of teamIds) reloadRoster(id);
        reloadTeams();
        setAnnouncement(said);
        toast.success(said);
      } catch (e) {
        if (!mounted.current) return;
        const text = errorText(e);
        setAnnouncement(text);
        toast.error(text);
      } finally {
        if (mounted.current) mark(k, false);
      }
    },
    [mark, reloadRoster, reloadTeams],
  );

  const nameOf = useCallback(
    (userId: number, fallback?: string) => {
      const m = orgMembers.find((o) => o.user_id === userId);
      return m?.name || m?.email || fallback || `User ${userId}`;
    },
    [orgMembers],
  );

  const addMember = useCallback(
    async (team: OrgTeam, userId: number, role: AssignableRole) => {
      if (!canManage) return;
      await run(key(team.internal_id, userId), [team.internal_id], `${nameOf(userId)} added to ${team.name}`, () =>
        organizationTeamsService.upsertMember(team.internal_id, userId, role).then(() => undefined),
      );
    },
    [canManage, run, nameOf],
  );

  const setRole = useCallback(
    async (team: OrgTeam, member: OrgTeamMember, role: AssignableRole) => {
      if (!canManage || isTeamOwner(team, member.user_id) || role === member.role) return;
      const who = member.name || member.email || nameOf(member.user_id);
      await run(key(team.internal_id, member.user_id), [team.internal_id], `${who} is now ${role} of ${team.name}`, () =>
        organizationTeamsService.upsertMember(team.internal_id, member.user_id, role).then(() => undefined),
      );
    },
    [canManage, run, nameOf],
  );

  const removeMember = useCallback(
    async (team: OrgTeam, member: OrgTeamMember) => {
      if (!canManage || isTeamOwner(team, member.user_id)) return;
      const who = member.name || member.email || nameOf(member.user_id);
      await run(key(team.internal_id, member.user_id), [team.internal_id], `${who} removed from ${team.name}`, () =>
        organizationTeamsService.removeMember(team.internal_id, member.user_id),
      );
    },
    [canManage, run, nameOf],
  );

  const moveMember = useCallback(
    async (from: OrgTeam, to: OrgTeam, member: OrgTeamMember) => {
      if (!canManage || from.internal_id === to.internal_id) return;
      if (isTeamOwner(from, member.user_id)) return;
      const who = member.name || member.email || nameOf(member.user_id);
      const role: AssignableRole = member.role === "admin" ? "admin" : "member";
      await run(
        key(from.internal_id, member.user_id),
        [from.internal_id, to.internal_id],
        `${who} moved from ${from.name} to ${to.name}`,
        async () => {
          const outcome = await performMove(organizationTeamsService, from.internal_id, to.internal_id, member.user_id, role);
          return outcome === "left-source"
            ? `${who} was already on ${to.name}; removed from ${from.name}, role on ${to.name} unchanged`
            : undefined;
        },
      );
    },
    [canManage, run, nameOf],
  );

  const isBusy = useCallback((teamId: number, userId: number) => busy.has(key(teamId, userId)), [busy]);
  const isTeamBusy = useCallback((teamId: number) => [...busy].some((k) => k.startsWith(`${teamId}:`)), [busy]);

  return useMemo(
    () => ({
      canManage,
      orgMembers,
      isBusy,
      isTeamBusy,
      addMember,
      setRole,
      removeMember,
      moveMember,
      dragging,
      setDragging,
      getDragging,
      announcement,
    }),
    [canManage, orgMembers, isBusy, isTeamBusy, addMember, setRole, removeMember, moveMember, dragging, setDragging, getDragging, announcement],
  );
}
