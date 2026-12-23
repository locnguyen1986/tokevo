import { useState } from "react";
import { Button, toast } from "@tokevo/ui";
import { ErrorBanner } from "@tokevo/analytics";
import { organizationTeamsService, type OrgTeam, type OrgTeamDeleteImpact } from "@/services/admin-service";
import { useLoaded } from "./people-data";
import { errorText } from "./team-membership";

/** The sub-teams that block a delete, with archived ones marked. */
export function blockingNames(impact: OrgTeamDeleteImpact): string {
  return impact.children.map((c) => (c.archived ? `${c.name} (archived)` : c.name)).join(", ");
}

/**
 * The organization's archived teams, for administrators. The directory lists
 * live teams only, so this is where an archived team is brought back, or
 * deleted because it still blocks deleting its parent.
 *
 * `teams` is the loaded live directory: the archived list is read again
 * whenever that changes, so archiving a team moves it here.
 */
export function ArchivedTeams({ teams, organizationId, onChanged }: {
  teams: OrgTeam[];
  organizationId: number | undefined;
  onChanged: () => void;
}) {
  const archived = useLoaded(
    () => organizationTeamsService.list({ includeArchived: true }).then((r) => (r.data ?? []).filter((t) => t.archived)),
    [organizationId, teams],
    Boolean(organizationId),
  );
  const [busy, setBusy] = useState<number | null>(null);

  async function run(team: OrgTeam, action: () => Promise<string | null>) {
    if (busy !== null) return;
    setBusy(team.internal_id);
    try {
      const done = await action();
      if (done) {
        toast.success(done);
        onChanged();
      }
    } catch (e) {
      toast.error(errorText(e));
    } finally {
      setBusy(null);
    }
  }

  const unarchive = (team: OrgTeam) => run(team, async () => {
    await organizationTeamsService.unarchive(team.internal_id);
    return `${team.name} is active again`;
  });

  const remove = (team: OrgTeam) => run(team, async () => {
    const impact = await organizationTeamsService.deleteImpact(team.internal_id);
    if (impact.blocked) {
      toast.error(`${team.name} still has sub-teams (${blockingNames(impact)}). Delete them first.`);
      return null;
    }
    const people = impact.direct_members === 1 ? "1 member" : `${impact.direct_members} members`;
    if (!globalThis.confirm(`Delete ${team.name} (${people})? Its roster and team roles are removed. API keys attributed to this team stop working until they are reissued. Usage history keeps the team id. This cannot be undone.`)) return null;
    await organizationTeamsService.remove(team.internal_id);
    return `${team.name} deleted`;
  });

  if (archived.error) return <ErrorBanner message="Archived teams could not be loaded." onRetry={archived.reload} />;
  if (!archived.data?.length) return null;
  return (
    <details className="rounded-md border p-3 text-sm">
      <summary className="cursor-pointer font-medium">Archived teams ({archived.data.length})</summary>
      <p className="mt-2 text-xs text-muted-foreground">
        An unarchived team returns under its parent, or to the top level when the parent is archived or its old place is now too deep. An archived sub-team blocks deleting its parent.
      </p>
      <ul className="mt-2 divide-y">
        {archived.data.map((team) => (
          <li key={team.internal_id} className="flex flex-wrap items-center justify-between gap-2 py-2">
            <span className="min-w-0 truncate">{team.name}</span>
            <span className="flex gap-2">
              <Button variant="outline" size="sm" aria-label={`Unarchive ${team.name}`} disabled={busy !== null} onClick={() => void unarchive(team)}>Unarchive</Button>
              <Button variant="outline" size="sm" aria-label={`Delete ${team.name}`} disabled={busy !== null} onClick={() => void remove(team)}>Delete…</Button>
            </span>
          </li>
        ))}
      </ul>
    </details>
  );
}
