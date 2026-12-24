import { ToggleGroup, ToggleGroupItem } from "@tokevo/ui";
import { type DetailMode, useUIPreferences } from "@/stores/ui-preferences-store";

export function DetailModeToggle({ className }: { className?: string }) {
  const mode = useUIPreferences((s) => s.detailMode);
  const setMode = useUIPreferences((s) => s.setDetailMode);
  return (
    <ToggleGroup
      type="single"
      variant="segmented"
      size="sm"
      value={mode}
      onValueChange={(value) => {
        if (value) setMode(value as DetailMode);
      }}
      aria-label="Detail level"
      className={className}
      data-testid="detail-mode"
    >
      <ToggleGroupItem value="simple" aria-label="Simple detail">Simple</ToggleGroupItem>
      <ToggleGroupItem value="advanced" aria-label="Advanced detail">Advanced</ToggleGroupItem>
    </ToggleGroup>
  );
}
