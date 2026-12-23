# site

## build.mjs

Builds the documentation as static files and puts it next to the front page: dist/ is the front page, dist/docs/ the documentation.

### `flatten`

On Windows, Next.js writes some navigation data as "__next.x/__PAGE__.txt", but the browser asks for "__next.x.__PAGE__.txt". Use the flat name everywhere.
