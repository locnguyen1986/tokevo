import {
  bitsOf,
  type Look,
  type Pose,
  poseOf,
  REST,
  stillPose,
  type TokState,
  tokPath,
} from "./pose";

export interface TokOptions {
  state?: TokState;
  level?: number;
  offset?: number;
  body?: boolean;
  follow?: boolean;
  bold?: number;
}

const KEYS = Object.keys(REST) as (keyof Pose)[];
const QUICK: TokState[] = ["dancing", "happy", "stopped"];
const BLINK = 0.16;
const SETTLED = 0.05;
const players = new Set<TokPlayer>();
const pointer = { x: 0, y: 0, at: Number.NEGATIVE_INFINITY };

let frame = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
let last = 0;
let listening = false;
let still: MediaQueryList | undefined;

const calm = () => Boolean(still?.matches);

function tick(ms: number) {
  frame = 0;
  const dt = Math.min(0.05, Math.max(0.001, (ms - last) / 1000));
  last = ms;
  let wait = Number.POSITIVE_INFINITY;
  for (const p of players) wait = Math.min(wait, p.draw(ms / 1000, dt));
  if (document.hidden || wait === Number.POSITIVE_INFINITY) return;
  if (wait <= 0) frame = requestAnimationFrame(tick);
  else timer = setTimeout(wake, wait * 1000);
}

export function wake() {
  clearTimeout(timer);
  if (frame || typeof requestAnimationFrame === "undefined") return;
  last = Math.max(last, performance.now() - 17);
  frame = requestAnimationFrame(tick);
}

function listen() {
  if (listening) return;
  listening = true;
  still = window.matchMedia?.("(prefers-reduced-motion: reduce)");
  still?.addEventListener?.("change", wake);
  document.addEventListener("visibilitychange", wake);
  window.addEventListener(
    "pointermove",
    (e) => {
      pointer.x = e.clientX;
      pointer.y = e.clientY;
      pointer.at = performance.now() / 1000;
      if ([...players].some((p) => p.follow)) wake();
    },
    { passive: true },
  );
}

export class TokPlayer {
  follow: boolean;
  private readonly path: SVGPathElement;
  private readonly bits: SVGRectElement[];
  private state: TokState;
  private level: number;
  private readonly offset: number;
  private readonly body: boolean;
  private readonly bold: number;
  private pose: Pose = { ...REST };
  private since: number;
  private target: Look | null = null;
  private glance: Look = { x: 0, y: 0 };
  private glanceAt = 0;
  private blinkAt: number;
  private held = false;
  private seen = true;
  private back: { state: TokState; at: number } | null = null;
  private watcher?: IntersectionObserver;

  constructor(
    path: SVGPathElement,
    bits: SVGRectElement[] = [],
    {
      state = "idle",
      level = 0,
      offset = 0,
      body = true,
      follow = false,
      bold = 1,
    }: TokOptions = {},
  ) {
    this.path = path;
    this.bits = bits;
    this.state = state;
    this.level = level;
    this.offset = offset;
    this.body = body;
    this.follow = follow;
    this.bold = bold;
    this.since = performance.now() / 1000;
    this.blinkAt = this.since + 1 + Math.random() * 3;
    listen();
    if (typeof IntersectionObserver !== "undefined") {
      this.watcher = new IntersectionObserver((e) => {
        this.seen = Boolean(e[e.length - 1]?.isIntersecting);
        if (this.seen) wake();
      });
      this.watcher.observe(path);
    }
    players.add(this);
    wake();
  }

  set(state: TokState) {
    this.back = null;
    this.change(state);
  }

  play(state: TokState, seconds: number) {
    const next = this.back?.state ?? this.state;
    this.change(state, true);
    this.back = { state: next, at: this.since + seconds };
  }

  setLevel(level: number) {
    this.level = level;
    wake();
  }

  look(at: Look | null) {
    this.target = at;
    wake();
  }

  hold(held: boolean) {
    this.held = held;
    wake();
  }

  stop() {
    players.delete(this);
    this.watcher?.disconnect();
  }

  private change(state: TokState, again = false) {
    if (this.state === state && !again) return;
    this.state = state;
    this.since = performance.now() / 1000;
    wake();
  }

  private gaze(now: number): Look {
    if (this.target) return this.target;
    if (this.state === "watching")
      return { x: -1 + 2 * Math.min(1, this.level), y: 0.1 };
    if (this.follow && now - pointer.at < 2.5) {
      const r = this.path.getBoundingClientRect();
      const dx = pointer.x - (r.left + r.width / 2);
      const dy = pointer.y - (r.top + r.height * 0.4);
      const d = Math.hypot(dx, dy) || 1;
      const k = Math.min(1, d / (r.height || 1)) / d;
      return { x: dx * k, y: dy * k };
    }
    if (now > this.glanceAt) {
      this.glanceAt = now + 1.4 + Math.random() * 3;
      this.glance =
        Math.random() < 0.45
          ? { x: 0, y: 0 }
          : { x: Math.random() * 2 - 1, y: Math.random() * 1.2 - 0.6 };
    }
    return this.glance;
  }

  draw(now: number, dt: number): number {
    if (!this.seen || document.hidden) return Number.POSITIVE_INFINITY;
    if (this.back && now >= this.back.at) {
      const { state } = this.back;
      this.back = null;
      this.change(state);
    }
    const quiet = calm() || this.held;
    const t = now - this.since;
    const idleGaze = quiet
      ? (this.target ??
        (this.state === "watching" ? this.gaze(now) : { x: 0, y: 0 }))
      : this.gaze(now);
    const moment = { look: idleGaze, level: this.level, offset: this.offset };
    const moves = !quiet && (this.body || this.back !== null);
    const goal = moves
      ? poseOf(this.state, t, moment)
      : stillPose(this.state, moment);
    const ease = quiet
      ? 1
      : 1 - Math.exp(-dt * (QUICK.includes(this.state) ? 26 : 13));
    let far = 0;
    for (const k of KEYS) {
      const gap = goal[k] - this.pose[k];
      far = Math.max(far, Math.abs(gap));
      this.pose[k] += gap * ease;
    }
    let blink = 1;
    if (!quiet) {
      if (now > this.blinkAt + BLINK)
        this.blinkAt =
          now + (Math.random() < 0.2 ? 0.12 : 2 + Math.random() * 4);
      if (now > this.blinkAt)
        blink = Math.abs(1 - (2 * (now - this.blinkAt)) / BLINK);
    }
    this.path.setAttribute("d", tokPath(this.pose, blink, this.bold));
    if (this.bits.length) {
      bitsOf(this.state, t).forEach((b, i) => {
        const el = this.bits[i];
        if (!el) return;
        el.setAttribute("opacity", quiet ? "0" : b.opacity.toFixed(2));
        el.setAttribute("x", (b.x - b.size / 2).toFixed(1));
        el.setAttribute("y", (b.y - b.size / 2).toFixed(1));
        el.setAttribute("width", b.size.toFixed(1));
        el.setAttribute("height", b.size.toFixed(1));
      });
    }
    if (quiet)
      return this.back
        ? Math.max(0.05, this.back.at - now)
        : Number.POSITIVE_INFINITY;
    if (moves || far > SETTLED || now > this.blinkAt) return 0;
    const next =
      this.state === "idle"
        ? Math.min(this.blinkAt, this.glanceAt)
        : this.blinkAt;
    return Math.max(0.02, next - now);
  }
}
