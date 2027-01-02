export type TokState =
  | "idle"
  | "reading"
  | "thinking"
  | "watching"
  | "dancing"
  | "happy"
  | "stopped"
  | "asleep"
  | "shy";

export const TOK_STATES: TokState[] = [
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

type Point = [number, number];

export interface Pose {
  x: number;
  hop: number;
  squash: number;
  lean: number;
  bend: number;
  tilt: number;
  arms: number;
  rightArm: number;
  foot: number;
  lookX: number;
  lookY: number;
  eyeX: number;
  eyeY: number;
  eyeBow: number;
  eyeWidth: number;
}

export interface Look {
  x: number;
  y: number;
}

export interface Moment {
  look: Look;
  level: number;
  offset?: number;
}

const OPEN = { eyeX: 0, eyeY: 15, eyeBow: 0, eyeWidth: 42 };
const SMILE = { eyeX: 29, eyeY: 0, eyeBow: -46, eyeWidth: 20 };
const CLOSED = { eyeX: 29, eyeY: 0, eyeBow: 46, eyeWidth: 20 };
const FLAT = { eyeX: 27, eyeY: 0, eyeBow: 0, eyeWidth: 20 };

export const REST: Pose = {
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
const unit = (v: number) => max(0, min(1, v));
const smooth = (v: number) => unit(v) ** 2 * (3 - 2 * unit(v));

export const BEATS_PER_SECOND = 2;
export const DANCE_SECONDS = 8 / BEATS_PER_SECOND;
export const HAPPY_SECONDS = 2.2;

function dance(t: number): Partial<Pose> {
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

function happy(t: number): Partial<Pose> {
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

export function poseOf(
  state: TokState,
  t: number,
  { look, level, offset = 0 }: Moment,
): Pose {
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

const STILL: Partial<Record<TokState, Partial<Pose>>> = {
  thinking: { lookX: 10, lookY: -20 },
  reading: { lookX: 12, lookY: 12 },
};

export function stillPose(state: TokState, moment: Moment): Pose {
  const { lookX, lookY, eyeX, eyeY, eyeBow, eyeWidth } = poseOf(
    state,
    0,
    moment,
  );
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

const CORNERS: [number, number, number][] = [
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

function outline(): Point[] {
  const out: Point[] = [];
  const toward = (a: Point, b: Point, by: number): Point => {
    const d = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1;
    return [a[0] + ((b[0] - a[0]) * by) / d, a[1] + ((b[1] - a[1]) * by) / d];
  };
  CORNERS.forEach(([x, y, r], n) => {
    const before = CORNERS[(n + CORNERS.length - 1) % CORNERS.length] as [
      number,
      number,
      number,
    ];
    const after = CORNERS[(n + 1) % CORNERS.length] as [number, number, number];
    const from = toward([x, y], [before[0], before[1]], r);
    const to = toward([x, y], [after[0], after[1]], r);
    if (r === 0) out.push([x, y]);
    else {
      const middle: Point = [from[0] + to[0] - x, from[1] + to[1] - y];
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

export const OUTLINE = outline();

function moved(x: number, y: number, p: Pose): Point {
  const side = x - 264;
  const arm = y > 120 && y < 300 ? smooth((abs(side) - 44) / 120) : 0;
  let high =
    y +
    Math.sign(side) * p.tilt * arm -
    p.arms * arm -
    (side > 0 ? p.rightArm * arm : 0);
  if (y > 346 && x > 300) high -= p.foot * smooth((x - 300) / 118);
  const height = (452 - high) / 392;
  const wide = (1 / p.squash) ** 0.7;
  return [
    264 + side * wide + p.lean * height + p.bend * sin(unit(height) * PI) + p.x,
    452 - (452 - high) * p.squash - p.hop,
  ];
}

const EYE_STEPS = 10;
const CAP_STEPS = 8;

function eye(at: number, p: Pose, blink: number, bold: number): Point[] {
  const shut = p.eyeX < 10 ? 1 - blink : 0;
  const width = p.eyeWidth * bold;
  const height = p.eyeY * bold;
  const drop = -p.eyeBow * 0.25;
  const spine: Point[] = [];
  for (let i = 0; i <= EYE_STEPS; i++) {
    const k = (i / EYE_STEPS) * 2 - 1;
    spine.push([k * p.eyeX, k * height + drop + p.eyeBow * 0.5 * (1 - k * k)]);
  }
  const normal = (i: number): Point => {
    const a = spine[max(0, i - 1)] as Point;
    const b = spine[min(EYE_STEPS, i + 1)] as Point;
    const dx = b[0] - a[0];
    const dy = b[1] - a[1];
    const d = Math.hypot(dx, dy);
    return d < 0.001 ? [1, 0] : [-dy / d, dx / d];
  };
  const r = width / 2;
  const ring: Point[] = [];
  const side = (i: number, sign: number) => {
    const s = spine[i] as Point;
    const n = normal(i);
    ring.push([s[0] + n[0] * r * sign, s[1] + n[1] * r * sign]);
  };
  const cap = (i: number, sign: number) => {
    const s = spine[i] as Point;
    const n = normal(i);
    for (let c = 1; c < CAP_STEPS; c++) {
      const a = (c / CAP_STEPS) * PI;
      const nx = n[0] * cos(a) * sign + n[1] * sin(a) * sign;
      const ny = n[1] * cos(a) * sign - n[0] * sin(a) * sign;
      ring.push([s[0] + nx * r, s[1] + ny * r]);
    }
  };
  for (let i = 0; i <= EYE_STEPS; i++) side(i, 1);
  cap(EYE_STEPS, 1);
  for (let i = EYE_STEPS; i >= 0; i--) side(i, -1);
  cap(0, -1);

  const middle = at + p.lookX;
  const level = 212 + p.lookY;
  const flat = { ...p, tilt: 0, arms: 0, rightArm: 0 };
  const near = (middle - 264) / 176;
  const lift =
    (near * p.tilt - near * near * (p.arms + (middle > 264 ? p.rightArm : 0))) *
    p.squash;
  return ring.map(([rx, ry]) => {
    const x = rx * (1 + 0.2 * shut);
    const y = ry * (1 - 0.86 * shut);
    const q = moved(middle + x, level + y, flat);
    return [q[0], q[1] + lift + (x / 176) * p.tilt * p.squash];
  });
}

const polygon = (points: Point[]) =>
  `M${points.map(([x, y]) => `${x.toFixed(1)} ${y.toFixed(1)}`).join("L")}Z`;

export function tokPath(p: Pose, blink = 1, bold = 1): string {
  return (
    polygon(OUTLINE.map(([x, y]) => moved(x, y, p))) +
    polygon(eye(225, p, blink, bold)) +
    polygon(eye(335, p, blink, bold))
  );
}

export interface Bit {
  x: number;
  y: number;
  size: number;
  opacity: number;
}

export const BIT_COUNT = 6;

export function bitsOf(state: TokState, t: number): Bit[] {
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
