# tokevo-web/src/components/landing

## landing-page.tsx

### `LandingPage`

- `<section className="flex flex-col md:flex-row gap-5 md:gap-[10px] items-stretch flex-1 min-h-0">`: Image fills its half full-bleed; the copy column caps its own content

  ```text
  width so it stays centered instead of stretching on wide screens.
  ```

## landing-showcase-section.tsx

### `LandingShowcaseSection`

- `const [motionOk, setMotionOk] = useState(`: Respect the OS "reduce motion" setting (also what data-saver users tend to enable): skip the autoplaying hero video entirely and show the static poster instead, so those visitors never pay for the video download.
- `useEffect(() => {`: Keep in sync if the user toggles the setting while the tab is open.
