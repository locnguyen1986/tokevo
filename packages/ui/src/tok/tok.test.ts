// @vitest-environment jsdom
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { TokPlayer } from "./player";
import {
  DANCE_SECONDS,
  OUTLINE,
  poseOf,
  REST,
  TOK_STATES,
  tokPath,
} from "./pose";

const moment = { look: { x: 0, y: 0 }, level: 0.9 };
let calm = false;
let frames: FrameRequestCallback[] = [];
let now = 0;

beforeEach(() => {
  calm = false;
  frames = [];
  now = 1000;
  vi.useFakeTimers();
  vi.spyOn(performance, "now").mockImplementation(() => now);
  vi.stubGlobal("requestAnimationFrame", (run: FrameRequestCallback) =>
    frames.push(run),
  );
  vi.stubGlobal("matchMedia", () => ({
    get matches() {
      return calm;
    },
    addEventListener() {},
  }));
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function run(seconds: number): number {
  let drawn = 0;
  for (const end = now + seconds * 1000; now < end; now += 16) {
    vi.advanceTimersByTime(16);
    const due = frames;
    frames = [];
    for (const f of due) f(now);
    drawn += due.length;
  }
  return drawn;
}

it("rests in the shape of the logo", () => {
  const xs = OUTLINE.map(([x]) => x);
  const ys = OUTLINE.map(([, y]) => y);
  expect([
    Math.min(...xs),
    Math.max(...xs),
    Math.min(...ys),
    Math.max(...ys),
  ]).toEqual([72, 440, 60, 452]);
});

it("draws every moment of every state with the same number of points", () => {
  const points = (d: string) => d.match(/[ML]/g)?.length;
  for (const state of TOK_STATES)
    for (let t = 0; t < 6; t += 0.05) {
      const d = tokPath(poseOf(state, t, moment), t % 1);
      expect(d).not.toMatch(/NaN|Infinity/);
      expect(points(d)).toBe(points(tokPath(REST)));
    }
});

it("goes back to what it did after a dance, and then needs no frames", () => {
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  const tok = new TokPlayer(path, [], { state: "shy", body: false });
  run(1);
  const shy = path.getAttribute("d");
  tok.play("dancing", DANCE_SECONDS);
  run(1);
  expect(path.getAttribute("d")).not.toBe(shy);
  run(DANCE_SECONDS + 1);
  expect(run(10)).toBeLessThan(150);
  tok.stop();
  run(0.1);
});

it("keeps still for people who ask for less motion, and still shows the face", () => {
  calm = true;
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  const tok = new TokPlayer(path, [], { state: "dancing" });
  run(0.1);
  const first = path.getAttribute("d");
  expect(run(3)).toBe(0);
  tok.set("stopped");
  run(0.1);
  expect(path.getAttribute("d")).not.toBe(first);
  tok.stop();
  run(0.1);
});

it("has the generated files that belong to this code", async () => {
  const { outputs } = (await import("../../scripts/tok.mjs" as string)) as {
    outputs: () => Record<string, string>;
  };
  for (const [file, text] of Object.entries(outputs()))
    expect(
      readFileSync(join(__dirname, "../../../..", file), "utf8") === text,
      `${file} is old: run node packages/ui/scripts/tok.mjs`,
    ).toBe(true);
});
