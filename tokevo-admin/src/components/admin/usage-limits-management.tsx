import { platformUsageLimitService } from "@/services/usage-limits-service";
import { UsageLimitsWorkspace } from "./usage-limits/usage-limits-workspace";
import { loadPlatformScopeTargets } from "./usage-limits/shared";

export function UsageLimitsManagement() {
  return (
    <UsageLimitsWorkspace
      title="Usage Limits"
      description="Five-hour windows across platform, org, and user scopes — child limits are clamped by their parents"
      service={platformUsageLimitService}
      loadScopeTargets={loadPlatformScopeTargets}
    />
  );
}
