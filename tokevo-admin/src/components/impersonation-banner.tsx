import { AlertTriangle, X } from "lucide-react";
import { Button } from "@tokevo/ui";

import { useAuth } from "@/stores/auth-store";

export function ImpersonationBanner() {
  const isImpersonating = useAuth((s) => s.isImpersonating);
  const user = useAuth((s) => s.user);
  const stopImpersonation = useAuth((s) => s.stopImpersonation);

  if (!isImpersonating) return null;

  return (
    <div
      role="status"
      className="sticky top-0 z-[100] flex items-center justify-between gap-3 border-b border-warning/40 bg-warning/15 px-4 py-2 text-sm"
    >
      <div className="flex items-center gap-2 font-medium">
        <AlertTriangle className="size-4 shrink-0 text-warning" />
        <span>
          Acting as <strong>{user?.email ?? user?.name ?? user?.id}</strong> — recorded in the audit log
        </span>
      </div>
      <Button variant="outline" size="xs" onClick={stopImpersonation} className="gap-1.5">
        <X />
        Stop impersonating
      </Button>
    </div>
  );
}
