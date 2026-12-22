import { BrandLogo as SharedBrandLogo } from "@tokevo/ui";

/**
 * Thin adapter over the shared `@tokevo/ui` lockup for the customer app's
 * older call sites, which size the logo through `className` (a height) and
 * ask for the mark alone with `markOnly`. Colour is inherited, so each
 * surface decides: the CLI auth pages are hard-coded light cards and pass an
 * explicit text colour; the dark app root relies on the sidebar foreground.
 */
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
