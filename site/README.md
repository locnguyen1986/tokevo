# tokevo.dev

The front page: plain HTML, CSS and JavaScript in [`public/`](public), served by Cloudflare Workers static assets. There is no build step.

```bash
npx wrangler dev                                   # preview locally
npx wrangler deploy                                # publish tokevo.dev
npx wrangler deploy --config www/wrangler.jsonc    # the www redirect; only when it changes
```

Run these from `site/`. Deploying needs `npx wrangler login` with access to the `tokevo.dev` zone.

Product screens on the page are redrawn in HTML with invented data. Do not publish screenshots of a real deployment. The typeface is [Archivo](https://github.com/Omnibus-Type/Archivo), under the [Open Font License](public/fonts/OFL.txt).
