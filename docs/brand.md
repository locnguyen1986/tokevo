# Brand colours

One scheme for the app, the console, the front page, the documentation, emails and reports: **fig, maize and lilac**. There is no blue and no orange in the brand.

| Name | Hex | Use |
|---|---|---|
| Fig | `#4B0F38` | The brand surface: icon, banner, top of the front page |
| Fig, for text and buttons | `#8A1F66` | Primary colour on light surfaces, with white text |
| Orchid | `#F2A3D6` | Primary colour on dark surfaces, with ink text |
| Maize | `#F6DE4F` | The one loud colour: the main button and highlights of the front page, the letter in the icon. Ink or fig text on it. Not used inside the app, where yellow means a warning |
| Lilac | `#C6A6F2` | Second colour: figures on the front page, the square in the icon |
| Ink | `#1D0A17` | Text on light surfaces |
| Chalk | `#FBF8FB` | Light background |
| Night | `#130A10` | Dark background |

## Rules

- In the apps use the tokens in [`packages/ui/src/tokens/tokens.css`](../packages/ui/src/tokens/tokens.css), never a hex value. The front page has the same values in [`site/public/styles.css`](../site/public/styles.css), and the documentation site in [`tokevo-docs/app/global.css`](../tokevo-docs/app/global.css).
- Green, amber and red mean good, warning and bad. Do not use them for the brand, and do not use fig for a state.
- Text has a contrast of at least 4.5:1. Do not put maize or lilac text on a light surface.
- The word "tokevo" is ink on light surfaces and white on dark ones. It is not coloured.

## Charts

Eight colours in a fixed order, for light and dark surfaces. Neighbours stay apart for people with red-green and blue-yellow colour blindness.

| | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 |
|---|---|---|---|---|---|---|---|---|
| Light | `#A3307C` | `#0A9A6E` | `#7A5BE0` | `#D08700` | `#DC2626` | `#9A5BC9` | `#0E9F96` | `#C96A1B` |
| Dark | `#D65FA8` | `#1FA874` | `#8F76EE` | `#C79200` | `#E5484D` | `#A56BD8` | `#14A39A` | `#E0703A` |

The fourth light colour is just under 3:1 on white, so a chart that uses it also needs labels or a table.

## Files

The icon is in `favicon/` of each app and in `site/public/`; the social image is `site/public/og.png`; the README banner is `tokevo-services/assets/banner.png`.
