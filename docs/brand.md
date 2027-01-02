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
- Tok looks to the right, at the rest of the word. In a still picture of the logo, change only the eyes. Do not outline Tok, and do not add arms or a mouth.
- Below 24 pixels use the favicon, which is drawn on the pixel grid.
- In React use `BrandLogo` from `@tokevo/ui`. On a card that stays light in dark mode, set `[--brand-mark:var(--brand-plum)]`.

## Tok in motion

<img src="brand/tok-idle.svg" width="110" alt="Tok looks around"> <img src="brand/tok-watching.svg" width="110" alt="Tok follows a budget, then stops"> <img src="brand/tok-thinking.svg" width="110" alt="Tok thinks"> <img src="brand/tok-dancing.svg" width="110" alt="Tok dances"> <img src="brand/tok-done.svg" width="110" alt="Tok jumps"> <img src="brand/tok-sleeping.svg" width="110" alt="Tok sleeps">

Tok moves for a reason. The body can lean, bend and hop, the two ends of the bar work as shoulders, and the eyes look at what happens. At rest Tok has exactly the shape of the logo.

| State | Means | Where |
|---|---|---|
| `idle` | Nothing to report | The logo: blinks, and hops when the pointer is on it |
| `reading` | A request is checked | The diagram of the front page |
| `thinking` | You wait | Pages that load, signing in |
| `watching` | One thing is followed. From 80% of a budget the eyes get narrow | Runs with a budget, setup |
| `happy` | It worked | The first request in setup, a copied command |
| `stopped` | A budget was reached, a request was blocked, a sign-in failed | The same places |
| `asleep` | Nothing here | Empty lists, pages that do not exist |
| `shy` | Tok does not look | While a password is typed |
| `dancing` | A celebration | The front page and releases only, for four seconds |

- In the apps Tok is quiet: the eyes move, the body only when something happens. Dancing is for the front page.
- Words always say the same as Tok. Tok is hidden from screen readers.
- Tok keeps still for people who ask their system for less motion, and shows only the face. The README then shows `banner.png`.
- No moving Tok in tables, charts, invoices, emails or reports.
- In React use `Tok` from `@tokevo/ui`. On a plain page load `tok.js` and write `<tok-mascot state="asleep">`.
- The shape and the moves are in `packages/ui/src/tok`. After a change run `node packages/ui/scripts/tok.mjs`: it writes `tok.js` for the front page and the documentation, the pictures above and the animated banner.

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

The favicon is in `favicon/` of each app and in `site/public/`; the social image is `site/public/og.png`; the README banner is `tokevo-services/assets/banner.svg`, and `banner.png` for a still one.
