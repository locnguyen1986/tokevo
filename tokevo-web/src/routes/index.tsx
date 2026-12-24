import { createFileRoute } from "@tanstack/react-router";
import { useSyncExternalStore } from "react";
import { useAuth } from "@/stores/auth-store";
import { AppShell } from "@/components/workspace/app-shell";
import { CustomerHome } from "@/components/workspace/customer-home";
import { LandingPage } from "@/components/landing";

function HomePage() {
  const isAuthenticated = useAuth((s) => s.isAuthenticated);
  const isHydrated = useSyncExternalStore(
    useAuth.persist.onFinishHydration,
    () => useAuth.persist.hasHydrated(),
  );

  if (!isHydrated) {
    return null;
  }

  if (isAuthenticated) {
    return (
      <AppShell>
        <CustomerHome />
      </AppShell>
    );
  }

  return <LandingPage />;
}

export const Route = createFileRoute("/")({ component: HomePage });
