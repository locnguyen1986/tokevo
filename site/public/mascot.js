import { TokPlayer, DANCE_SECONDS, HAPPY_SECONDS } from "./tok.js";

const byId = (id) => document.getElementById(id);
const wait = (seconds) => new Promise((done) => setTimeout(done, seconds * 1000));
const onSight = (el, run, once = true) => {
  const seen = new IntersectionObserver(([e]) => {
    if (!e.isIntersecting) return;
    if (once) seen.disconnect();
    run();
  }, { threshold: 0.6 });
  seen.observe(el);
};

const logo = byId("logo-tok");
if (logo) {
  const path = logo.querySelector("path");
  logo.setAttribute("transform", "matrix(.05098 0 0 .05098 -3.671 -1.333)");
  const tok = new TokPlayer(path, [], { body: false, bold: 1.2 });
  logo.closest("a").addEventListener("pointerenter", () => tok.play("happy", 1));
}

const slip = byId("receipt-tok");
if (slip) {
  const face = () => {
    const blocked = document.querySelector("[data-r]:not([hidden]) .res").classList.contains("bad");
    slip.player.set(blocked ? "stopped" : "idle");
    if (!blocked) slip.player.play("happy", HAPPY_SECONDS);
  };
  for (const id of ["prev", "next"]) byId(id).addEventListener("click", () => setTimeout(face));
}

const budget = byId("budget-tok");
if (budget) {
  onSight(budget, async () => {
    for (const x of [-0.3, 0.1]) {
      budget.player.look({ x, y: 1 });
      await wait(1.1);
    }
    budget.player.look({ x: -0.6, y: 0.7 });
    budget.player.play("stopped", 1.8);
    await wait(1.8);
    budget.player.look(null);
    budget.player.set("idle");
  });
}

const crew = byId("crew");
if (crew) {
  const dancers = [...crew.children];
  const dance = () => { for (const d of dancers) d.player.play("dancing", DANCE_SECONDS); };
  onSight(crew, dance);
  crew.addEventListener("click", dance);
  byId("copy").addEventListener("click", () => {
    dancers.forEach((d, i) => setTimeout(() => d.player.play("happy", HAPPY_SECONDS), i * 90));
  });
}

const lost = byId("lost");
if (lost) {
  let sleep;
  lost.addEventListener("pointerenter", () => {
    clearTimeout(sleep);
    lost.setAttribute("state", "idle");
  });
  lost.addEventListener("pointerleave", () => { sleep = setTimeout(() => lost.setAttribute("state", "asleep"), 2500); });
}
