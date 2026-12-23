import { platformUsageLimitService } from "@/services/usage-limits-service";
import { UsageLimitsWorkspace } from "./usage-limits/usage-limits-workspace";
import { loadPlatformScopeTargets } from "./usage-limits/shared";

// Usage limits of the whole platform (/usage-limits). An operator chooses the
// organization or user of a policy explicitly; the console has no active
// organization to start from.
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
