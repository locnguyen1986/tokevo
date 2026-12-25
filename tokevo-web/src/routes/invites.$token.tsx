import { createFileRoute, Link } from "@tanstack/react-router";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button, Input, Label } from "@tokevo/ui";
import { MIN_PASSWORD_LENGTH, registerInvited, type InvitedAccount } from "@tokevo/session/password-auth";
import { bootstrapLogin } from "@/lib/post-login";
import { useAuth } from "@/stores/auth-store";
import { invitedAccount, inviteService, needsNoSignIn, type InvitePreview, type InviteAcceptance } from "@/services/invite-service";
import { useOrganizationStore } from "@/stores/organization-store";
import { useOrganizationWelcomeStore } from "@/stores/organization-welcome-store";
import { organizationRoleHelp, organizationRoleLabels } from "@/components/admin/people-model";

export const Route = createFileRoute("/invites/$token")({ component: AcceptInvitePage });

function AcceptInvitePage() {
  const { token } = Route.useParams();
  const userId = useAuth((state) => state.user?.id);
  const authenticated = useAuth((state) => state.isAuthenticated);
  if (!authenticated) return <Guest key={token} token={token} />;
  return <Invitation key={`${userId}:${token}`} token={token} />;
}

let justRegisteredFor: string | null = null;

function Guest({ token }: { token: string }) {
  const [invited, setInvited] = useState<InvitedAccount | null>(null);
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    let cancelled = false;
    void invitedAccount(token).then((value) => { if (!cancelled) setInvited(value); });
    return () => { cancelled = true; };
  }, [token]);

  async function join(event: FormEvent) {
    event.preventDefault();
    if (password.length < MIN_PASSWORD_LENGTH) { setError(`Use at least ${MIN_PASSWORD_LENGTH} characters.`); return; }
    setBusy(true); setError(null);
    try {
      const session = await registerInvited({ token, name, password });
      await bootstrapLogin(session.access_token, { returnTo: window.location.pathname });
      justRegisteredFor = token;
      useAuth.getState().loginWithOAuth(session);
    } catch (error) {
      setError(error instanceof Error ? error.message : "Could not create the account. Try again.");
      setBusy(false);
    }
  }
  if (!needsNoSignIn(invited)) return <Shell><p role="status">Looking up your invitation...</p></Shell>;
  if (invited.account === "ask_administrator") return <Shell>
    <h1 className="mb-3 text-2xl font-medium">One more step</h1>
    <p className="text-sm text-muted-foreground">There is no account for {invited.email} yet, and only an administrator of this Tokevo can invite new people to it. Ask them for an invitation.</p>
  </Shell>;
  return <Shell>
    <h1 className="mb-1 text-2xl font-medium">Create your account</h1>
    <p className="mb-5 text-sm text-muted-foreground">You are invited as {invited.email}.</p>
    <form className="space-y-4 text-left" onSubmit={(event) => void join(event)}>
      <input type="hidden" name="email" autoComplete="username" value={invited.email} readOnly />
      <div className="space-y-1.5"><Label htmlFor="invited-name">Your name</Label><Input id="invited-name" autoComplete="name" value={name} onChange={(event) => setName(event.target.value)} required autoFocus /></div>
      <div className="space-y-1.5"><Label htmlFor="invited-password">Password</Label><Input id="invited-password" type="password" autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} aria-describedby="invited-password-help" required /><p id="invited-password-help" className="text-xs text-muted-foreground">At least {MIN_PASSWORD_LENGTH} characters.</p></div>
      {error && <p role="alert" className="break-words text-sm text-destructive">{error}</p>}
      <Button type="submit" className="w-full" disabled={busy}>{busy ? "Joining..." : "Create account and join"}</Button>
    </form>
  </Shell>;
}

function Invitation({ token }: { token: string }) {
  const [preview, setPreview] = useState<InvitePreview | null>(null);
  const [result, setResult] = useState<InviteAcceptance | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; };
  }, []);
  useEffect(() => {
    let cancelled = false;
    void inviteService.preview(token).then((value) => {
      if (!cancelled) { setPreview(value); setError(null); }
    }).catch((error: unknown) => {
      if (!cancelled) setError(error instanceof Error ? error.message : "Could not load this invitation.");
    });
    return () => { cancelled = true; };
  }, [token, attempt]);

  useEffect(() => {
    if (!preview || justRegisteredFor !== token) return;
    justRegisteredFor = null;
    if (!preview.completed) void accept();
  });

  async function accept() {
    setBusy(true); setError(null);
    try {
      const value = await inviteService.accept(token);
      if (!alive.current) return;
      setResult(value);
      if (value.completed && !value.unavailable_team_ids?.length) await openOrganization();
    } catch (error) {
      if (alive.current) setError(error instanceof Error ? error.message : "Joining could not finish. Retry to resume safely.");
    } finally { if (alive.current) setBusy(false); }
  }
  async function openOrganization() {
    if (!preview) return;
    setBusy(true); setError(null);
    try {
      useOrganizationWelcomeStore.getState().dismiss();
      const { activeOrganizationId, switchOrganization } = useOrganizationStore.getState();
      if (activeOrganizationId === preview.organization_id) window.location.assign("/setup");
      else await switchOrganization(preview.organization_id, { retryOnPendingMembership: true, returnTo: "/setup" });
    } catch (error) {
      if (alive.current) setError(`Could not switch organizations. New memberships may take a few seconds to become available. Retry Open organization. ${error instanceof Error ? error.message : ""}`);
    } finally { if (alive.current) setBusy(false); }
  }
  const completed = result?.completed || preview?.completed;
  const unavailable = result?.unavailable_team_ids ?? preview?.unavailable_team_ids ?? [];
  return <Shell>
    <h1 className="mb-3 text-2xl font-medium">{preview ? `${completed ? "Invitation accepted for" : "Join"} ${preview.organization_name}` : "Organization invitation"}</h1>
    {error && <p role="alert" className="mb-4 break-words text-sm text-destructive">{error}</p>}
    {!preview ? <>
      {!error && <p role="status">Looking up your invitation...</p>}
      {error && <Button onClick={() => setAttempt((value) => value + 1)}>Retry lookup</Button>}
    </> : <>
      <p className="mb-3 text-muted-foreground">{preview.email}</p>
      {!completed && <>
        <p className="mb-2">Organization role: <strong>{organizationRoleLabels[preview.role]}</strong></p>
        <p className="mb-4 text-sm text-muted-foreground">{organizationRoleHelp[preview.role]}</p>
        <div className="mb-4 rounded-md border p-3 text-left text-sm">
          <p className="font-medium">Teams included</p>
          {preview.teams?.length ? <ul className="mt-2 list-inside list-disc">{preview.teams.map((team) => <li key={team.id}>{team.name}</li>)}</ul> : <p>No teams selected.</p>}
          <p className="mt-2 text-muted-foreground">You join the organization first, then the selected teams as a member. Existing roles are preserved.</p>
        </div>
        {preview.expires_at && <p className="mb-4 text-xs text-muted-foreground">Accept before {new Date(preview.expires_at).toLocaleString()}.</p>}
      </>}
      {unavailable.length > 0 && <p role="status" className="mb-4 text-sm">{unavailable.length} selected {unavailable.length === 1 ? "team is" : "teams are"} no longer available. {completed ? "Those teams were not joined. An administrator can help with team access." : "Ask an administrator to update the pending invitation."}</p>}
      {completed ? <>
        <p className="mb-4 text-sm text-muted-foreground">Acceptance is complete. Open the organization to continue with your current access. Reusing this link does not restore access that was later removed.</p>
        <Button className="w-full" disabled={busy} onClick={() => void openOrganization()}>{busy ? "Opening..." : "Open organization"}</Button>
      </> : <Button className="w-full" disabled={busy} onClick={() => void accept()}>{busy ? "Joining..." : error ? "Retry acceptance" : "Accept invitation"}</Button>}
    </>}
    <Link to="/" className="mt-4 inline-block text-sm underline">Back to Home</Link>
  </Shell>;
}

function Shell({ children }: { children: React.ReactNode }) {
  return <div className="flex min-h-screen items-center justify-center px-4 py-8"><div className="w-full max-w-md break-words rounded-xl border bg-background p-5 text-center shadow-sm sm:p-8">{children}</div></div>;
}
