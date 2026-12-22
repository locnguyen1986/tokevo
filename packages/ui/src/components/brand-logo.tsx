import type * as React from "react";

import { cn } from "../lib/utils";

/**
 * `BrandLogo` is the one lockup every Tokevo surface shares: the Tokevo
 * wordmark. It is a design-system primitive so the customer app and the admin
 * console render the same brand from the same code.
 *
 * The wordmark is inlined as SVG and painted with `currentColor`, so it follows
 * the surrounding text colour: a dark sidebar, a hard-coded light card and the
 * docs site all read correctly without shipping per-theme assets.
 *
 * - `wordmark` — pass `null` to collapse to the "T" glyph alone (collapsed
 *   sidebars). Any other value renders the full wordmark; a string value is
 *   also used as the accessible label.
 * - `product` — a quiet secondary label ("Admin", "Console") rendered after the
 *   wordmark, for surfaces that must say which product they are.
 */
interface BrandLogoProps
  extends Omit<React.ComponentProps<"span">, "children"> {
  wordmark?: React.ReactNode | null;
  product?: React.ReactNode;
  /** Height of the wordmark. */
  size?: "sm" | "md" | "lg";
}

const MARK_SIZE: Record<NonNullable<BrandLogoProps["size"]>, string> = {
  sm: "h-4",
  md: "h-[18px]",
  lg: "h-6",
};

/** Glyph paths of the Tokevo wordmark, left to right. */
const WORDMARK_PATHS = [
  "M2.44 8.66H0V5.88H2.65L3.93 1.76H6.51V5.88H12.14V8.66H6.51V16.41Q6.51 17.7 6.75 18.15Q6.99 18.59 7.53 18.85Q8.07 19.1 9.05 19.1Q10.87 19.1 12.78 18.71V21.43Q10.71 21.77 9.84 21.83Q8.98 21.9 8.05 21.9Q6.19 21.9 4.94 21.39Q3.69 20.89 3.05 19.81Q2.41 18.74 2.41 16.79Z",
  "M29.67 13.78Q29.67 17.71 27.68 19.86Q25.69 22 21.96 22Q18.36 22 16.37 19.86Q14.38 17.71 14.38 13.78Q14.38 9.86 16.36 7.72Q18.33 5.59 22.05 5.59Q29.67 5.59 29.67 13.78ZM25.37 13.78Q25.37 10.97 24.62 9.69Q23.88 8.41 22.11 8.41Q20.29 8.41 19.5 9.7Q18.7 10.99 18.7 13.78Q18.7 16.6 19.51 17.9Q20.32 19.19 21.92 19.19Q23.73 19.19 24.55 17.91Q25.37 16.63 25.37 13.78Z",
  "M41.38 21.71 37.15 14.54 35.38 15.77V21.71H31.27V0H35.38V12.43L41.03 5.88H45.44L39.89 12.05L45.87 21.71Z",
  "M55.16 22Q51.48 22 49.47 19.83Q47.47 17.66 47.47 13.72Q47.47 11.09 48.41 9.27Q49.36 7.46 51.1 6.52Q52.84 5.59 55.22 5.59Q58.69 5.59 60.6 7.9Q62.52 10.21 62.52 14.47V14.58H51.78Q51.78 16.73 52.74 17.99Q53.7 19.25 55.37 19.25Q56.45 19.25 57.28 18.79Q58.12 18.33 58.41 17.36L62.29 17.7Q61.48 19.76 59.61 20.88Q57.74 22 55.16 22ZM55.16 8.18Q53.66 8.18 52.76 9.19Q51.87 10.21 51.81 12.01H58.54Q58.44 10.25 57.54 9.22Q56.64 8.18 55.16 8.18Z",
  "M74.99 21.71H70.07L64.12 5.88H68.47L71.52 14.98Q71.74 15.71 72.56 18.64Q72.65 18.28 73.09 16.77Q73.54 15.26 76.82 5.88H81.12Z",
  "M98 13.78Q98 17.71 96.01 19.86Q94.03 22 90.3 22Q86.7 22 84.71 19.86Q82.72 17.71 82.72 13.78Q82.72 9.86 84.69 7.72Q86.67 5.59 90.38 5.59Q98 5.59 98 13.78ZM93.7 13.78Q93.7 10.97 92.96 9.69Q92.21 8.41 90.44 8.41Q88.63 8.41 87.83 9.7Q87.03 10.99 87.03 13.78Q87.03 16.6 87.85 17.9Q88.66 19.19 90.25 19.19Q92.07 19.19 92.88 17.91Q93.7 16.63 93.7 13.78Z",
] as const;

/** The full "Tokevo" wordmark, painted with `currentColor`. */
function TokevoWordmark({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg
      viewBox="0 0 98 22"
      fill="currentColor"
      aria-hidden="true"
      focusable="false"
      className={cn("w-auto shrink-0", className)}
      {...props}
    >
      {WORDMARK_PATHS.map((d) => (
        <path key={d.slice(0, 12)} d={d} />
      ))}
    </svg>
  );
}

/** The "T" glyph of the wordmark alone, for collapsed rails. */
function TokevoMark({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg
      viewBox="0 0 12.7846 22"
      fill="currentColor"
      aria-hidden="true"
      focusable="false"
      className={cn("w-auto shrink-0", className)}
      {...props}
    >
      <path d={WORDMARK_PATHS[0]} />
    </svg>
  );
}

function BrandLogo({
  wordmark = "Tokevo",
  product,
  size = "md",
  className,
  ...props
}: BrandLogoProps) {
  return (
    <span
      data-slot="brand-logo"
      role="img"
      aria-label={typeof wordmark === "string" ? wordmark : "Tokevo"}
      className={cn("inline-flex items-center gap-2 leading-none", className)}
      {...props}
    >
      {wordmark != null ? (
        <TokevoWordmark className={MARK_SIZE[size]} />
      ) : (
        <TokevoMark className={MARK_SIZE[size]} />
      )}
      {product != null && (
        <span className="text-eyebrow text-muted-foreground">{product}</span>
      )}
    </span>
  );
}

export { BrandLogo, type BrandLogoProps, TokevoMark, TokevoWordmark };
