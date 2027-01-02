import {
  BIT_COUNT,
  type TokState,
  tokPath,
  stillPose,
  TOK_STATES,
} from "./pose";
import { TokPlayer } from "./player";

const SVG = "http://www.w3.org/2000/svg";

function drawing(state: TokState): {
  svg: SVGSVGElement;
  path: SVGPathElement;
  bits: SVGRectElement[];
} {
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
  path.setAttribute(
    "d",
    tokPath(stillPose(state, { look: { x: 0, y: 0 }, level: 0 })),
  );
  svg.append(...bits, path);
  return { svg, path, bits };
}

if (
  typeof customElements !== "undefined" &&
  !customElements.get("tok-mascot")
) {
  customElements.define(
    "tok-mascot",
    class extends HTMLElement {
      static observedAttributes = ["state", "level"];
      player?: TokPlayer;

      private get state(): TokState {
        const s = this.getAttribute("state") as TokState;
        return TOK_STATES.includes(s) ? s : "idle";
      }

      connectedCallback() {
        if (this.player) return;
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

      attributeChangedCallback(name: string) {
        if (name === "level")
          this.player?.setLevel(Number(this.getAttribute("level") ?? 0));
        else this.player?.set(this.state);
      }
    },
  );
}
