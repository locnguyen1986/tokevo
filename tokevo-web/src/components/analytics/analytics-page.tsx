import { useCallback, useEffect, useLayoutEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { Building2, UserCircle, UsersRound } from "lucide-react";
import {
  Button,
  PageHeader,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  ToggleGroup,
  ToggleGroupItem,
} from "@tokevo/ui";
import {
  AnalyticsWorkspace,
  type AnalyticsSource,
  type AnalyticsViewState,
  EmptyState,
  ErrorBanner,
  invalidateAnalytics,
  parseViewState,
  serializeViewState,
} from "@tokevo/analytics";

import { MemberFilter } from "@/components/analytics/member-filter";
import { useOrgAgentDirectory } from "@/components/people/people-data";
import { MemberPolicies } from "@/components/analytics/member-policies";
import type { AnalyticsSearch } from "@/components/analytics/analytics-search";
import { shouldFallBackToOwnUsage } from "@/components/analytics/scope-redirect";
import { GenerationInvestigation, RequestEvidence } from "@/components/analytics/generation-investigation";
import { AnalyticsCredentialSource, AnalyticsViewSwitch } from "@/components/providers/analytics-credential-source";
import { useByokAccess } from "@/components/providers/byok-hooks";
import { byokDaysForRange } from "@/components/providers/byok-model";
import { apiKeyService } from "@/services/admin-service";
import {
  type AnalyticsTeamRef,
  analyticsTeamsService,
  meAnalyticsSource,
  orgAnalyticsSource,
  orgMemberAnalyticsAvailable,
  teamAnalyticsSource,
  teamPathLabel,
} from "@/services/analytics-service";
import { organizationBudgetService } from "@/services/usage-limits-service";
import { useAuth } from "@/stores/auth-store";
import {
  resolveActiveOrganization,
  useOrganizationStore,
} from "@/stores/organization-store";
import {
  PlatformPermissions,
  useOrgPermission,
  usePlatformRbacStore,
} from "@/stores/platform-rbac-store";
import { useUIPreferences } from "@/stores/ui-preferences-store";
import { DetailModeToggle } from "@/components/workspace/detail-mode-toggle";

type Scope = "me" | "team" | "org";

const SCOPES: Scope[] = ["me", "team", "org"];

function tidySearch(search: Record<string, string>): AnalyticsSearch {
  const out: AnalyticsSearch = {};
  for (const [k, v] of Object.entries(search))
    out[k] = /^\d+$/.test(v) ? Number(v) : v;
  return out;
}

function asStrings(search: AnalyticsSearch): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(search)) out[k] = String(v);
  return out;
}

function withoutMember(search: AnalyticsSearch): AnalyticsSearch {
  const next = { ...search };
  delete next.member;
  delete next.execution;
  return next;
}

export function AnalyticsPage({ rawSearch, memberId }: { rawSearch: AnalyticsSearch; memberId?: string }) {
  const search = useMemo<Record<string, string>>(() => ({ ...asStrings(rawSearch), ...(memberId ? { member: memberId, scope: "org" } : {}) }), [rawSearch, memberId]);
  const navigate = useNavigate();

  const organizations = useOrganizationStore((s) => s.organizations);
  const organizationsLoaded = useOrganizationStore(
    (s) => s.organizationsLoaded,
  );
  const activeOrganizationId = useOrganizationStore(
    (s) => s.activeOrganizationId,
  );
  const isSwitching = useOrganizationStore((s) => s.isSwitching);
  const fetchOrganizations = useOrganizationStore((s) => s.fetchOrganizations);
  useEffect(() => {
    void fetchOrganizations();
  }, [fetchOrganizations]);
  const activeOrg = resolveActiveOrganization(
    organizations,
    activeOrganizationId,
  );
  const user = useAuth((s) => s.user);
  const depth = useUIPreferences((s) => s.detailMode);

  const contextMatches = Boolean(
    activeOrg && (!search.org || search.org === String(activeOrg.id)),
  );
  useEffect(() => {
    if (activeOrg && !search.org && !memberId)
      void navigate({
        to: "/analytics",
        search: { ...rawSearch, org: activeOrg.id },
        replace: true,
      });
  }, [activeOrg, search.org, rawSearch, navigate, memberId]);

  const isOrgAdmin = useOrgPermission(
    PlatformPermissions.OrgUsageLimits,
    activeOrg?.id,
  );
  const canVerify = useOrgPermission(PlatformPermissions.OrgOutcomesVerify, activeOrg?.id);
  const rbacChecked = usePlatformRbacStore((s) => s.lastCheckedAt !== null);
  const rbacError = usePlatformRbacStore((s) => s.lastError);
  const loadPlatformAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);
  const rbacReady = rbacChecked && rbacError === null;
  const rbacUnavailable = rbacError !== null;
  const rosterReady = organizationsLoaded && rbacReady;

  const identity = useMemo(
    () => ({
      userId: user?.id ?? "anonymous",
      organizationId: activeOrg?.id ?? null,
    }),
    [user?.id, activeOrg?.id],
  );
  useLayoutEffect(() => {
    invalidateAnalytics();
  }, [identity]);

  const [probeError, setProbeError] = useState(false);
  const [retry, setRetry] = useState(0);
  const [memberProbe, setMemberProbe] = useState<{
    orgId: number | undefined;
    ok: boolean;
  } | null>(null);
  useEffect(() => {
    if (!rosterReady || isOrgAdmin) return;
    let cancelled = false;
    const orgId = activeOrg?.id;
    orgMemberAnalyticsAvailable()
      .then((ok) => {
        if (!cancelled) {
          setMemberProbe({ orgId, ok });
          setProbeError(false);
        }
      })
      .catch(() => {
        if (!cancelled) setProbeError(true);
      });
    return () => {
      cancelled = true;
    };
  }, [rosterReady, isOrgAdmin, activeOrg?.id, retry]);
  const memberOrgAvailable: boolean | null = isOrgAdmin
    ? true
    : memberProbe && memberProbe.orgId === activeOrg?.id
      ? memberProbe.ok
      : null;
  const orgAvailable = memberOrgAvailable === true;

  const [teamState, setTeamState] = useState<{
    identity: typeof identity;
    teams: AnalyticsTeamRef[];
    members: AnalyticsTeamRef[];
    failed?: boolean;
  } | null>(null);
  useEffect(() => {
    if (!rosterReady) return;
    let cancelled = false;
    const forIdentity = identity;
    const load = isOrgAdmin
      ? organizationBudgetService(activeOrg!.id).getWorkspace().then((r) => ({
          teams: r.targets
            .filter((t) => t.scope_kind === "team")
            .map((t) => ({ id: t.id, name: t.name })),
          members: r.targets
            .filter((t) => t.scope_kind === "user")
            .map((t) => ({ id: t.id, name: t.name })),
        }))
      : analyticsTeamsService
          .myTeams()
          .then((r) => ({
            teams: r
              .filter((t) => t.organization_id === activeOrg?.id)
              .map((t) => ({ id: t.id, name: teamPathLabel(t) })),
            members: [],
          }));
    load
      .then((list) => {
        if (!cancelled) setTeamState({ identity: forIdentity, ...list });
      })
      .catch(() => {
        if (!cancelled)
          setTeamState({ identity: forIdentity, teams: [], members: [], failed: true });
      });
    return () => {
      cancelled = true;
    };
  }, [rosterReady, identity, isOrgAdmin, activeOrg, retry]);
  const teamFailed = teamState?.identity === identity && teamState.failed;
  const teams =
    teamState && teamState.identity === identity ? teamState.teams : null;
  const members =
    teamState && teamState.identity === identity ? teamState.members : null;
  const memberLabels = useMemo(
    () => new Map(members?.map((member) => [String(member.id), member.name.trim()])),
    [members],
  );
  const agentDirectory = useOrgAgentDirectory(activeOrg?.id, isOrgAdmin && contextMatches);
  const agentOptions = useMemo(
    () => [...agentDirectory.values()].map((agent) => ({ id: agent.principal_user_id, name: agent.name })),
    [agentDirectory],
  );

  type KeyLabelEntry = { state: "pending" } | { state: "unknown" } | { state: "known"; name: string };
  const [keyLabels, setKeyLabels] = useState<{
    identity: typeof identity;
    labels: Map<string, KeyLabelEntry>;
  }>(() => ({ identity, labels: new Map() }));
  const knownKeyLabels = keyLabels.identity === identity ? keyLabels.labels : undefined;
  const resolveKeyLabels = useCallback((ids: string[]) => {
    const forIdentity = identity;
    const unknown = [...new Set(ids)].filter((id) => id && id !== "none" && !knownKeyLabels?.has(id));
    if (unknown.length === 0) return;
    const mergeFor = (apply: (labels: Map<string, KeyLabelEntry>) => void, allowFresh: boolean) =>
      setKeyLabels((prev) => {
        if (prev.identity !== forIdentity && !allowFresh) return prev;
        const labels = new Map(prev.identity === forIdentity ? prev.labels : []);
        apply(labels);
        return { identity: forIdentity, labels };
      });
    mergeFor((labels) => {
      for (const id of unknown) if (!labels.has(id)) labels.set(id, { state: "pending" });
    }, true);
    for (let start = 0; start < unknown.length; start += 200) {
      const batch = unknown.slice(start, start + 200);
      apiKeyService
        .listApiKeys(true, { ids: batch })
        .then((res) => {
          mergeFor((labels) => {
            const named = new Set<string>();
            for (const key of res.items ?? []) {
              labels.set(key.id, { state: "known", name: key.name });
              named.add(key.id);
            }
            for (const id of batch) if (!named.has(id) && labels.get(id)?.state === "pending") labels.set(id, { state: "unknown" });
          }, false);
        })
        .catch(() => {
          mergeFor((labels) => {
            for (const id of batch) if (labels.get(id)?.state === "pending") labels.delete(id);
          }, false);
        });
    }
  }, [identity, knownKeyLabels]);
  const keyLabel = useCallback(
    (id: string) => {
      const entry = knownKeyLabels?.get(id);
      return entry?.state === "known" ? entry.name : undefined;
    },
    [knownKeyLabels],
  );

  const requestedScope = SCOPES.includes(search.scope as Scope)
    ? (search.scope as Scope)
    : undefined;
  const scope: Scope = requestedScope ?? (isOrgAdmin ? "org" : "me");
  const effectiveScope: Scope = scope;

  useEffect(() => {
    if (shouldFallBackToOwnUsage({ contextMatches, requestedScope, memberOrgAvailable, memberId }))
      void navigate({
        to: "/analytics",
        search: { ...rawSearch, scope: "me" },
        replace: true,
      });
  }, [contextMatches, requestedScope, memberOrgAvailable, memberId, rawSearch, navigate]);

  const teamId = search.team ? Number(search.team) : undefined;
  const selectedTeam = useMemo(() => {
    if (!teams || teams.length === 0) return undefined;
    return teamId === undefined ? teams[0] : teams.find((t) => t.id === teamId);
  }, [teams, teamId]);

  const baseSource: AnalyticsSource | null = useMemo(() => {
    if (!contextMatches || isSwitching || (!rosterReady && !requestedScope) || (memberId && (!isOrgAdmin || !search.org || !/^[1-9]\d*$/.test(memberId)))) return null;
    switch (effectiveScope) {
      case "me":
        return meAnalyticsSource(identity, keyLabel);
      case "org":
        return rosterReady && orgAvailable
          ? orgAnalyticsSource(identity, {
              admin: isOrgAdmin,
              verify: canVerify,
              orgName: activeOrg?.name,
            })
          : null;
      case "team":
        return rosterReady && selectedTeam
          ? teamAnalyticsSource(identity, selectedTeam, { admin: isOrgAdmin })
          : null;
    }
  }, [
    canVerify,
    requestedScope,
    contextMatches,
    isSwitching,
    orgAvailable,
    effectiveScope,
    identity,
    keyLabel,
    rosterReady,
    isOrgAdmin,
    activeOrg?.name,
    selectedTeam,
    memberId,
    search.org,
  ]);
  const source = useMemo<AnalyticsSource | null>(() => baseSource && ({
    ...baseSource,
    key: memberId ? `${baseSource.key}:member:${memberId}` : baseSource.key,
    dimensions: memberId ? baseSource.dimensions.filter((dimension) => dimension !== "user") : baseSource.dimensions,
    labelFor: (dimension, key) =>
      (isOrgAdmin && dimension === "user" ? memberLabels.get(key) || agentDirectory.get(key)?.name : undefined)
      || (dimension === "api_key" ? keyLabel(key) : undefined)
      || baseSource.labelFor?.(dimension, key),
    breakdown: async (query, by, options, signal) => {
      const page = await baseSource.breakdown(query, by, options, signal);
      if (by === "api_key" && effectiveScope === "me") resolveKeyLabels(page.rows.map((row) => row.key));
      return page;
    },
  }), [baseSource, isOrgAdmin, memberLabels, agentDirectory, memberId, keyLabel, resolveKeyLabels, effectiveScope]);

  const state = useMemo(() => parseViewState({ ...(search.tab === "leaderboard" ? { metric: "cost", sort: "cost", by: "user" } : {}), ...search }), [search]);

  const setSearch = useCallback(
    (next: Record<string, string>) => {
      const nextSearch = tidySearch({
          ...next,
          ...(activeOrg ? { org: String(activeOrg.id) } : {}),
          ...(memberId ? { member: memberId, scope: "org" } : {}),
        });
      if (memberId) void navigate({ to: "/analytics/members/$memberId", params: { memberId }, search: nextSearch, replace: true });
      else void navigate({ to: "/analytics", search: nextSearch, replace: true });
    },
    [navigate, activeOrg, memberId],
  );

  const onStateChange = useCallback(
    (patch: Partial<AnalyticsViewState>) => {
      const nextState: AnalyticsViewState = {
        ...state,
        ...patch,
        filters: patch.filters ?? state.filters,
      };
      const next: Record<string, string> = { ...serializeViewState(nextState) };
      if (search.scope) next.scope = search.scope;
      if (effectiveScope === "team" && selectedTeam && !next.team)
        next.team = String(selectedTeam.id);
      setSearch(next);
    },
    [state, search.scope, effectiveScope, selectedTeam, setSearch],
  );

  const switchScope = (next: Scope) => {
    const carried: Record<string, string> = {};
    for (const k of ["range", "start", "end", "granularity", "metric", "tab"]) {
      if (search[k]) carried[k] = search[k];
    }
    if (next === "team") {
      const team = teams?.find((t) => t.id === teamId)?.id ?? selectedTeam?.id ?? teams?.[0]?.id;
      if (team) carried.team = String(team);
    }
    setSearch({ ...carried, scope: next });
  };

  const byok = useByokAccess();
  const credentialSourceAvailable = !memberId && contextMatches && effectiveScope === "org" && Boolean(activeOrg) && byok.enabled && byok.canViewUsage;
  const credentialSourceView = credentialSourceAvailable && search.view === "credential-source";
  const setView = (view: "usage" | "credential-source") => {
    const next = { ...search };
    if (view === "credential-source") next.view = view;
    else delete next.view;
    setSearch(next);
  };

  const description = memberId
    ? `Usage attributed to this member in ${activeOrg?.name ?? "this organization"}. Activity under their keys can include automation.`
    : effectiveScope === "me"
      ? `Your requests in ${activeOrg?.name ?? "this organization"}, across your API keys: volume, tokens, usage cost, latency and outcomes.`
      : effectiveScope === "team"
        ? selectedTeam
          ? `Everything attributed to ${selectedTeam.name}, by member, key and model.`
          : "Usage attributed to the selected team."
        : activeOrg
          ? `Spend and requests across ${activeOrg.name}, by team, member, key and model.`
          : "Spend and requests across your organization.";

  const header = memberId ? undefined : (
    <div
      className="flex flex-wrap items-center gap-2"
      data-testid="analytics-scope"
    >
      <ToggleGroup
        type="single"
        variant="segmented"
        size="sm"
        value={effectiveScope}
        onValueChange={(v) => {
          if (v) switchScope(v as Scope);
        }}
        aria-label="Scope"
      >
        <ToggleGroupItem value="me" aria-label="My usage">
          <UserCircle className="size-4" aria-hidden />
          Me
        </ToggleGroupItem>
        {(teams === null || teams.length > 0) && (
          <ToggleGroupItem
            value="team"
            aria-label="Team usage"
            disabled={teams !== null && teams.length === 0}
          >
            <UsersRound className="size-4" aria-hidden />
            Team
          </ToggleGroupItem>
        )}
        {orgAvailable && (
          <ToggleGroupItem value="org" aria-label="Organization usage">
            <Building2 className="size-4" aria-hidden />
            Organization
          </ToggleGroupItem>
        )}
      </ToggleGroup>
      {isOrgAdmin && contextMatches && source?.filterKeys.includes("userId") && (
        <MemberFilter
          members={members}
          agents={agentOptions}
          selectedId={search.member}
          failed={Boolean(teamFailed)}
          onRetry={() => setRetry((n) => n + 1)}
          onChange={(member) => {
            const next = { ...search };
            if (member) next.member = member;
            else delete next.member;
            setSearch(next);
          }}
        />
      )}
      {effectiveScope === "team" && teams && teams.length > 0 && (
        <Select
          value={selectedTeam ? String(selectedTeam.id) : ""}
          onValueChange={(v) =>
            setSearch({ ...search, scope: "team", team: v })
          }
        >
          <SelectTrigger size="sm" aria-label="Team" className="min-w-[180px]">
            <SelectValue placeholder="Choose a team" />
          </SelectTrigger>
          <SelectContent>
            {teams.map((t) => (
              <SelectItem key={t.id} value={String(t.id)}>
                {t.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </div>
  );

  return (
    <div className="space-y-6">
      {memberId && <Link to="/analytics" search={{ ...withoutMember(rawSearch), tab: "leaderboard", by: "user", scope: "org", metric: state.metric, sort: state.metric }} className="inline-flex text-sm text-primary hover:underline">← Back to leaderboard</Link>}
      <PageHeader as="h1" title={memberId ? memberLabels.get(memberId) || agentDirectory.get(memberId)?.name || (members === null ? "Loading member…" : `Member name unavailable (#${memberId})`) : "Analytics"} description={description} actions={<DetailModeToggle />} />
      {memberId && <p className="text-sm text-muted-foreground">{agentDirectory.has(memberId) ? <>Agent · {activeOrg?.name} · Usage details · <Link to="/agents/$agentId" params={{ agentId: agentDirectory.get(memberId)!.id }} className="underline">Open agent</Link></> : <>Member #{memberId} · {activeOrg?.name} · Usage details</>}</p>}
      {memberId && !search.org && <p role="alert">This member link needs an organization. Open the member from the leaderboard in the intended workspace.</p>}
      {memberId && !/^[1-9]\d*$/.test(memberId) && <p role="alert">This member identifier is invalid.</p>}
      {memberId && rbacReady && !isOrgAdmin && <p role="alert">Organization usage permission is required to inspect another member. Platform permissions do not grant this access.</p>}
      <p className="text-sm text-muted-foreground">
        Usage cost is the reported cost of requests in this view. It is separate
        from wallet charges, purchased credit and budget headroom.{" "}
        <Link to={isOrgAdmin && effectiveScope !== "me" ? "/admin/organization/limits" : "/settings/usage"} className="underline">
          Review current budgets & limits
        </Link>
        .
      </p>
      {!contextMatches && activeOrg && (
        <div role="status" className="space-y-2 rounded-lg border p-4">
          <p>
            This link belongs to a different organization. Your current
            workspace is {activeOrg.name}. Switch workspaces using the
            organization menu, or open this workspace’s usage below.
          </p>
          <Button onClick={() => switchScope(scope)}>
            Show {activeOrg.name} usage
          </Button>
        </div>
      )}
      {probeError && (
        <ErrorBanner
          message="Organization usage access could not be checked."
          onRetry={() => setRetry((n) => n + 1)}
        />
      )}
      {teamFailed && (
        <ErrorBanner
          message={isOrgAdmin
            ? "Member and team names could not be loaded. Your filters still apply. Retry to load names."
            : "Team names could not be loaded. This does not mean there are no teams."}
          onRetry={() => setRetry((n) => n + 1)}
        />
      )}
      {contextMatches &&
        effectiveScope === "org" &&
        memberOrgAvailable === false && (
          <div role="status">
            <p>You do not have organization-wide usage access here.</p>
            <Button variant="link" onClick={() => switchScope("me")}>
              View your own usage
            </Button>
          </div>
        )}
      {contextMatches &&
        effectiveScope === "team" &&
        teams &&
        !teamFailed &&
        teamId !== undefined &&
        !selectedTeam && (
          <p role="status">
            The selected team is unavailable in this organization. Choose an
            available team using the selector.
          </p>
        )}
      {rbacUnavailable && (
        <ErrorBanner
          message="Could not load your permissions, so the organization and team views are unavailable until they are."
          onRetry={() => void loadPlatformAccess(true)}
        />
      )}
      {credentialSourceAvailable && (
        <AnalyticsViewSwitch view={credentialSourceView ? "credential-source" : "usage"} onView={setView} />
      )}
      {credentialSourceView && activeOrg ? (
        <div className="space-y-4">
          {header}
          <AnalyticsCredentialSource orgId={activeOrg.id} days={byokDaysForRange(search.range)} onRange={(range) => setSearch({ ...search, range })} />
        </div>
      ) : source ? (
        <AnalyticsWorkspace
          source={source}
          state={state}
          onStateChange={onStateChange}
          memberDetail={Boolean(memberId)}
          enableEfficiency
          leaderboardMembers={members ?? undefined}
          onOpenMember={isOrgAdmin && effectiveScope === "org" && !memberId ? (id) => {
            const agent = agentDirectory.get(id);
            if (agent) void navigate({ to: "/agents/$agentId", params: { agentId: agent.id } });
            else void navigate({ to: "/analytics/members/$memberId", params: { memberId: id }, search: { ...withoutMember(rawSearch), org: activeOrg!.id, scope: "org", tab: "overview" } });
          } : undefined}
          policyContent={memberId && activeOrg && user ? <MemberPolicies key={`${user.id}:${activeOrg.id}:${memberId}`} userId={user.id} organizationId={activeOrg.id} memberId={memberId} /> : undefined}
          header={header}
          requestTools={!memberId && isOrgAdmin && effectiveScope === "org" && activeOrg && user ? <GenerationInvestigation key={`${user.id}:${activeOrg.id}:${search.execution ?? ""}`} identity={{ userId: user.id, organizationId: activeOrg.id }} organizationName={activeOrg.name} initialExecutionId={search.execution} /> : undefined}
          renderRequestEvidence={activeOrg && user ? (row) => <RequestEvidence key={row.execution_id || row.id} row={row} identity={{ userId: user.id, organizationId: activeOrg.id }} /> : undefined}
          onInspectExecution={isOrgAdmin && effectiveScope === "org" ? (execution) => { void navigate({ to: "/analytics", search: { ...rawSearch, org: activeOrg!.id, member: memberId ?? search.member, scope: "org", tab: "requests", execution } }); } : undefined}
          depth={depth}
        />
      ) : (
        <div className="space-y-4">
          {header}
          {effectiveScope === "team" &&
            rosterReady &&
            teams !== null &&
            teams.length === 0 &&
            !teamFailed && (
              <EmptyState
                title="You are not on a team yet"
                description="Team analytics show requests explicitly attributed to a team. Ask an organization admin to add you to one."
              />
            )}
        </div>
      )}
    </div>
  );
}
