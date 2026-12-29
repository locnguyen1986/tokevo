import { useState } from "react";
import { Switch, toast } from "@tokevo/ui";
import { Panel, formatCurrency } from "@tokevo/analytics";

import { errorMessage } from "@/components/capture/capture-access";
import { projectService, type EmailSettings, type ProjectChange, type WeekSummary } from "@/services/project-service";
import { explanationText, signedCurrency } from "./project-model";
import { BudgetBar, LimitsLink } from "./project-parts";

export function Movers({ title, rows, empty }: { title: string; rows: ProjectChange[]; empty: string }) {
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

export function WeekBudgets({ week }: { week: WeekSummary }) {
  if (week.budgets.length === 0) return null;
  return (
    <Panel title="Near or over budget" description="The calendar month up to the end of the week, against the monthly budget of the project.">
      <ul className="space-y-3">
        {week.budgets.map((b) => (
          <li key={b.id} className="flex flex-wrap items-start justify-between gap-3">
            <span className="text-sm font-medium">{b.name}</span>
            <BudgetBar name={b.name} spent={b.month_cost_usd} budget={b.monthly_budget_usd} state={b.state} />
          </li>
        ))}
      </ul>
      <p className="mt-3 text-xs text-muted-foreground">A project budget never stops a request. <LimitsLink>Set a usage limit</LimitsLink> for that.</p>
    </Panel>
  );
}

const EMAILS: { key: keyof EmailSettings; label: string; hint: string; on: string; off: string }[] = [
  { key: "email_admins", label: "Email owners and admins every Monday", hint: "A short email with a link to this page.", on: "Owners and admins get a link every Monday", off: "The weekly email is off" },
  { key: "email_unusual_days", label: "Email owners and admins about unusual spending", hint: "At most one email a day, when a day costs over $5 and over three times a usual day.", on: "Owners and admins get an email about an unusual day", off: "The email about unusual spending is off" },
];

export function WeekEmails({ week }: { week: WeekSummary }) {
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
    <Panel title="Emails" description={week.email_configured ? "The figures stay here, behind sign-in." : "Email is not configured on this deployment, so nothing is sent."}>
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
