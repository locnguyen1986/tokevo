import { useCallback, useEffect, useState } from "react";
import { Link } from "@tanstack/react-router";
import { Check, Copy, Loader2, X } from "lucide-react";
import { Button, Input, Label, toast } from "@tokevo/ui";
import { organizationActiveService, type OrgInvite } from "@/services/admin-service";
import { organizationBudgetService } from "@/services/usage-limits-service";
import { useBillingAvailability } from "@tokevo/session/deployment-store";
import { parseEmails, perPersonLimit } from "./setup-model";
import { FIELD, Note, Problem, Step } from "./setup-ui";

const LIMITS = ["20", "50", "200", ""];

export function PeopleStep({ organizationId, canLimit }: { organizationId: number; canLimit: boolean }) {
  // Tokevo Lite has no self-service sign-up, so an invited person needs an account first.
  const lite = useBillingAvailability() === false;
  const [text, setText] = useState("");
  const [people, setPeople] = useState<string[]>([]);
  const [limit, setLimit] = useState("50");
  const [current, setCurrent] = useState<UsageLimitPolicy | null>(null);
  const [sent, setSent] = useState<OrgInvite[]>([]);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  const loadLimit = useCallback(
    () =>
      organizationBudgetService(organizationId).listPolicies().then((policies) => {
        const policy = perPersonLimit(policies, organizationId) ?? null;
        setCurrent(policy);
        return policy;
      }),
    [organizationId],
  );
  useEffect(() => {
    // Without an answer the page offers a limit; sending checks again first.
    if (canLimit) loadLimit().catch(() => undefined);
  }, [canLimit, loadLimit]);

  function add(raw: string): string[] {
    const { emails, rejected } = parseEmails(raw);
    const all = [...new Set([...people, ...emails])];
    setPeople(all);
    setText(rejected.join(", "));
    setProblem(rejected.length > 0 ? `${rejected.length === 1 ? "This is not an email address" : "These are not email addresses"}: ${rejected.join(", ")}` : null);
    return rejected.length > 0 ? [] : all;
  }

  async function send() {
    const all = text.trim() ? add(text) : people;
    if (busy || all.length === 0) return;
    setBusy(true);
    setProblem(null);
    const failed: string[] = [];
    try {
      // The limit goes first, so nobody starts without it.
      if (canLimit && limit && !(await loadLimit())) {
        await organizationBudgetService(organizationId).createPolicy({
          scope_kind: "organization",
          scope_id: organizationId,
          allocation: "per_user",
          window_kind: "calendar_month",
          time_zone: "UTC",
          name: "Monthly limit per person",
          limit_usd: limit,
          enforcement_mode: "block",
          enabled: true,
        });
        await loadLimit();
      }
      let reason = "";
      for (const email of all) {
        try {
          const invite = await organizationActiveService.createInvite(email, "member");
          setSent((list) => [...list, invite]);
        } catch (failure) {
          failed.push(email);
          reason = failure instanceof Error ? failure.message : "the server refused the invitation";
        }
      }
      setPeople(failed);
      if (failed.length > 0) setProblem(`Could not invite ${failed.join(", ")}: ${reason}`);
    } catch (failure) {
      setProblem(`Nobody was invited, because the monthly limit could not be saved: ${failure instanceof Error ? failure.message : "try again."}`);
    } finally {
      setBusy(false);
    }
  }

  const amount = current?.limit_usd != null ? Number(current.limit_usd) : null;
  const state = sent.length > 0 ? `${sent.length} invited` : people.length > 0 ? `${people.length} to invite` : "Optional";

  return (
    <Step id="people" title="Invite your people" state={state}>
      <form className="space-y-1.5" noValidate onSubmit={(event) => { event.preventDefault(); add(text); }}>
        <Label htmlFor="setup-emails">Email addresses</Label>
        <div className="flex max-w-xl flex-wrap gap-2">
          <Input id="setup-emails" value={text} disabled={busy} placeholder="Paste one or many" autoComplete="off" inputMode="email"
            onChange={(event) => { setText(event.target.value); setProblem(null); }} className={`${FIELD} min-w-0 flex-1 basis-60`} />
          <Button type="submit" size="lg" variant="outline" className="h-11" disabled={busy || !text.trim()}>Add</Button>
        </div>
      </form>
      {people.length > 0 ? (
        <ul className="flex flex-wrap gap-2" aria-label="People to invite">
          {people.map((email) => (
            <li key={email} className="inline-flex max-w-full items-center rounded-md bg-muted pl-3 text-sm">
              <span className="min-w-0 break-all">{email}</span>
              <Button type="button" variant="ghost" size="icon" className="bg-transparent" aria-label={`Remove ${email}`} disabled={busy} onClick={() => setPeople((all) => all.filter((other) => other !== email))}><X aria-hidden /></Button>
            </li>
          ))}
        </ul>
      ) : null}
      {canLimit ? (
        amount !== null ? (
          <Note>Each person can use up to ${amount.toLocaleString("en-US")} a month. <Link to="/admin/organization/limits" className="underline underline-offset-4">Change limits</Link></Note>
        ) : (
          <div className="space-y-1.5">
            <Label htmlFor="setup-limit">Monthly limit for each person</Label>
            <select id="setup-limit" value={limit} disabled={busy} onChange={(event) => setLimit(event.target.value)}
              className="h-11 w-full max-w-64 rounded-md border border-input bg-card px-3 text-base outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 md:text-sm">
              {LIMITS.map((value) => <option key={value} value={value}>{value ? `$${value}` : "No limit"}</option>)}
            </select>
            <p className="max-w-prose text-sm leading-relaxed text-muted-foreground">
              {limit ? `Tokevo stops a person’s requests at $${limit} in a calendar month, yours included. The limit is saved when you send the invitations.` : "Requests are never stopped for cost. You can add a limit later."}
            </p>
          </div>
        )
      ) : null}
      {lite ? <Note>On Tokevo Lite, each person needs an account on this server before they can accept. Whoever runs the server creates it with one command, shown under “Sign-in” in the <a href="/docs/self-hosting/lite" target="_blank" rel="noreferrer" className="underline underline-offset-4">Lite guide</a>.</Note> : null}
      {problem ? <Problem>{problem}</Problem> : null}
      <Button size="lg" className="h-11" disabled={busy || (people.length === 0 && !text.trim())} onClick={() => void send()}>
        {busy ? <Loader2 className="animate-spin" aria-hidden /> : null}
        {busy ? "Sending" : people.length > 0 ? `Send ${people.length} invitation${people.length === 1 ? "" : "s"}` : "Send invitations"}
      </Button>
      {sent.length > 0 ? (
        <div className="space-y-2" role="status">
          <Note>
            {sent.some((invite) => invite.delivery_status === "not_configured" || invite.delivery_status === "failed")
              ? "This server could not send every email. Copy each person’s link and send it yourself; it works only for their address and is shown only now."
              : "The invitations are on their way. You can also send each person their link; it works only for their address and is shown only now."}
          </Note>
          <ul className="divide-y border-y" aria-label="Invitations">
            {sent.map((invite) => <Invitation key={invite.id} invite={invite} />)}
          </ul>
        </div>
      ) : null}
    </Step>
  );
}

function Invitation({ invite }: { invite: OrgInvite }) {
  const [copied, setCopied] = useState(false);
  const link = invite.accept_url ? new URL(invite.accept_url, window.location.origin).toString() : null;
  const delivery = invite.delivery_status === "delivered" ? "Email sent" : invite.delivery_status === "pending" ? "Email on its way" : "Email not sent";
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 py-2">
      <span className="min-w-0 flex-1 basis-56 text-sm"><span className="block break-all font-medium">{invite.email}</span><span className="text-xs text-muted-foreground">{delivery}</span></span>
      {link ? (
        <Button size="sm" variant="outline" aria-label={`Copy the link for ${invite.email}`} onClick={() => {
          navigator.clipboard.writeText(link).then(() => setCopied(true), () => toast.error("The browser refused to copy. Create a new link under People."));
        }}>{copied ? <Check aria-hidden /> : <Copy aria-hidden />}{copied ? "Copied" : "Copy link"}</Button>
      ) : null}
    </li>
  );
}
