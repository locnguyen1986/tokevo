import { useEffect, useState } from "react";
import { parseOptionalInteger } from "./format";
import type { EffectiveLimitGroup, EffectiveLimitsResult, UsageLimitScopeKind } from "./types";

export interface EffectiveLimitsReader {
  getEffective(
    scopeKind: UsageLimitScopeKind,
    scopeId?: number,
    excludePolicyId?: number,
  ): Promise<EffectiveLimitsResult>;
}

export function useEffectiveLimits(
  service: EffectiveLimitsReader,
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

export function matchEffectiveGroup(
  result: EffectiveLimitsResult | null,
  provider: string,
  model: string,
  source: string,
): EffectiveLimitGroup | null {
  if (!result?.groups.length) return null;
  const norm = (v: string | null | undefined) => (v ?? "").trim().toLowerCase();
  const formProvider = norm(provider);
  const formModel = norm(model);
  const formSource = source === "any" ? "" : norm(source);
  const exact = result.groups.find(
    (group) =>
      norm(group.provider) === formProvider &&
      norm(group.model) === formModel &&
      norm(group.source) === formSource,
  );
  if (exact) return exact;
  const unfiltered = result.groups.find(
    (group) => !group.provider && !group.model && !group.source,
  );
  return unfiltered ?? result.groups[0];
}
