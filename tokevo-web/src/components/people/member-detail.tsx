import { useLayoutEffect, useMemo, useState } from "react";
import { Link, useLocation, useParams } from "@tanstack/react-router";
import { ArrowLeft } from "lucide-react";
import { Badge, Button, PageHeader, toast } from "@tokevo/ui";
import { type AnalyticsSource, EmptyState, ErrorBanner, invalidateAnalytics } from "@tokevo/analytics";
import { MEMBER_LOCK_REASON, assignableRoles, memberLock, organizationRoleLabels, peopleActor, type PeopleActor, type PeopleRole } from "@/components/admin/people-model";
import { RoleSelect } from "./role-select";
import { organizationActiveService } from "@/services/admin-service";
import { UrlAnalyticsWorkspace } from "@/components/workspace/url-analytics-workspace";
import { searchAsStrings, tidySearch, type SearchRecord } from "@/lib/search-record";
import { useOrgUsageAuthority } from "@/lib/usage-authority";
import { meAnalyticsSource, pinnedOrgAnalyticsSource } from "@/services/analytics-service";
import { memberInsightsSource } from "@/services/insights-service";
import { ORG_FEATURE_INSIGHTS, orgFeatureOn, useOrgFeatures } from "@/stores/org-features-store";
import { useAuth } from "@/stores/auth-store";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";
import { useUIPreferences } from "@/stores/ui-preferences-store";
import { DetailModeToggle } from "@/components/workspace/detail-mode-toggle";
import { useOrgMembers, useTeamsDirectory } from "./people-data";
import { MemberInsightsCalendar } from "./insights-panels";

export function MemberDetailPage() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return <ScopedMemberDetail key={`${userId}:${orgId}`} />;
}

function ScopedMemberDetail() {
  const params = useParams({ strict: false }) as { userId?: string };
  const memberId = String(params.userId ?? "");
  const location = useLocation();
  const search = useMemo(() => searchAsStrings(location.search as SearchRecord), [location.search]);
  const teamId = search.team ? Number(search.team) : undefined;
  const organizations = useOrganizationStore((s) => s.organizations);
  const activeOrganizationId = useOrganizationStore((s) => s.activeOrganizationId);
  const org = resolveActiveOrganization(organizations, activeOrganizationId);
  const user = useAuth((s) => s.user);
  const depth = useUIPreferences((s) => s.detailMode);
  const authority = useOrgUsageAuthority(org?.id);
  const identity = useMemo(() => ({ userId: user?.id ?? "anonymous", organizationId: org?.id ?? null }), [user?.id, org?.id]);
  useLayoutEffect(() => {
    invalidateAnalytics();
  }, [identity]);

  const members = useOrgMembers(org?.id);
  const teams = useTeamsDirectory(org?.id);
  const member = members.data?.find((m) => String(m.user_id) === memberId);
  const team = teamId ? teams.data?.find((t) => t.internal_id === teamId) : undefined;
  const isSelf = member?.is_self === true;
  const selfUnknown = members.loading && !members.data;
  const backSearch = tidySearch({ ...(search.range ? { range: search.range } : {}), ...(search.start ? { start: search.start } : {}), ...(search.end ? { end: search.end } : {}), ...(search.expanded ? { expanded: search.expanded } : {}) });
  const name = member?.name || member?.email || `Member ${memberId}`;

  const source: AnalyticsSource | null = useMemo(() => {
    if (!authority.rbacReady || !memberId) return null;
    if (authority.canViewOrgUsage) {
      return pinnedOrgAnalyticsSource(identity, { userId: memberId, ...(teamId ? { teamId: String(teamId) } : {}) }, {
        admin: true,
        title: name,
        description: team ? `Usage attributed to ${team.name} by ${name}.` : `${name}'s usage across the organization.`,
      });
    }
    if (isSelf && !teamId) return meAnalyticsSource(identity);
    return null;
  }, [authority.rbacReady, authority.canViewOrgUsage, memberId, identity, teamId, team, name, isSelf]);
  const orgFeatures = useOrgFeatures(org?.id);
  const insights = useMemo(() => {
    if (!authority.rbacReady || !memberId || !authority.canViewInsights) return null;
    if (!orgFeatureOn(orgFeatures.features, ORG_FEATURE_INSIGHTS)) return null;
    return memberInsightsSource(identity, { id: Number(memberId), name }, { admin: true });
  }, [authority.rbacReady, authority.canViewInsights, memberId, identity, name, orgFeatures.features]);


  return (
    <div className="min-w-0 space-y-6">
      <Button variant="link" size="sm" asChild className="px-0">
        {team ? (
          <Link to="/people/teams" search={backSearch}><ArrowLeft className="size-4" aria-hidden />Back to teams</Link>
        ) : (
          <Link to="/people/members" search={backSearch}><ArrowLeft className="size-4" aria-hidden />Back to members</Link>
        )}
      </Button>
      {members.error ? <ErrorBanner message="Members could not be loaded." onRetry={members.reload} /> : null}
      <PageHeader
        as="h1"
        title={name}
        description={
          team
            ? `${team.name} · usage attributed to this team in the selected period · not this person's organization-wide total`
            : `${org?.name ?? "Organization"} · usage across the organization in the selected period`
        }
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <DetailModeToggle />
            {member?.is_owner ? (
              <Badge variant="secondary">Owner</Badge>
            ) : member ? (
              <MemberRoleSlot member={member} roster={members.data ?? []} canAdminister={authority.canAdminister} orgId={org?.id} onChanged={members.reload} />
            ) : null}
            {member?.disabled_at ? <Badge variant="outline">Disabled in this organization</Badge> : null}
            {members.data && !member ? <Badge variant="outline">Not in the directory</Badge> : null}
          </div>
        }
      />
      <section aria-label="Reported progress" className="grid gap-3 rounded-xl border border-border bg-card p-4 text-sm sm:grid-cols-3">
        <div><p className="text-xs text-muted-foreground">Current reported progress</p><p className="font-medium">Not reported</p></div>
        <div><p className="text-xs text-muted-foreground">Current sessions · session-hours</p><p className="font-medium">Not reported</p></div>
        <div><p className="text-xs text-muted-foreground">Source reports</p><p className="font-medium">No reporting source connected</p></div>
      </section>
      {authority.rbacUnavailable ? <ErrorBanner message="Could not load your permissions, so usage is unavailable until they are." onRetry={authority.retry} /> : null}
      {insights ? <MemberInsightsCalendar source={insights} memberId={Number(memberId)} /> : null}
      {source ? (
        <UrlAnalyticsWorkspace source={source} preserve={["team", "expanded"]} depth={depth} />
      ) : authority.rbacReady && !selfUnknown ? (
        <EmptyState title="Usage is restricted" description={isSelf && teamId ? "Your team-attributed usage is available to organization usage administrators; your own usage across the organization is on Analytics." : "Member usage is available to organization usage administrators."} />
      ) : (
        <p role="status" className="text-sm text-muted-foreground">Checking access…</p>
      )}
    </div>
  );
}

function MemberRoleSlot({ member, roster, canAdminister, orgId, onChanged }: {
  member: OrganizationMember;
  roster: OrganizationMember[];
  canAdminister: boolean;
  orgId?: number;
  onChanged: () => void;
}) {
  const actor: PeopleActor = peopleActor(roster);
  const lock = memberLock(actor, member);
  if (canAdminister && !lock) return <MemberRoleControl member={member} orgId={orgId} roles={assignableRoles(actor)} onChanged={onChanged} />;
  return <Badge variant="outline" title={lock && lock !== "not_admin" ? MEMBER_LOCK_REASON[lock] : undefined}>{organizationRoleLabels[member.role] ?? member.role}</Badge>;
}

function MemberRoleControl({ member, orgId, roles, onChanged }: { member: OrganizationMember; orgId?: number; roles: PeopleRole[]; onChanged: () => void }) {
  const [busy, setBusy] = useState(false);
  const name = member.name || member.email || `Member ${member.user_id}`;
  async function change(next: PeopleRole) {
    if (next === member.role) return;
    const state = useOrganizationStore.getState();
    if (state.isSwitching || resolveActiveOrganization(state.organizations, state.activeOrganizationId)?.id !== orgId) {
      toast.error("The active organization changed. Reload and try again.");
      return;
    }
    setBusy(true);
    try {
      const result = await organizationActiveService.upsertMember(member.user_id, next);
      if (result.pending) toast.info(`${name} is now ${organizationRoleLabels[next] ?? next} — pending confirmation by the authorization service`);
      else toast.success(`${name} is now ${organizationRoleLabels[next] ?? next}`);
      onChanged();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to update role");
    } finally {
      setBusy(false);
    }
  }
  return (
    <RoleSelect value={member.role} roles={roles} label={`Organization role for ${name}`} disabled={busy} onChange={(next) => void change(next)} className="h-8 w-52 text-xs" />
  );
}
