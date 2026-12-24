import { useEffect, useState } from "react";
import { ArrowRight, Loader2 } from "lucide-react";
import { Button, SectionCard, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@tokevo/ui";
import { modelRouterService, type ModelRouterSuggestion, type ModelRouterSuggestions } from "@/services/model-router-service";

const PLATFORM = "platform";

export function PolicySuggestions({
  organizations,
  onReview,
}: {
  organizations: { id: number; name: string }[];
  onReview: (organizationId: number | undefined, suggestion: ModelRouterSuggestion) => void;
}) {
  const [scope, setScope] = useState(PLATFORM);
  const [loaded, setLoaded] = useState<{ scope: string; result?: ModelRouterSuggestions } | null>(null);
  const organizationId = scope === PLATFORM ? undefined : Number(scope);

  useEffect(() => {
    let active = true;
    modelRouterService.suggestions(organizationId).then(
      (result) => active && setLoaded({ scope, result }),
      () => active && setLoaded({ scope }),
    );
    return () => {
      active = false;
    };
  }, [scope, organizationId]);

  const current = loaded?.scope === scope ? loaded : null;
  const result = current?.result;
  return (
    <SectionCard
      data-testid="policy-suggestions"
      title="Suggestions"
      description="Changes that saved evaluations and routed traffic support. Nothing changes until you review one and save the policy."
      actions={
        organizations.length > 0 ? (
          <Select value={scope} onValueChange={setScope}>
            <SelectTrigger className="h-8 w-56 text-sm" aria-label="Policy">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={PLATFORM}>Platform default</SelectItem>
              {organizations.map((o) => (
                <SelectItem key={o.id} value={String(o.id)}>
                  {o.name || `Organization ${o.id}`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : undefined
      }
    >
      {!current && <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />}
      {current && !result && <p className="text-sm text-muted-foreground">Suggestions could not be loaded.</p>}
      {result && (
        <div className="space-y-3">
          {result.data.map((suggestion) => (
            <div key={suggestion.id} className="flex items-start gap-4 rounded-md border p-3">
              <div className="min-w-0 flex-1 space-y-1 text-sm">
                <p className="font-medium">{suggestion.summary}</p>
                {suggestion.evidence.map((line) => (
                  <p key={line}>{line}</p>
                ))}
                {suggestion.caution && <p className="text-xs text-muted-foreground">{suggestion.caution}</p>}
              </div>
              <Button size="sm" variant="outline" onClick={() => onReview(organizationId, suggestion)}>
                Review
                <ArrowRight className="ml-2 h-4 w-4" />
              </Button>
            </div>
          ))}
          <p className="text-xs text-muted-foreground">
            {result.data.length === 0 && "No change is supported by enough evidence yet. "}
            Read {result.requests.toLocaleString()} routed requests since {new Date(result.since).toLocaleDateString()} and{" "}
            {result.evaluations} saved evaluations.
          </p>
        </div>
      )}
    </SectionCard>
  );
}
