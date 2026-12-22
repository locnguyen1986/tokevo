import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { Loader2 } from "lucide-react";
import { Button, Input, Label } from "@tokevo/ui";
import { organizationService } from "@/services/organization-service";
import { useOrganizationStore } from "@/stores/organization-store";
import { useAuth } from "@/stores/auth-store";
import { suggestedTeamName } from "./setup-model";
import { FIELD, Note, Problem, Step } from "./setup-ui";

/** Creates the shared organization and reopens this page inside it. */
export function TeamStep({ teamName, canCreate }: { teamName: string | null; canCreate: boolean }) {
  const email = useAuth((s) => s.user?.email);
  const switchOrganization = useOrganizationStore((s) => s.switchOrganization);
  const [name, setName] = useState(() => suggestedTeamName(email));
  const [createdId, setCreatedId] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (teamName !== null) {
    return (
      <Step id="team" title="Your team" state="Done">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="min-w-0 break-words text-base font-medium">{teamName}</p>
          {canCreate ? <Link to="/organizations/create" className="py-2 text-sm underline underline-offset-4">Create another team</Link> : null}
        </div>
      </Step>
    );
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    if (createdId === null && !name.trim()) {
      setError("Enter a team or company name.");
      return;
    }
    setBusy(true);
    setError(null);
    let id = createdId;
    try {
      if (id === null) {
        id = (await organizationService.create(name.trim())).id;
        setCreatedId(id);
      }
      // A full reload drops everything loaded for the previous organization.
      await switchOrganization(id, { retryOnPendingMembership: true, returnTo: "/setup" });
    } catch (failure) {
      setError(id !== null
        ? "Your team is created, but opening it is still pending. Try again in a few seconds."
        : failure instanceof Error ? failure.message : "Could not create the team. Try again.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Step id="team" title="Name your team" state="Skip if it’s only you">
      <form onSubmit={submit} noValidate className="space-y-1.5" aria-busy={busy}>
        <Label htmlFor="setup-team-name">Team or company name</Label>
        <div className="flex max-w-xl flex-wrap gap-2">
          <Input
            id="setup-team-name"
            value={name}
            onChange={(event) => { setName(event.target.value); setError(null); }}
            disabled={busy || createdId !== null}
            aria-invalid={Boolean(error)}
            autoComplete="organization"
            maxLength={255}
            placeholder="Acme"
            className={`${FIELD} min-w-0 flex-1 basis-60`}
          />
          <Button type="submit" size="lg" variant="outline" className="h-11" disabled={busy}>
            {busy ? <Loader2 className="animate-spin" aria-hidden /> : null}
            {busy ? "Opening your team" : createdId !== null ? "Open team" : "Create team"}
          </Button>
        </div>
      </form>
      <Note>Keys, limits and spending are counted per team. You need one before you can invite people.</Note>
      {error ? <Problem>{error}</Problem> : null}
    </Step>
  );
}
