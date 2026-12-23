import { useEffect, useState } from "react";
import { Loader2, Trash2 } from "lucide-react";
import { Badge } from "@tokevo/ui";
import { Button } from "@tokevo/ui";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@tokevo/ui";
import { toast } from "@tokevo/ui";
import {
  rbacService,
  type RBACScopeRoleGrant,
  type ScopeKind,
} from "@/services/rbac-service";
import { SCOPE_LABEL } from "./rbac-helpers";

interface ScopeRoleGrantsPanelProps {
  scopeKind: ScopeKind;
  scopeID: number | null;
  scopeLabel?: string;
  title?: string;
  description?: string;
}

// The roles attached to a whole organization or to the platform: every member
// has their permissions. Attached roles can be detached; the server refuses new
// ones. Pass scopeID=null for the platform.
export function ScopeRoleGrantsPanel({
  scopeKind,
  scopeID,
  scopeLabel,
  title,
  description,
}: ScopeRoleGrantsPanelProps) {
  const [grants, setGrants] = useState<RBACScopeRoleGrant[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [pendingDetach, setPendingDetach] = useState<RBACScopeRoleGrant | null>(null);
  const [detaching, setDetaching] = useState(false);

  const heading =
    title ??
    `Roles attached to ${scopeLabel ?? SCOPE_LABEL[scopeKind]}${
      scopeID != null ? ` #${scopeID}` : ""
    }`;

  async function reload() {
    setLoading(true);
    setError(null);
    try {
      const data = await rbacService.listScopeRoleGrants(scopeKind, scopeID);
      setGrants(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load grants");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void reload();
  }, [scopeKind, scopeID]);

  async function confirmDetach() {
    if (!pendingDetach) return;
    const grant = pendingDetach;
    setDetaching(true);
    try {
      await rbacService.detachScopeRole(grant.ID, scopeKind, scopeID ?? undefined);
      toast.success(`Detached ${grant.RoleName}`);
      setPendingDetach(null);
      await reload();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to detach");
    } finally {
      setDetaching(false);
    }
  }

  return (
    <div className="rounded-md border bg-card">
      <div className="flex items-center justify-between gap-3 border-b px-4 py-3">
        <div>
          <h3 className="text-sm font-semibold">{heading}</h3>
          {description && (
            <p className="text-xs text-muted-foreground">{description}</p>
          )}
        </div>
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-8">
          <Loader2 className="size-5 animate-spin text-muted-foreground" />
        </div>
      ) : error ? (
        <div className="px-4 py-3 text-sm text-destructive">{error}</div>
      ) : grants.length === 0 ? (
        <div className="px-4 py-6 text-sm text-muted-foreground">
          No roles attached. Everyone in this {SCOPE_LABEL[scopeKind].toLowerCase()}{" "}
          gets only the permissions of their direct individual assignments.
          <p className="mt-2">
            Roles can no longer be attached to a whole organization or to the
            platform. Assign a role to each person instead.
          </p>
        </div>
      ) : (
        <ul className="divide-y">
          {grants.map((g) => (
            <li
              key={g.ID}
              className="flex items-center justify-between gap-3 px-4 py-3"
            >
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className="text-sm font-medium">{g.RoleName}</span>
                  <Badge variant="outline" className="text-[10px]">
                    {SCOPE_LABEL[g.ScopeKind]}
                  </Badge>
                </div>
                <div className="mt-0.5 text-xs text-muted-foreground">
                  Attached {new Date(g.GrantedAt).toLocaleDateString()}{" "}
                  {g.Reason ? `· ${g.Reason}` : ""}
                </div>
              </div>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setPendingDetach(g)}
                title="Detach role"
              >
                <Trash2 className="size-4 text-destructive" />
              </Button>
            </li>
          ))}
        </ul>
      )}

      <Dialog
        open={pendingDetach !== null}
        onOpenChange={(o) => {
          if (!detaching && !o) setPendingDetach(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Detach role?</DialogTitle>
            <DialogDescription>
              {pendingDetach
                ? `Remove "${pendingDetach.RoleName}" from ${
                    scopeLabel ?? SCOPE_LABEL[scopeKind]
                  }. Members of this entity lose the inherited permissions on their next request.`
                : ""}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setPendingDetach(null)}
              disabled={detaching}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={confirmDetach}
              disabled={detaching}
            >
              {detaching ? (
                <>
                  <Loader2 className="mr-1 size-4 animate-spin" />
                  Detaching…
                </>
              ) : (
                "Detach"
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
