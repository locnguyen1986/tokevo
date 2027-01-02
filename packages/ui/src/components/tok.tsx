import * as React from "react";

import { cn } from "../lib/utils";
import { TokPlayer } from "../tok/player";
import {
  BIT_COUNT,
  HAPPY_SECONDS,
  stillPose,
  type TokState,
  tokPath,
} from "../tok/pose";

interface TokMotion {
  state?: TokState;
  level?: number;
  body?: boolean;
  bold?: number;
  cheer?: boolean;
}

const AHEAD = { look: { x: 0, y: 0 }, level: 0 };
const BITS = Array.from({ length: BIT_COUNT }, (_, i) => i);

function useTok(
  path: React.RefObject<SVGPathElement | null>,
  group: React.RefObject<SVGGElement | null>,
  {
    state = "idle",
    level = 0,
    body = true,
    bold = 1,
    cheer = false,
  }: TokMotion,
) {
  const player = React.useRef<TokPlayer | null>(null);
  const first = React.useRef({ state, level, body, bold });
  React.useEffect(() => {
    if (!path.current) return;
    const made = new TokPlayer(
      path.current,
      [...(group.current?.querySelectorAll("rect") ?? [])],
      first.current,
    );
    player.current = made;
    return () => {
      made.stop();
      player.current = null;
    };
  }, [path, group]);
  React.useEffect(() => player.current?.set(state), [state]);
  React.useEffect(() => player.current?.setLevel(level), [level]);
  React.useEffect(() => {
    if (cheer) player.current?.play("happy", HAPPY_SECONDS);
  }, [cheer]);
  return player;
}

interface TokProps
  extends Omit<React.ComponentProps<"svg">, "path">,
    TokMotion {}

function Tok({
  state = "idle",
  level = 0,
  body = true,
  bold,
  cheer,
  className,
  ...props
}: TokProps) {
  const path = React.useRef<SVGPathElement>(null);
  const group = React.useRef<SVGGElement>(null);
  const player = useTok(path, group, { state, level, body, bold, cheer });
  return (
    <svg
      data-slot="tok"
      data-state={state}
      viewBox="40 20 432 440"
      aria-hidden="true"
      focusable="false"
      className={cn("h-20 w-auto shrink-0 overflow-visible", className)}
      onPointerEnter={() =>
        state === "asleep" && player.current?.play("idle", 3)
      }
      {...props}
    >
      <g ref={group} fill="var(--brand-lilac)">
        {BITS.map((i) => (
          <rect key={i} opacity={0} />
        ))}
      </g>
      <path
        ref={path}
        fill="var(--brand-mark)"
        fillRule="evenodd"
        d={tokPath(stillPose(state, AHEAD))}
      />
    </svg>
  );
}

export { Tok, type TokProps, type TokState, useTok };
