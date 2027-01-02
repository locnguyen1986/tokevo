# Brand

## Tok

<img src="brand/tok.svg" width="120" alt="Tok, a yellow letter t with two eyes"> <img src="brand/tok-happy.svg" width="120" alt="Tok with smiling eyes"> <img src="brand/tok-stopped.svg" width="120" alt="Tok with flat eyes"> <img src="brand/tok-asleep.svg" width="130" alt="Tok asleep">

Tok is the letter t of Tokevo. Tok stands between the agents and the models and keeps an eye on what the work costs.

| File in [`brand/`](brand) | Use |
|---|---|
| `tok.svg` | Tok by itself |
| `tok-happy.svg` | Something worked |
| `tok-stopped.svg` | A budget was reached or a request was refused |
| `tok-asleep.svg` | Nothing here: an empty list, a page that does not exist |
| `icon.svg` | App icon |
| `wordmark-light.svg`, `wordmark-dark.svg` | The name, for light and dark surfaces |

- In the name Tok **is** the "t". Do not put Tok next to the word "tokevo" as well.
- Tok is plum `#8A1F66` on light surfaces and maize `#F6DE4F` on dark ones. The other letters are ink or white.
- Tok looks to the right, at the rest of the word. Change only the eyes. Do not turn, stretch or outline Tok, and do not add arms or a mouth.
- Below 24 pixels use the favicon, which is drawn on the pixel grid.
- In React use `BrandLogo` from `@tokevo/ui`. On a card that stays light in dark mode, set `[--brand-mark:var(--brand-plum)]`.

## Colours

One scheme for the app, the console, the front page, the documentation, emails and reports: **fig, maize and lilac**. There is no blue and no orange in the brand.

| Name | Hex | Use |
|---|---|---|
| Fig | `#4B0F38` | The brand surface: icon, banner, top of the front page |
| Fig, for text and buttons | `#8A1F66` | Primary colour on light surfaces, with white text |
| Orchid | `#F2A3D6` | Primary colour on dark surfaces, with ink text |
| Maize | `#F6DE4F` | The one loud colour: the main button and highlights of the front page, Tok on dark surfaces. Ink or fig text on it. Not used inside the app, where yellow means a warning |
| Lilac | `#C6A6F2` | Second colour: figures on the front page |
| Ink | `#1D0A17` | Text on light surfaces |
| Chalk | `#FBF8FB` | Light background |
| Night | `#130A10` | Dark background |

### Rules

- In the apps use the tokens in [`packages/ui/src/tokens/tokens.css`](../packages/ui/src/tokens/tokens.css), never a hex value. The front page has the same values in [`site/public/styles.css`](../site/public/styles.css), and the documentation site in [`tokevo-docs/app/global.css`](../tokevo-docs/app/global.css).
- Green, amber and red mean good, warning and bad. Do not use them for the brand, and do not use fig for a state.
- Text has a contrast of at least 4.5:1. Do not put maize or lilac text on a light surface.

### Charts

Eight colours in a fixed order, for light and dark surfaces. Neighbours stay apart for people with red-green and blue-yellow colour blindness.

| | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 |
|---|---|---|---|---|---|---|---|---|
| Light | `#A3307C` | `#0A9A6E` | `#7A5BE0` | `#D08700` | `#DC2626` | `#9A5BC9` | `#0E9F96` | `#C96A1B` |
| Dark | `#D65FA8` | `#1FA874` | `#8F76EE` | `#C79200` | `#E5484D` | `#A56BD8` | `#14A39A` | `#E0703A` |

The fourth light colour is just under 3:1 on white, so a chart that uses it also needs labels or a table.

## Files

The favicon is in `favicon/` of each app and in `site/public/`; the social image is `site/public/og.png`; the README banner is `tokevo-services/assets/banner.png`.
