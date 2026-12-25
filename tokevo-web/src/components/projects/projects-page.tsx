import { useState } from "react";
import { PageHeader } from "@tokevo/ui";
import { ErrorBanner } from "@tokevo/analytics";

import { useReportsAccess } from "@/components/admin/usage-reports-access";
import { PeriodBar, periodWindow, readPeriod } from "@/components/people/period-bar";
import { useAuth } from "@/stores/auth-store";
import { MemberProjects } from "./member-projects";
import { ProjectsAdmin } from "./projects-admin";
import { ProjectsTabs } from "./project-parts";

export function ProjectsPage() {
  const userId = useAuth((s) => s.user?.id);
  const access = useReportsAccess();
  const [period, setPeriod] = useState(() => readPeriod({ range: "30d" }));
  const window = periodWindow(period);
  const scope = `${userId}:${access.orgId}`;

  return (
    <div className="min-w-0 space-y-6">
      <PageHeader
        as="h1"
        title="Projects"
        description={access.isAdmin ? "What each repository, application or API key costs, under a name you choose." : "The projects you worked on, what they cost and your own part of it."}
      />
      {access.isAdmin ? <ProjectsTabs active="projects" /> : null}
      {access.rbacError ? <ErrorBanner message="Could not load your permissions." onRetry={access.retryRbac} /> : null}
      <PeriodBar period={period} onChange={setPeriod} />
      {!access.ready || !access.orgId ? (
        access.rbacError ? null : <p role="status" className="text-sm text-muted-foreground">Checking access…</p>
      ) : access.isAdmin ? (
        <ProjectsAdmin key={scope} orgId={access.orgId} window={window} />
      ) : (
        <MemberProjects key={scope} orgId={access.orgId} window={window} />
      )}
    </div>
  );
}
