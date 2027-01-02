import { TokPlayer } from "./tok.js";

const flow = document.getElementById("flow");
const NS = "http://www.w3.org/2000/svg";
const jobs = [
  { from: 0, ask: "create the ledger tables", tokens: 41.3, cost: 0.42, saved: 0.18, work: "Payments ledger", did: ["Added tables that", "always balance"] },
  { from: 1, ask: "deploy, key AKIA4X7Q2M", hide: "AKIA4X7Q2M", tokens: 12.6, cost: 0.11, saved: 0.05, work: "Agent checkout", did: ["Put checkout on the", "test server"] },
  { from: 3, ask: "refund card 4111 1111", stop: true },
  { from: 2, ask: "retry failed webhooks", tokens: 8.4, cost: 0.06, saved: 0.03, work: "Agent checkout", did: ["Added retries with a", "growing delay"] },
  { from: 0, ask: "why charged twice?", tokens: 55.2, cost: 0.57, saved: 0.24, work: "Agent checkout", did: ["Fixed a retry that", "charged twice"] },
  { from: 1, ask: "count usage per hour", tokens: 46.8, cost: 0.48, saved: 0.21, work: "Usage-based billing", did: ["Added hourly totals", "for each customer"] },
];
const IN = 1500, SCAN = 1100, PASS = 350, OUT = 950, STOP = 1500, EVERY = 3700, WIDTH = 480;
const $ = (s) => flow.querySelector(s);
const all = (s) => [...flow.querySelectorAll(s)];
const make = (tag, cls, parent) => {
  const el = document.createElementNS(NS, tag);
  el.setAttribute("class", cls);
  parent.append(el);
  return el;
};
const set = (el, attrs) => { for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v); };
const ways = all(".in"), exits = all(".out"), lits = all(".lit"), layer = $(".moving"), ring = $(".ring"), scan = $(".scan"), state = $(".state"), pause = $("button");
const bars = [30, 44, 18, 52, 36, 24, 48, 12, 40, 33, 21, 46], trend = [2.1, 3.0, 4.4, 5.2, 6.9, 8.1, 9.6, 10.8, 12.1, 13.22];
const history = all(".log").map((l) => l.textContent);
let tokens = 1284.2, spent = 13.22, saved = 5.4;
const ease = (t) => t * t * (3 - 2 * t), unit = (t) => Math.max(0, Math.min(1, t));

const pill = (job) => {
  const g = make("g", "ask", layer), rect = make("rect", "pill", g), text = make("text", "ptx", g);
  set(text, { "text-anchor": "middle", y: 4.5 });
  const p = { g, text };
  p.write = (parts) => {
    text.replaceChildren();
    for (const [words, cls] of parts) make("tspan", cls, text).textContent = words;
    p.w = text.getComputedTextLength() + 24;
    set(rect, { x: -p.w / 2, y: -14, width: p.w, height: 28, rx: 14 });
  };
  p.write([[job.ask, ""]]);
  return p;
};
const put = (p, x, y, opacity, scale = 1) => {
  p.x = Math.max(p.w / 2, Math.min(WIDTH - p.w / 2, x));
  p.y = y;
  p.g.setAttribute("transform", `translate(${p.x} ${y}) scale(${scale})`);
  p.g.setAttribute("opacity", opacity);
};
const draw = () => {
  $("#u-num").textContent = `${Math.round(tokens).toLocaleString("en-US")}K tokens`;
  $("#t-num").textContent = `$${spent.toFixed(2)} today`;
  $("#t-sub").textContent = `Caching saved $${saved.toFixed(2)}`;
  all(".bar").forEach((b, i) => { const h = 4 + bars[i] * 0.42; set(b, { height: h, y: 378 - h }); });
  const low = trend[0], high = trend.at(-1);
  const at = trend.map((v, i) => [16 + 250 + i * 21, 376 - (22 * (v - low)) / (high - low)]);
  $(".trend").setAttribute("d", `M${at.map((p) => p.join(" ")).join("L")}`);
  set($(".tip"), { cx: at.at(-1)[0], cy: at.at(-1)[1] });
  all(".log").forEach((l, i) => (l.textContent = history[i]));
};
const land = (job) => {
  tokens += job.tokens; spent += job.cost; saved += job.saved;
  bars.push(job.tokens); bars.shift();
  trend.push(spent); trend.shift();
  history.unshift(job.hide ? job.ask.replace(job.hide, "[masked]") : job.ask); history.pop();
  $("#i-work").textContent = job.work;
  all(".did").forEach((d, i) => (d.textContent = job.did[i]));
  draw();
};
const mascot = new TokPlayer($("#flow-tok"), Array.from({ length: 6 }, () => make("rect", "tok-bit", $("#flow-bits"))));
const eyes = { x: 131, y: 167 };
const watch = (x, y) => {
  const d = Math.max(60, Math.hypot(x - eyes.x, y - eyes.y));
  mascot.look({ x: (x - eyes.x) / d, y: (y - eyes.y) / d });
};
const say = (text, cls) => { state.textContent = text; state.setAttribute("class", `state ${cls}`); };

let clock = 0, last = 0, next = 0, turn = 0, live = [], pulse = -9999, landed = -9999;
const move = (m) => {
  const { job, ask } = m, t = clock - m.born, way = ways[job.from];
  if (t < IN) {
    const at = way.getPointAtLength(way.getTotalLength() * ease(t / IN));
    watch(at.x, at.y);
    return put(ask, at.x, at.y, unit(t / 250));
  }
  const s = t - IN;
  if (s < SCAN) {
    if (!m.checking) { m.checking = true; say("Checking", ""); mascot.set("reading"); }
    const k = unit(s / (SCAN * 0.6)), x = ask.x - ask.w / 2 + ask.w * k;
    set(scan, { x1: x, x2: x, y1: ask.y - 20, y2: ask.y + 20 });
    scan.style.opacity = k < 1 ? "1" : "0";
    if (k >= 1 && !m.judged) {
      m.judged = true;
      if (job.stop) { say("Blocked", "stop"); mascot.set("stopped"); ask.g.setAttribute("class", "ask stop"); ask.write([["card number, blocked", ""]]); }
      else if (job.hide) { say("1 key masked", "mask"); mascot.set("idle"); watch(ask.x + 60, ask.y); const [a, b] = job.ask.split(job.hide); ask.write([[a, ""], ["[masked]", "hid"], [b, ""]]); }
      else { say("Clear", ""); mascot.set("idle"); mascot.play("happy", 1.5); }
      put(ask, 240, ask.y, 1);
    }
    return;
  }
  if (job.stop) {
    const u = s - SCAN;
    put(ask, 240, ask.y, 1 - unit((u - 700) / 500));
    if (u >= STOP) { ask.g.remove(); m.done = true; say("On", ""); mascot.set("idle"); mascot.look(null); }
    return;
  }
  const u = s - SCAN;
  if (u < PASS) { m.y ??= ask.y; return put(ask, 240, m.y + 30 * ease(u / PASS), 1 - unit((u - PASS * 0.5) / (PASS * 0.5)), 1 - 0.35 * (u / PASS)); }
  if (!m.dots) { ask.g.remove(); pulse = clock; m.dots = exits.map(() => { const c = make("circle", "dot", layer); c.setAttribute("r", 5); return c; }); }
  const k = unit((u - PASS) / OUT);
  m.dots.forEach((d, i) => { const at = exits[i].getPointAtLength(exits[i].getTotalLength() * ease(k)); set(d, { cx: at.x, cy: at.y }); if (i === 1) watch(at.x, at.y); });
  if (k >= 1) { m.dots.forEach((d) => d.remove()); m.done = true; landed = clock; land(job); say("On", ""); mascot.look(null); }
};
const step = (now) => {
  const dt = Math.min(now - last, 60);
  last = now;
  if (!paused && seen && !document.hidden) {
    clock += dt;
    if (clock >= next) {
      const job = jobs[turn++ % jobs.length];
      live.push({ job, born: clock, ask: pill(job) });
      next = clock + EVERY;
    }
    live.forEach(move);
    live = live.filter((m) => !m.done);
    const p = unit((clock - pulse) / 700);
    ring.style.opacity = String(1 - p);
    ring.setAttribute("transform", `translate(240 190) scale(${1 + 0.07 * p} ${1 + 0.38 * p})`);
    const q = unit((clock - landed) / 1500);
    lits.forEach((l) => (l.style.opacity = String(1 - q)));
    all(".new").forEach((n) => (n.style.opacity = String(q < 1 ? Math.min(1, 0.15 + q * 4) : 1)));
  }
  requestAnimationFrame(step);
};
let paused = matchMedia("(prefers-reduced-motion: reduce)").matches, seen = true;
const label = () => { pause.textContent = paused ? "Play" : "Pause"; mascot.hold(paused); };
pause.addEventListener("click", () => { paused = !paused; label(); });
new IntersectionObserver(([e]) => (seen = e.isIntersecting)).observe(flow);
pause.hidden = false;
label();
draw();
document.fonts.ready.then(() => requestAnimationFrame((t) => { last = t; step(t); }));
