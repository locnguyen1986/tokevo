# tokevo.dev

The front page is plain HTML, CSS and JavaScript in [`public/`](public). [`build.mjs`](build.mjs) copies it to `dist/` and adds the documentation from [`tokevo-docs/`](../tokevo-docs) at `/docs`. Cloudflare Workers static assets serve the result.

```bash
npx wrangler dev                                   # build and preview locally
npx wrangler deploy                                # build and publish tokevo.dev
npx wrangler deploy --config www/wrangler.jsonc    # the www redirect; only when it changes
```

Run these from `site/`. The build needs Node 22 or newer and pnpm. Deploying needs `npx wrangler login` with access to the `tokevo.dev` zone.

Product screens on the page are redrawn in HTML with invented data. Do not publish screenshots of a real deployment. The typeface is [Archivo](https://github.com/Omnibus-Type/Archivo), under the [Open Font License](public/fonts/OFL.txt).
