import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { BrandLogo, Button } from "@tokevo/ui";
import { fetchJsonWithAuth } from "@tokevo/session/api-client";
import { apiUrl } from "@/lib/api-origin";
import { ORG_FEATURE_BYOK, orgFeatureOn, useOrgFeatures, useOrgFeaturesStore } from "@/stores/org-features-store";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";
import { PlatformPermissions, useOrgPermission, usePlatformRbacStore } from "@/stores/platform-rbac-store";
import { ConnectStep } from "./connect-step";
import { ModelsStep, type CatalogModel } from "./models-step";
import { PeopleStep } from "./people-step";
import { ReceiptPanel } from "./receipt-panel";
import { TeamStep } from "./team-step";
import { isDemoModel } from "./setup-model";
import { useLatestRequest } from "./use-latest-request";

const CATALOG_REFRESH_MS = 15_000;

/**
 * Everything a team needs to start, on one page: a team, a model provider
 * with prices, one connected tool and the first invitations. Each part shows
 * only to someone who may do it, so an invited member sees just the tool.
 */
export function SetupPage() {
  const organizations = useOrganizationStore((s) => s.organizations);
  const activeId = useOrganizationStore((s) => s.activeOrganizationId);
  const workspaceOnly = useOrganizationStore((s) => s.workspaceOnly);
  const org = resolveActiveOrganization(organizations, activeId);
  const loadAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);
  const accessKnown = usePlatformRbacStore((s) => s.lastCheckedAt !== null);
  const accessError = usePlatformRbacStore((s) => s.lastError);
  useEffect(() => { void loadAccess(); }, [loadAccess]);

  if (accessError) {
    return <Frame><div role="alert" className="space-y-3 pt-10"><p>Your access could not be checked.</p><Button onClick={() => void loadAccess(true)}>Try again</Button></div></Frame>;
  }
  if (!org || !accessKnown) return <Frame><p role="status" className="pt-10 text-muted-foreground">Opening your setup…</p></Frame>;
  return <Setup key={org.id} organizationId={org.id} name={org.name} personal={org.is_personal === true} canCreateTeam={!workspaceOnly} />;
}

function Setup({ organizationId, name, personal, canCreateTeam }: { organizationId: number; name: string; personal: boolean; canCreateTeam: boolean }) {
  const navigate = useNavigate();
  // Model providers belong to the whole deployment: only a platform
  // administrator adds them, whatever their role in this organization.
  const canAddModels = usePlatformRbacStore((s) => s.scopedPermissions["platform:"]?.has(PlatformPermissions.AdminModels) ?? false);
  const canInvite = useOrgPermission(PlatformPermissions.OrgMembersInvite, organizationId) && !personal;
  const canLimit = useOrgPermission(PlatformPermissions.OrgUsageLimits, organizationId) && !personal;
  const managesKeys = useOrgPermission(PlatformPermissions.OrgProvidersManage, organizationId);
  const loadFeatures = useOrgFeaturesStore((s) => s.load);
  useEffect(() => { void loadFeatures(organizationId); }, [loadFeatures, organizationId]);
  const canBringKeys = orgFeatureOn(useOrgFeatures(organizationId).features, ORG_FEATURE_BYOK) && managesKeys;

  const [catalog, setCatalog] = useState<CatalogModel[] | null>(null);
  const [failed, setFailed] = useState(false);
  const alive = useRef(true);
  const loadCatalog = useCallback(
    () =>
      fetchJsonWithAuth<{ data?: CatalogModel[] | null }>(apiUrl("v1/models")).then(
        (answer) => {
          if (!alive.current) return;
          setCatalog(answer.data ?? []);
          setFailed(false);
        },
        () => {
          if (alive.current) setFailed(true);
        },
      ),
    [],
  );
  useEffect(() => {
    alive.current = true;
    void loadCatalog();
    return () => { alive.current = false; };
  }, [loadCatalog]);
  // Someone else may add the first model while this page is open.
  const waitingForModels = catalog !== null && catalog.length === 0 && !canAddModels;
  useEffect(() => {
    if (!waitingForModels) return;
    const timer = setInterval(() => void loadCatalog(), CATALOG_REFRESH_MS);
    return () => clearInterval(timer);
  }, [waitingForModels, loadCatalog]);

  const demoOnly = catalog !== null && catalog.length > 0 && catalog.every((model) => isDemoModel(model.id));
  const modelIds = (catalog ?? []).map((model) => model.id);
  const latest = useLatestRequest(modelIds.length > 0);
  const member = !personal && !canInvite && !canAddModels;

  return (
    <Frame>
      <div className="space-y-2 pb-8 pt-6">
        <h1 className="text-balance break-words text-3xl font-bold tracking-tight sm:text-4xl">{member ? `Welcome to ${name}` : "Get your team working"}</h1>
        <p className="max-w-prose text-base leading-relaxed text-muted-foreground">
          {member
            ? "Connect the tool you already use. It takes about a minute, and there is no key to copy."
            : canAddModels
              ? "Add one model provider, connect a tool, invite people. You can change all of it later."
              : "Connect a tool and invite people. You can change all of it later."}
        </p>
      </div>
      <div className="grid gap-x-14 gap-y-8 lg:grid-cols-[minmax(0,1fr)_minmax(0,22rem)]">
        <div className="min-w-0">
          {!member && (!personal || canCreateTeam) ? <TeamStep teamName={personal ? null : name} canCreate={canCreateTeam} /> : null}
          {failed && catalog === null ? (
            <div role="alert" className="space-y-3 border-t py-7 text-sm"><p>The model list could not be loaded.</p><Button variant="outline" onClick={() => void loadCatalog()}>Try again</Button></div>
          ) : (
            <ModelsStep catalog={demoOnly ? catalog : (catalog?.filter((model) => !isDemoModel(model.id)) ?? null)} demoOnly={demoOnly} canAdd={canAddModels} canBringKeys={canBringKeys} onSaved={loadCatalog} />
          )}
          <ConnectStep modelIds={modelIds} connected={latest.request !== null} organizationId={organizationId} />
          {canInvite ? <PeopleStep organizationId={organizationId} canLimit={canLimit} /> : null}
        </div>
        <aside className="space-y-4 lg:sticky lg:top-6 lg:self-start">
          <ReceiptPanel ready={modelIds.length > 0} name={personal ? "Your account" : name} latest={latest} />
          <Button size="lg" variant={latest.request ? "default" : "outline"} className="h-11 w-full" onClick={() => void navigate({ to: "/" })}>Open workspace</Button>
          <p className="text-sm leading-relaxed text-muted-foreground">You can come back to this page any time from Help, under Set up your team.</p>
        </aside>
      </div>
    </Frame>
  );
}

function Frame({ children }: { children: React.ReactNode }) {
  return (
    <div className="min-h-svh bg-background px-4 pb-16 text-foreground sm:px-8">
      <header className="mx-auto flex h-16 max-w-6xl items-center justify-between gap-4">
        <Link to="/" aria-label="Tokevo home"><BrandLogo wordmark="Tokevo" size="lg" /></Link>
        <Link to="/" className="py-3 text-sm underline-offset-4 hover:underline">Skip and set up later</Link>
      </header>
      <main className="mx-auto max-w-6xl">{children}</main>
    </div>
  );
}
