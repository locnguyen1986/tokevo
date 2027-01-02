import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import ts from "typescript";

const ui = join(dirname(fileURLToPath(import.meta.url)), "..");
const root = join(ui, "../..");

const compile = (name) =>
  ts.transpileModule(readFileSync(join(ui, "src/tok", `${name}.ts`), "utf8"), { compilerOptions: { target: "ES2022", module: "ESNext" } }).outputText;

const bundle = `${["pose", "player", "element"]
  .map((name) => compile(name).replace(/^import [^;]+;\n/gm, "").replace(/^export \{[^}]*\};?\n/gm, "").replace(/^export /gm, ""))
  .join("\n")}\nexport { TokPlayer, HAPPY_SECONDS, DANCE_SECONDS };\n`;

const pose = await import(`data:text/javascript;base64,${Buffer.from(compile("pose")).toString("base64")}`);

const whole = (d) => d.replace(/-?\d+\.\d+/g, (n) => String(Math.round(Number(n))));
const mix = (a, b, k) => Object.fromEntries(Object.keys(a).map((key) => [key, a[key] + (b[key] - a[key]) * k]));

function film(scenes, fps) {
  const frames = [];
  let now = { ...pose.REST };
  const total = scenes.reduce((sum, s) => sum + s.seconds, 0);
  for (let round = 0; round < 2; round++) {
    let start = 0;
    for (const s of scenes) {
      for (let i = 0; i < Math.round(s.seconds * fps); i++) {
        const t = i / fps;
        const goal = pose.poseOf(s.state, t, { look: s.look ?? { x: 0, y: 0 }, level: s.level ?? 0 });
        goal.hop *= s.hop ?? 1;
        now = mix(now, goal, s.state === "dancing" || s.state === "happy" ? 0.85 : 0.55);
        const blink = s.blink !== undefined && Math.abs(t - s.blink) < 0.5 / fps ? 0 : 1;
        if (round === 1) frames.push({ d: whole(pose.tokPath(now, blink)), bits: s.bits === false ? [] : pose.bitsOf(s.state, t) });
      }
      start += s.seconds;
    }
  }
  return { frames: [...frames, frames[0]], total };
}

const animate = (attribute, values, total) =>
  new Set(values).size < 2 ? "" : `<animate attributeName="${attribute}" dur="${total}s" repeatCount="indefinite" values="${values.join(";")}"/>`;

function actor(scenes, { fps, fill = "#F6DE4F", bits = "#C6A6F2" }) {
  const { frames, total } = film(scenes, fps);
  const squares = Array.from({ length: pose.BIT_COUNT }, (_, i) => {
    const of = (read) => frames.map((f) => (f.bits[i] && f.bits[i].opacity > 0.01 ? read(f.bits[i]) : 0));
    const opacity = of((b) => Number(b.opacity.toFixed(2)));
    if (!opacity.some(Boolean)) return "";
    return `<rect fill="${bits}" opacity="0">${animate("x", of((b) => Math.round(b.x - b.size / 2)), total)}${animate("y", of((b) => Math.round(b.y - b.size / 2)), total)}${animate("width", of((b) => Math.round(b.size)), total)}${animate("height", of((b) => Math.round(b.size)), total)}${animate("opacity", opacity, total)}</rect>`;
  }).join("");
  return `${squares}<path fill="${fill}" fill-rule="evenodd" d="${frames[0].d}">${animate("d", frames.map((f) => f.d), total)}</path>`;
}

const IDLE = [
  { state: "idle", seconds: 1.4, blink: 0.9 },
  { state: "idle", seconds: 1.2, look: { x: 0.9, y: 0.1 } },
  { state: "idle", seconds: 1.4, look: { x: -0.9, y: 0.2 }, blink: 0.8 },
];
const WATCH = Array.from({ length: 16 }, (_, i) => ({ state: "watching", seconds: 0.25, level: i / 15, look: { x: -1 + (2 * i) / 15, y: 0.1 } }));
const SHORT = {
  "tok-idle": IDLE,
  "tok-watching": [...WATCH, { state: "stopped", seconds: 1.8 }],
  "tok-thinking": [{ state: "thinking", seconds: 5.75 }],
  "tok-dancing": [{ state: "dancing", seconds: pose.DANCE_SECONDS }],
  "tok-done": [{ state: "happy", seconds: pose.HAPPY_SECONDS }, ...IDLE.slice(0, 1)],
  "tok-sleeping": [{ state: "asleep", seconds: 5 }],
};
const BANNER = [
  { state: "idle", seconds: 1.2 },
  { state: "idle", seconds: 1.6, look: { x: -1, y: 0.3 }, blink: 1 },
  { state: "idle", seconds: 1.8, look: { x: 0.3, y: 1 } },
  { state: "happy", seconds: 2.2, hop: 0.3, bits: false },
  { state: "idle", seconds: 1.2, look: { x: 0, y: 0 }, blink: 0.6 },
];

export function outputs() {
  const files = { "site/public/tok.js": bundle, "tokevo-docs/public/tok.js": bundle };
  for (const [name, scenes] of Object.entries(SHORT))
    files[`docs/brand/${name}.svg`] = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="20 -130 480 620">${actor(scenes, { fps: 12 })}</svg>\n`;
  files["tokevo-services/assets/banner.svg"] = readFileSync(join(ui, "scripts/banner.svg"), "utf8").replace(/(<g id="tok"[^>]*)\/>/, (_, open) => `${open}>${actor(BANNER, { fps: 10 })}</g>`);
  return files;
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href)
  for (const [file, text] of Object.entries(outputs())) {
    mkdirSync(dirname(join(root, file)), { recursive: true });
    writeFileSync(join(root, file), text);
  }
