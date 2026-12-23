import * as React from "react";

const MOBILE_BREAKPOINT = 768;

/**
 * useIsMobile — returns true when viewport width < 768px.
 *
 * Used by primitives that switch presentation between desktop and mobile
 * For primitives that change shape on small screens: Sidebar becomes a sheet
 * and CommandDialog does not open the keyboard. Consumers can also use it directly.
 */
export function useIsMobile(): boolean {
  const [isMobile, setIsMobile] = React.useState<boolean | undefined>(
    undefined,
  );

  React.useEffect(() => {
    const mql = window.matchMedia(`(max-width: ${MOBILE_BREAKPOINT - 1}px)`);
    const onChange = () => {
      setIsMobile(window.innerWidth < MOBILE_BREAKPOINT);
    };
    mql.addEventListener("change", onChange);
    setIsMobile(window.innerWidth < MOBILE_BREAKPOINT);
    return () => mql.removeEventListener("change", onChange);
  }, []);

  return !!isMobile;
}
