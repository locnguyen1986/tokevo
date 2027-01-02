const TOK_STATES = [
    "idle",
    "reading",
    "thinking",
    "watching",
    "dancing",
    "happy",
    "stopped",
    "asleep",
    "shy",
];
const OPEN = { eyeX: 0, eyeY: 15, eyeBow: 0, eyeWidth: 42 };
const SMILE = { eyeX: 29, eyeY: 0, eyeBow: -46, eyeWidth: 20 };
const CLOSED = { eyeX: 29, eyeY: 0, eyeBow: 46, eyeWidth: 20 };
const FLAT = { eyeX: 27, eyeY: 0, eyeBow: 0, eyeWidth: 20 };
const REST = {
    x: 0,
    hop: 0,
    squash: 1,
    lean: 0,
    bend: 0,
    tilt: 0,
    arms: 0,
    rightArm: 0,
    foot: 0,
    lookX: 0,
    lookY: 0,
    ...OPEN,
};
const { sin, cos, PI, abs, max, min, floor, exp } = Math;
const unit = (v) => max(0, min(1, v));
const smooth = (v) => unit(v) ** 2 * (3 - 2 * unit(v));
const BEATS_PER_SECOND = 2;
const DANCE_SECONDS = 8 / BEATS_PER_SECOND;
const HAPPY_SECONDS = 2.2;
function dance(t) {
    const beat = t * BEATS_PER_SECOND;
    const bounce = abs(sin(beat * PI));
    const sway = sin(beat * PI);
    switch (floor(beat / 2) % 4) {
        case 0:
            return {
                squash: 0.9 + 0.14 * bounce,
                lean: 24 * sway,
                foot: 26 * (1 - bounce),
                tilt: 12 * sway,
                ...SMILE,
            };
        case 1:
            return {
                tilt: 40 * sway,
                bend: -16 * sway,
                lean: 16 * sway,
                squash: 0.96 + 0.05 * bounce,
                lookX: 24 * sway,
            };
        case 2:
            return {
                bend: 42 * sway,
                arms: 22 + 18 * sin(beat * PI - 1),
                rightArm: 22 * sin(beat * PI - 2),
                x: 18 * sin((beat * PI) / 2),
                squash: 0.98,
                ...SMILE,
            };
    }
    const jump = beat % 1;
    const air = sin(jump * PI);
    return {
        hop: 380 * jump * (1 - jump),
        squash: jump < 0.12 ? 0.8 + jump * 1.6 : 1 + 0.08 * air,
        arms: 46 * air,
        tilt: (floor(beat) % 2 ? 16 : -16) * air,
        ...SMILE,
    };
}
function happy(t) {
    const at = t % HAPPY_SECONDS;
    if (at < 0.18)
        return { squash: 1 - 0.2 * sin((at / 0.18) * (PI / 2)), ...SMILE };
    const up = (at - 0.18) / 0.55;
    if (up < 1)
        return {
            hop: 480 * up * (1 - up),
            squash: 1.06,
            arms: 52 * sin(up * PI),
            ...SMILE,
        };
    const after = at - 0.73;
    return {
        squash: 1 - 0.16 * exp(-after * 6) * cos(after * 20),
        arms: 10 * exp(-after * 3),
        ...SMILE,
    };
}
function poseOf(state, t, { look, level, offset = 0 }) {
    const gaze = { lookX: 40 * look.x, lookY: 22 * look.y };
    switch (state) {
        case "idle":
            return { ...REST, squash: 1 + 0.012 * sin(t * 2), ...gaze };
        case "reading": {
            const line = (t * 0.75) % 1;
            const along = line < 0.82 ? line / 0.82 : 1 - (line - 0.82) / 0.18;
            return {
                ...REST,
                lookX: -36 + 72 * along,
                lookY: 12,
                lean: -4 + 8 * along,
            };
        }
        case "thinking": {
            const swing = sin(t * 1.1);
            return {
                ...REST,
                lookX: 32 * swing,
                lookY: -22,
                lean: 12 * swing,
                tilt: 7 * swing,
                foot: 20 * max(0, sin(t * 6)),
            };
        }
        case "watching": {
            const near = unit((level - 0.8) / 0.2);
            return {
                ...REST,
                ...gaze,
                lean: 8 * look.x,
                squash: 1 + 0.008 * sin(t * 2) - 0.03 * near,
                eyeY: 15 - 9 * near,
                eyeWidth: 42 + 4 * near,
            };
        }
        case "dancing":
            return { ...REST, ...dance(t + offset) };
        case "happy":
            return { ...REST, ...happy(t) };
        case "stopped": {
            const shake = exp(-t * 2.6) * sin(t * 22);
            return {
                ...REST,
                x: 26 * shake,
                lean: 10 * shake,
                arms: -10 * (1 - exp(-t * 2.6)),
                squash: 0.97,
                ...FLAT,
            };
        }
        case "asleep":
            return {
                ...REST,
                squash: 0.975 + 0.03 * sin(t * 1.3),
                lean: 10 + 4 * sin(t * 1.3),
                arms: -12,
                ...CLOSED,
            };
        case "shy":
            return { ...REST, squash: 0.985, arms: 8, lookY: 3, ...CLOSED };
    }
}
const STILL = {
    thinking: { lookX: 10, lookY: -20 },
    reading: { lookX: 12, lookY: 12 },
};
function stillPose(state, moment) {
    const { lookX, lookY, eyeX, eyeY, eyeBow, eyeWidth } = poseOf(state, 0, moment);
    return {
        ...REST,
        lookX,
        lookY,
        eyeX,
        eyeY,
        eyeBow,
        eyeWidth,
        ...STILL[state],
        ...(state === "dancing" ? SMILE : {}),
    };
}
const CORNERS = [
    [216, 60, 22],
    [304, 60, 22],
    [304, 136, 0],
    [440, 136, 44],
    [440, 288, 44],
    [312, 288, 0],
    [312, 356, 26],
    [420, 356, 22],
    [420, 452, 22],
    [216, 452, 106],
    [216, 288, 0],
    [72, 288, 44],
    [72, 136, 44],
    [216, 136, 0],
];
const ARC_STEP = 9;
const EDGE_STEP = 17;
function outline() {
    const out = [];
    const toward = (a, b, by) => {
        const d = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1;
        return [a[0] + ((b[0] - a[0]) * by) / d, a[1] + ((b[1] - a[1]) * by) / d];
    };
    CORNERS.forEach(([x, y, r], n) => {
        const before = CORNERS[(n + CORNERS.length - 1) % CORNERS.length];
        const after = CORNERS[(n + 1) % CORNERS.length];
        const from = toward([x, y], [before[0], before[1]], r);
        const to = toward([x, y], [after[0], after[1]], r);
        if (r === 0)
            out.push([x, y]);
        else {
            const middle = [from[0] + to[0] - x, from[1] + to[1] - y];
            const steps = 3 + Math.ceil(r / ARC_STEP);
            for (let i = 0; i <= steps; i++) {
                const a = (i / steps) * (PI / 2);
                out.push([
                    middle[0] +
                        (from[0] - middle[0]) * cos(a) +
                        (to[0] - middle[0]) * sin(a),
                    middle[1] +
                        (from[1] - middle[1]) * cos(a) +
                        (to[1] - middle[1]) * sin(a),
                ]);
            }
        }
        const end = toward([after[0], after[1]], [x, y], after[2]);
        const length = Math.hypot(end[0] - to[0], end[1] - to[1]);
        for (let i = 1, steps = Math.ceil(length / EDGE_STEP); i < steps; i++)
            out.push([
                to[0] + ((end[0] - to[0]) * i) / steps,
                to[1] + ((end[1] - to[1]) * i) / steps,
            ]);
    });
    return out;
}
const OUTLINE = outline();
function moved(x, y, p) {
    const side = x - 264;
    const arm = y > 120 && y < 300 ? smooth((abs(side) - 44) / 120) : 0;
    let high = y +
        Math.sign(side) * p.tilt * arm -
        p.arms * arm -
        (side > 0 ? p.rightArm * arm : 0);
    if (y > 346 && x > 300)
        high -= p.foot * smooth((x - 300) / 118);
    const height = (452 - high) / 392;
    const wide = (1 / p.squash) ** 0.7;
    return [
        264 + side * wide + p.lean * height + p.bend * sin(unit(height) * PI) + p.x,
        452 - (452 - high) * p.squash - p.hop,
    ];
}
const EYE_STEPS = 10;
const CAP_STEPS = 8;
function eye(at, p, blink, bold) {
    const shut = p.eyeX < 10 ? 1 - blink : 0;
    const width = p.eyeWidth * bold;
    const height = p.eyeY * bold;
    const drop = -p.eyeBow * 0.25;
    const spine = [];
    for (let i = 0; i <= EYE_STEPS; i++) {
        const k = (i / EYE_STEPS) * 2 - 1;
        spine.push([k * p.eyeX, k * height + drop + p.eyeBow * 0.5 * (1 - k * k)]);
    }
    const normal = (i) => {
        const a = spine[max(0, i - 1)];
        const b = spine[min(EYE_STEPS, i + 1)];
        const dx = b[0] - a[0];
        const dy = b[1] - a[1];
        const d = Math.hypot(dx, dy);
        return d < 0.001 ? [1, 0] : [-dy / d, dx / d];
    };
    const r = width / 2;
    const ring = [];
    const side = (i, sign) => {
        const s = spine[i];
        const n = normal(i);
        ring.push([s[0] + n[0] * r * sign, s[1] + n[1] * r * sign]);
    };
    const cap = (i, sign) => {
        const s = spine[i];
        const n = normal(i);
        for (let c = 1; c < CAP_STEPS; c++) {
            const a = (c / CAP_STEPS) * PI;
            const nx = n[0] * cos(a) * sign + n[1] * sin(a) * sign;
            const ny = n[1] * cos(a) * sign - n[0] * sin(a) * sign;
            ring.push([s[0] + nx * r, s[1] + ny * r]);
        }
    };
    for (let i = 0; i <= EYE_STEPS; i++)
        side(i, 1);
    cap(EYE_STEPS, 1);
    for (let i = EYE_STEPS; i >= 0; i--)
        side(i, -1);
    cap(0, -1);
    const middle = at + p.lookX;
    const level = 212 + p.lookY;
    const flat = { ...p, tilt: 0, arms: 0, rightArm: 0 };
    const near = (middle - 264) / 176;
    const lift = (near * p.tilt - near * near * (p.arms + (middle > 264 ? p.rightArm : 0))) *
        p.squash;
    return ring.map(([rx, ry]) => {
        const x = rx * (1 + 0.2 * shut);
        const y = ry * (1 - 0.86 * shut);
        const q = moved(middle + x, level + y, flat);
        return [q[0], q[1] + lift + (x / 176) * p.tilt * p.squash];
    });
}
const polygon = (points) => `M${points.map(([x, y]) => `${x.toFixed(1)} ${y.toFixed(1)}`).join("L")}Z`;
function tokPath(p, blink = 1, bold = 1) {
    return (polygon(OUTLINE.map(([x, y]) => moved(x, y, p))) +
        polygon(eye(225, p, blink, bold)) +
        polygon(eye(335, p, blink, bold)));
}
const BIT_COUNT = 6;
function bitsOf(state, t) {
    return Array.from({ length: BIT_COUNT }, (_, i) => {
        if (state === "asleep" && i < 3) {
            const k = (t * 0.35 + i / 3) % 1;
            return {
                x: 350 + k * 110,
                y: 100 - k * 130,
                size: 16 + k * 34,
                opacity: sin(k * PI),
            };
        }
        if (state === "thinking" && i < 3) {
            const a = t * 2 + i * 2.1;
            return {
                x: 264 + 120 * cos(a),
                y: -4 + 26 * sin(a),
                size: 22 + 8 * sin(a),
                opacity: 0.55 + 0.45 * sin(a),
            };
        }
        if (state === "happy") {
            const k = (t % HAPPY_SECONDS) - 0.3;
            const a = -PI * (0.1 + 0.16 * i);
            if (k > 0 && k < 1)
                return {
                    x: 264 + cos(a) * (120 + 190 * k),
                    y: 150 + sin(a) * (120 + 190 * k) + 170 * k * k,
                    size: 30 - 15 * k,
                    opacity: 1 - k,
                };
        }
        return { x: 264, y: 150, size: 10, opacity: 0 };
    });
}

const KEYS = Object.keys(REST);
const QUICK = ["dancing", "happy", "stopped"];
const BLINK = 0.16;
const SETTLED = 0.05;
const players = new Set();
const pointer = { x: 0, y: 0, at: Number.NEGATIVE_INFINITY };
let frame = 0;
let timer;
let last = 0;
let listening = false;
let still;
const calm = () => Boolean(still?.matches);
function tick(ms) {
    frame = 0;
    const dt = Math.min(0.05, Math.max(0.001, (ms - last) / 1000));
    last = ms;
    let wait = Number.POSITIVE_INFINITY;
    for (const p of players)
        wait = Math.min(wait, p.draw(ms / 1000, dt));
    if (document.hidden || wait === Number.POSITIVE_INFINITY)
        return;
    if (wait <= 0)
        frame = requestAnimationFrame(tick);
    else
        timer = setTimeout(wake, wait * 1000);
}
function wake() {
    clearTimeout(timer);
    if (frame || typeof requestAnimationFrame === "undefined")
        return;
    last = Math.max(last, performance.now() - 17);
    frame = requestAnimationFrame(tick);
}
function listen() {
    if (listening)
        return;
    listening = true;
    still = window.matchMedia?.("(prefers-reduced-motion: reduce)");
    still?.addEventListener?.("change", wake);
    document.addEventListener("visibilitychange", wake);
    window.addEventListener("pointermove", (e) => {
        pointer.x = e.clientX;
        pointer.y = e.clientY;
        pointer.at = performance.now() / 1000;
        if ([...players].some((p) => p.follow))
            wake();
    }, { passive: true });
}
class TokPlayer {
    follow;
    path;
    bits;
    state;
    level;
    offset;
    body;
    bold;
    pose = { ...REST };
    since;
    target = null;
    glance = { x: 0, y: 0 };
    glanceAt = 0;
    blinkAt;
    held = false;
    seen = true;
    back = null;
    watcher;
    constructor(path, bits = [], { state = "idle", level = 0, offset = 0, body = true, follow = false, bold = 1, } = {}) {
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
                if (this.seen)
                    wake();
            });
            this.watcher.observe(path);
        }
        players.add(this);
        wake();
    }
    set(state) {
        this.back = null;
        this.change(state);
    }
    play(state, seconds) {
        const next = this.back?.state ?? this.state;
        this.change(state, true);
        this.back = { state: next, at: this.since + seconds };
    }
    setLevel(level) {
        this.level = level;
        wake();
    }
    look(at) {
        this.target = at;
        wake();
    }
    hold(held) {
        this.held = held;
        wake();
    }
    stop() {
        players.delete(this);
        this.watcher?.disconnect();
    }
    change(state, again = false) {
        if (this.state === state && !again)
            return;
        this.state = state;
        this.since = performance.now() / 1000;
        wake();
    }
    gaze(now) {
        if (this.target)
            return this.target;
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
    draw(now, dt) {
        if (!this.seen || document.hidden)
            return Number.POSITIVE_INFINITY;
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
                if (!el)
                    return;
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
        if (moves || far > SETTLED || now > this.blinkAt)
            return 0;
        const next = this.state === "idle"
            ? Math.min(this.blinkAt, this.glanceAt)
            : this.blinkAt;
        return Math.max(0.02, next - now);
    }
}

const SVG = "http://www.w3.org/2000/svg";
function drawing(state) {
    const svg = document.createElementNS(SVG, "svg");
    svg.setAttribute("viewBox", "40 20 432 440");
    svg.setAttribute("aria-hidden", "true");
    const bits = Array.from({ length: BIT_COUNT }, () => {
        const bit = document.createElementNS(SVG, "rect");
        bit.setAttribute("class", "tok-bit");
        bit.setAttribute("opacity", "0");
        return bit;
    });
    const path = document.createElementNS(SVG, "path");
    path.setAttribute("class", "tok");
    path.setAttribute("fill-rule", "evenodd");
    path.setAttribute("d", tokPath(stillPose(state, { look: { x: 0, y: 0 }, level: 0 })));
    svg.append(...bits, path);
    return { svg, path, bits };
}
if (typeof customElements !== "undefined" &&
    !customElements.get("tok-mascot")) {
    customElements.define("tok-mascot", class extends HTMLElement {
        static observedAttributes = ["state", "level"];
        player;
        get state() {
            const s = this.getAttribute("state");
            return TOK_STATES.includes(s) ? s : "idle";
        }
        connectedCallback() {
            if (this.player)
                return;
            const { svg, path, bits } = drawing(this.state);
            this.replaceChildren(svg);
            this.player = new TokPlayer(path, bits, {
                state: this.state,
                level: Number(this.getAttribute("level") ?? 0),
                offset: Number(this.getAttribute("offset") ?? 0),
                follow: this.hasAttribute("follow"),
                body: !this.hasAttribute("eyes-only"),
            });
        }
        disconnectedCallback() {
            this.player?.stop();
            this.player = undefined;
        }
        attributeChangedCallback(name) {
            if (name === "level")
                this.player?.setLevel(Number(this.getAttribute("level") ?? 0));
            else
                this.player?.set(this.state);
        }
    });
}

export { TokPlayer, HAPPY_SECONDS, DANCE_SECONDS };
