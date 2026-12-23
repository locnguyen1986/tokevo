import { useEffect, useState } from "react";
import type { UsageLimitScopedService } from "@/services/usage-limits-service";
import { parseOptionalInteger } from "./shared";

// Resolves the merged (min-wins) limits that already apply to a prospective
// policy target. This is what makes the hierarchy visible while editing.

export function useEffectiveLimits(
  service: UsageLimitScopedService,
  scopeKind: UsageLimitScopeKind,
  scopeId: string,
  excludePolicyId?: number,
): {
  result: EffectiveLimitsResult | null;
  isLoading: boolean;
  error: boolean;
} {
  const [result, setResult] = useState<EffectiveLimitsResult | null>(null);
  const [error, setError] = useState(false);
  const [isLoading, setIsLoading] = useState(false);
  const numericScopeId =
    scopeKind === "platform" ? undefined : parseOptionalInteger(scopeId);

  useEffect(() => {
    let cancelled = false;

    async function loadEffective() {
      if (scopeKind !== "platform" && !numericScopeId) {
        setResult(null);
        setError(false);
        setIsLoading(false);
        return;
      }
      setIsLoading(true);
      setResult(null);
      setError(false);
      try {
        const data = await service.getEffective(
          scopeKind,
          numericScopeId,
          excludePolicyId,
        );
        if (!cancelled) setResult(data);
      } catch {
        if (!cancelled) {
          setResult(null);
          setError(true);
        }
      } finally {
        if (!cancelled) setIsLoading(false);
      }
    }

    loadEffective();
    return () => {
      cancelled = true;
    };
  }, [service, scopeKind, numericScopeId, excludePolicyId]);

  return { result, isLoading, error };
}
