import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import { PageHeader, Switch, toast } from "@tokevo/ui";
import { EmptyState, ErrorBanner, KpiTile, SpendQualityTiles, Panel, deltaOf, formatCount, formatCurrency, formatPercent, parseNumber } from "@tokevo/analytics";

import { useReportsAccess } from "@/components/admin/usage-reports-access";
import { errorMessage } from "@/components/capture/capture-access";
import { useLoaded } from "@/components/people/people-data";
import { projectService, type EmailSettings, type ProjectChange, type WeekSummary } from "@/services/project-service";
import { orgAnalyticsSource } from "@/services/analytics-service";
import { useAuth } from "@/stores/auth-store";
import { explanationText, signedCurrency, weekLabel } from "./project-model";
import { BudgetBar, LimitsLink, ProjectsTabs } from "./project-parts";

export function WeekPage() {
  const userId = useAuth((s) => s.user?.id);
  const access = useReportsAccess();
  return (
    <div className="min-w-0 space-y-6">
      <PageHeader as="h1" title="Weekly summary" description="What changed in the last complete week, Monday to Monday in UTC." />
      {access.isAdmin ? <ProjectsTabs active="week" /> : null}
      {access.rbacError ? <ErrorBanner message="Could not load your permissions." onRetry={access.retryRbac} /> : null}
      {!access.ready || !access.orgId ? (
        access.rbacError ? null : <p role="status" className="text-sm text-muted-foreground">Checking access…</p>
      ) : access.isAdmin ? (
        <Week key={`${userId}:${access.orgId}`} orgId={access.orgId} userId={userId ?? 0} />
      ) : (
        <EmptyState title="The weekly summary is for administrators" description="Your own projects and your part of them are on the Projects page." />
      )}
    </div>
  );
}

function Week({ orgId, userId }: { orgId: number; userId: string | number }) {
  const source = useMemo(() => orgAnalyticsSource({ userId, organizationId: orgId }, { admin: true }), [userId, orgId]);
  const week = useLoaded(() => projectService.week(), [orgId]);
  if (week.error) return <ErrorBanner message={`Could not load the weekly summary: ${week.error}`} onRetry={week.reload} />;
  if (!week.data) return <p role="status" className="text-sm text-muted-foreground">Loading the week…</p>;
  const w = week.data;
  const total = parseNumber(w.total.cost_usd);
  const unassigned = total > 0 ? parseNumber(w.unassigned.cost_usd) / total : 0;
  const why = explanationText(w.explained);
  const query = { window: { start: w.start.slice(0, 10), end: new Date(Date.parse(w.end) - 86_400_000).toISOString().slice(0, 10) }, filters: {} };
  return (
    <div className="space-y-6">
      <div className="grid gap-3 sm:grid-cols-3">
        <KpiTile label={weekLabel(w.start, w.end)} value={formatCurrency(w.total.cost_usd)} delta={deltaOf(parseNumber(w.total.cost_usd), parseNumber(w.total.previous_cost_usd))} hint={formatCount(w.total.requests, "request")} />
        <KpiTile label="Change" value={signedCurrency(w.change_usd)} hint={`${formatCurrency(w.total.previous_cost_usd)} the week before`} />
        <KpiTile label="Not in a project" value={formatCurrency(w.unassigned.cost_usd)} hint={`${formatPercent(unassigned, 0)} of the week`} />
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        <SpendQualityTiles source={source} query={query} />
      </div>
      {why ? <p className="text-sm text-muted-foreground">The change: {why}.</p> : null}
      {w.projects === 0 ? (
        <Panel title="No projects yet">
          <p className="text-sm text-muted-foreground"><Link to="/projects" className="text-primary underline-offset-2 hover:underline">Create one</Link> to see which part of your work changed.</p>
        </Panel>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          <Movers title="Grew most" rows={w.grew} empty="No project cost more than the week before." />
          <Movers title="Shrank most" rows={w.shrank} empty="No project cost less than the week before." />
        </div>
      )}
      <Budgets week={w} />
      <EmailSettingsPanel week={w} />
    </div>
  );
}

function Movers({ title, rows, empty }: { title: string; rows: ProjectChange[]; empty: string }) {
  return (
    <Panel title={title}>
      {rows.length === 0 ? <p className="text-sm text-muted-foreground">{empty}</p> : (
        <ul className="divide-y divide-border">
          {rows.map((r) => {
            const why = explanationText(r.explained);
            return (
              <li key={r.id} className="space-y-0.5 py-2">
                <div className="flex items-baseline justify-between gap-3 text-sm">
                  <span className="min-w-0 truncate font-medium">{r.name}</span>
                  <span className="shrink-0 tabular-nums">{signedCurrency(r.change_usd)}<span className="ml-2 text-xs text-muted-foreground">to {formatCurrency(r.cost_usd)}</span></span>
                </div>
                {why ? <p className="text-xs text-muted-foreground">{why}</p> : null}
              </li>
            );
          })}
        </ul>
      )}
    </Panel>
  );
}

function Budgets({ week }: { week: WeekSummary }) {
  return (
    <Panel title="Near or over budget" description="The calendar month up to the end of the week, against the monthly budget of the project.">
      {week.budgets.length === 0 ? <p className="text-sm text-muted-foreground">No project has used 80% of its monthly budget.</p> : (
        <ul className="space-y-3">
          {week.budgets.map((b) => (
            <li key={b.id} className="flex flex-wrap items-start justify-between gap-3">
              <span className="text-sm font-medium">{b.name}</span>
              <BudgetBar name={b.name} spent={b.month_cost_usd} budget={b.monthly_budget_usd} state={b.state} />
            </li>
          ))}
        </ul>
      )}
      <p className="mt-3 text-xs text-muted-foreground">A project budget never stops a request. <LimitsLink>Set a usage limit</LimitsLink> for that.</p>
    </Panel>
  );
}

const EMAILS: { key: keyof EmailSettings; label: string; hint: string; on: string; off: string }[] = [
  { key: "email_admins", label: "Email owners and admins every Monday", hint: "A short email with a link to this page.", on: "Owners and admins get a link every Monday", off: "The weekly email is off" },
  { key: "email_unusual_days", label: "Email owners and admins about unusual spending", hint: "At most one email a day, when a day costs over $5 and over three times a usual day.", on: "Owners and admins get an email about an unusual day", off: "The email about unusual spending is off" },
];

function EmailSettingsPanel({ week }: { week: WeekSummary }) {
  const [emails, setEmails] = useState<EmailSettings>({ email_admins: week.email_admins, email_unusual_days: week.email_unusual_days });
  const [saving, setSaving] = useState(false);
  const save = async (next: EmailSettings, message: string) => {
    setSaving(true);
    try {
      setEmails(await projectService.setEmails(next));
      toast.success(message);
    } catch (err) {
      toast.error(errorMessage(err, "The setting could not be saved."));
    } finally {
      setSaving(false);
    }
  };
  return (
    <Panel title="Email" description={week.email_configured ? "The figures stay here, behind sign-in." : "Email is not configured on this deployment, so nothing is sent."}>
      <div className="space-y-4">
        {EMAILS.map((e) => (
          <div key={e.key} className="flex items-start justify-between gap-6">
            <div className="min-w-0">
              <p className="text-sm font-medium">{e.label}</p>
              <p className="text-xs text-muted-foreground">{e.hint}</p>
            </div>
            <Switch checked={emails[e.key]} disabled={saving} onCheckedChange={(on) => void save({ ...emails, [e.key]: on }, on ? e.on : e.off)} aria-label={e.label} />
          </div>
        ))}
      </div>
    </Panel>
  );
}
