import type { ReactNode } from "react";
import { Loader2, RefreshCw } from "lucide-react";
import { Button } from "@tokevo/ui";

import { useModelsAccess } from "./use-models-access";

export function CatalogAccessGate({ children }: { children: ReactNode }) {
  const { access, error, retry } = useModelsAccess();

  if (access === "error") {
    return (
      <div className="space-y-2 text-sm text-muted-foreground">
        <p>Could not check your model management access: {error}</p>
        <Button variant="outline" size="sm" onClick={retry}>
          <RefreshCw className="mr-2 h-4 w-4" />
          Retry
        </Button>
      </div>
    );
  }
  if (access === "loading") {
    return (
      <div className="flex items-center justify-center py-12" aria-label="Loading permissions">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    );
  }
  if (access === "denied") {
    return <p className="text-sm text-muted-foreground">The model management permission is required.</p>;
  }
  return <>{children}</>;
}
