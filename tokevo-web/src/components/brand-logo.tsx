import { BrandLogo as SharedBrandLogo } from "@tokevo/ui";

export function BrandLogo({
  className = "h-[22px]",
  markOnly = false,
}: {
  className?: string;
  markOnly?: boolean;
}) {
  return (
    <SharedBrandLogo
      wordmark={markOnly ? null : "Tokevo"}
      className={`[&>svg]:h-full ${className}`}
    />
  );
}
