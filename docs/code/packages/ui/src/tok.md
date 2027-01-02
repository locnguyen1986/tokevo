# packages/ui/src/tok

Tok in motion ([brand](../../../../brand.md#tok-in-motion)). `pose.ts` is arithmetic without a browser, `player.ts` runs it, and `element.ts` is the tag for pages without React. [`scripts/tok.mjs`](../../../../../packages/ui/scripts/tok.mjs) joins the three into `tok.js`, so none of them may import anything else.

## element.ts

The element replaces what is inside it, so a page can put a still picture there for browsers without scripts.

## player.ts

### `tick`

One loop draws every Tok on the page. Each player says how long it needs no frame, and the loop sleeps that long. A logo that only blinks therefore costs a few frames every few seconds, and a hidden tab or a Tok out of view costs none.

### `TokPlayer.play`

Shows a state for a time and returns to the one before. A `set` in between wins.

### `TokPlayer.draw`

With less motion, or while held, the face is drawn once and no frame follows.

## pose.ts

### `outline`

The logo as points, close enough together to bend. The corners are the ones of the logo file, so Tok at rest is the logo.

### `moved`

Bends one point. Only the ends of the bar follow `tilt` and `arms`, and only the toe follows `foot`, so the stem stays as thick as it is.

### `eye`

Every eye is a line with round ends: upright for an open eye, flat for `stopped`, curved for a smile or a closed eye. All have the same number of points, so one turns into the other, and an SVG animation can do the same.

### `poseOf`

- `case "stopped"`: one shake that fades. Tok does not go on about it.
