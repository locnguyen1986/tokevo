import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useLocation, useRouter } from "@tanstack/react-router";
import { KeyRound, LogOut, Plug, UserCircle, Plus, SlidersHorizontal } from "lucide-react";
import {
  BrandLogo,
  CommandPalette,
  CommandPaletteTrigger,
  WorkspaceAccountMenu,
  WorkspaceShell,
  type CommandPaletteItem,
  type WorkspaceNavGroup,
} from "@tokevo/ui";

import { OrganizationSwitcher } from "@/components/sidebar/organization-switcher";
import { SidebarAccessLoader } from "@/components/sidebar/sidebar-access-loader";
import { useBillingEnabled } from "@tokevo/session/deployment-store";
import { ACCOUNT_APPLICATIONS_HREF, ACCOUNT_HREF, API_KEYS_HREF, breadcrumbsFor, visibleAccountSections, isNavActive, visibleSections } from "@/components/workspace/nav-model";
import { useAuth } from "@/stores/auth-store";
import { useOrgFeatures, useOrgFeaturesStore } from "@/stores/org-features-store";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";
import {
  PlatformPermissions,
  usePlatformRbacStore,
} from "@/stores/platform-rbac-store";

export function AppShell({
  children,
  contentWidth,
}: {
  children: ReactNode;
  contentWidth?: "default" | "wide" | "full";
}) {
  const router = useRouter();
  const { pathname, search } = useLocation();
  const [paletteOpen, setPaletteOpen] = useState(false);

  const user = useAuth((s) => s.user);
  const logout = useAuth((s) => s.logout);
  const scopedPermissions = usePlatformRbacStore((s) => s.scopedPermissions);
  const organizations = useOrganizationStore((s) => s.organizations);
  const activeOrganizationId = useOrganizationStore((s) => s.activeOrganizationId);
  const activeOrg = resolveActiveOrganization(organizations, activeOrganizationId);
  const permissions = useMemo(() => scopedPermissions[`org:${activeOrg?.id}`] ?? new Set<string>(), [scopedPermissions, activeOrg?.id]);
  const orgFeatures = useOrgFeatures(activeOrg?.id);
  const loadOrgFeatures = useOrgFeaturesStore((st) => st.load);
  useEffect(() => {
    if (user && activeOrg?.id) void loadOrgFeatures(activeOrg.id);
  }, [user, activeOrg?.id, loadOrgFeatures]);
  const billingEnabled = useBillingEnabled();
  const sections = useMemo(() => visibleSections({ permissions, features: orgFeatures.features, billingEnabled }), [permissions, orgFeatures.features, billingEnabled]);
  const externalHrefs = useMemo(
    () => new Set(sections.flatMap((section) => section.items.filter((item) => item.external).map((item) => item.href))),
    [sections],
  );

  const nav: WorkspaceNavGroup[] = useMemo(
    () =>
      sections.map((section) => ({
        id: section.id,
        label: section.label,
        items: section.items.map((item) => {
          const Icon = item.icon;
          const href = item.search
            ? `${item.href}?${new URLSearchParams(item.search).toString()}`
            : item.href;
          return {
            id: item.id,
            title: item.title,
            href,
            icon: <Icon />,
            active: isNavActive(pathname, item.href, item.search, search, item.aliases),
          };
        }),
      })),
    [sections, pathname, search],
  );

  const paletteItems: CommandPaletteItem[] = useMemo(() => {
    const pages: CommandPaletteItem[] = sections.flatMap((section) =>
      section.items.map((item) => {
        const Icon = item.icon;
        return {
          id: item.id,
          group: section.label,
          title: item.title,
          hint: item.hint,
          icon: <Icon />,
          keywords: item.keywords,
          onSelect: item.external
            ? () => void window.open(item.href, "_blank", "noopener,noreferrer")
            : () => void router.navigate({ to: item.href, search: item.search }),
        };
      }),
    );
    const account: CommandPaletteItem[] = visibleAccountSections(orgFeatures.features).map((section) => {
      const Icon = section.icon;
      return {
        id: `account-${section.id}`,
        group: "Account",
        title: section.title,
        hint: section.hint,
        icon: <Icon />,
        keywords: [section.id, "account", "settings"],
        onSelect: () => void router.navigate({ to: section.href }),
      };
    });
    return [
      { id: "create-organization", group: "Create", title: "Create organization", icon: <Plus />, onSelect: () => void router.navigate({ to: "/organizations/create" }) },
      { id: "create-key", group: "Create", title: "Create API key", onSelect: () => void router.navigate({ to: API_KEYS_HREF, hash: "create-key" }) },
      ...(permissions.has(PlatformPermissions.OrgAdmin) ? [
        { id: "create-team", group: "Create", title: "Create team", onSelect: () => void router.navigate({ to: "/people/teams", search: { new: 1 } }) },
        { id: "create-invitation", group: "Create", title: "Create invitation", onSelect: () => void router.navigate({ to: "/people/members", search: { invite: 1 } }) },
      ] : []),
      ...(permissions.has(PlatformPermissions.OrgUsageLimits) ? [
        { id: "set-budget", group: "Create", title: "Set budget", onSelect: () => void router.navigate({ to: "/admin/organization/limits", hash: "set-budget" }) },
      ] : []),
      ...pages,
      ...account,
      {
        id: "logout",
        group: "Account",
        title: "Log out",
        icon: <LogOut />,
        onSelect: () => void logout().then(() => router.navigate({ to: "/" })),
      },
    ];
  }, [sections, router, logout, permissions, orgFeatures.features]);

  const breadcrumbs = useMemo(
    () => breadcrumbsFor(pathname, activeOrg?.name, sections, search),
    [pathname, activeOrg?.name, sections, search],
  );

  return (
    <>
      <WorkspaceShell
        nav={nav}
        contentWidth={contentWidth}
        renderLink={({ href, children: linkChildren, className, onClick }) => {
          if (externalHrefs.has(href)) {
            return (
              <a href={href} target="_blank" rel="noopener noreferrer" className={className} onClick={onClick}>
                {linkChildren}
              </a>
            );
          }
          const [path, qs] = href.split("?");
          const linkSearch = qs ? Object.fromEntries(new URLSearchParams(qs)) : undefined;
          return (
            <Link to={path} search={linkSearch} className={className} onClick={onClick}>
              {linkChildren}
            </Link>
          );
        }}
        brand={<BrandLogo wordmark="Tokevo" />}
        brandCollapsed={<BrandLogo wordmark={null} />}
        header={
          user ? (
            <>
              <OrganizationSwitcher />
              <SidebarAccessLoader />
            </>
          ) : (
            <SidebarAccessLoader />
          )
        }
        footer={
          user ? <AccountMenu /> : null
        }
        breadcrumbs={breadcrumbs}
        navbarEnd={
          <CommandPaletteTrigger onClick={() => setPaletteOpen(true)} />
        }
      >
        {children}
      </WorkspaceShell>
      <CommandPalette items={paletteItems} open={paletteOpen} onOpenChange={setPaletteOpen} />
    </>
  );
}

function AccountMenu() {
  const router = useRouter();
  const { pathname } = useLocation();
  const user = useAuth((s) => s.user);
  const logout = useAuth((s) => s.logout);
  if (!user) return null;

  return (
    <WorkspaceAccountMenu
      name={user.name || user.email || "Account"}
      email={user.email}
      avatarUrl={user.avatar}
      active={pathname === ACCOUNT_HREF || pathname.startsWith(`${ACCOUNT_HREF}/`)}
      items={[
        { id: "profile", label: "Profile", icon: <UserCircle />, onSelect: () => void router.navigate({ to: ACCOUNT_HREF }) },
        { id: "api-keys", label: "API keys", icon: <KeyRound />, onSelect: () => void router.navigate({ to: API_KEYS_HREF }) },
        { id: "preferences", label: "Preferences", icon: <SlidersHorizontal />, onSelect: () => void router.navigate({ to: "/account/preferences" }) },
        { id: "applications", label: "Connected applications", icon: <Plug />, onSelect: () => void router.navigate({ to: ACCOUNT_APPLICATIONS_HREF }) },
      ]}
      onLogout={() => void logout().then(() => router.navigate({ to: "/" }))}
    />
  );
}
