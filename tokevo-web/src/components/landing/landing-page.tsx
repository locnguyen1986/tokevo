import { LandingShowcaseSection } from "./landing-showcase-section";
import { LandingLoginSection } from "./landing-login-section";
import { LandingFooter } from "./landing-footer";

export function LandingPage() {
  return (
    <div className="min-h-[100dvh] flex flex-col gap-5 p-5 bg-[#fef9f7] font-arbiter">
      {/* Image fills its half full-bleed; the copy column caps its own content
          width so it stays centered instead of stretching on wide screens. */}
      <section className="flex flex-col md:flex-row gap-5 md:gap-[10px] items-stretch flex-1 min-h-0">
        <LandingShowcaseSection className="order-2 md:order-1" />
        <LandingLoginSection className="order-1 md:order-2" />
      </section>
      <LandingFooter />
    </div>
  );
}
