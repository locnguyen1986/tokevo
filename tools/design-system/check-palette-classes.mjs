#!/usr/bin/env node
import { readdirSync, readFileSync, realpathSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const ROOT = fileURLToPath(new URL('../..', import.meta.url));
const SCAN_ROOTS = ['tokevo-web/src', 'tokevo-admin/src', 'packages/ui/src', 'packages/analytics/src'];
const SKIP_DIRS = new Set([
  'node_modules',
  'dist',
  'build',
  'coverage',
  'public',
  'storybook-static',
]);

const HUES =
  'slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose';
const PREFIXES =
  'text-shadow|text|bg|border(?:-[trblxyse])?|inset-ring|inset-shadow|ring|ring-offset|outline|fill|stroke|from|via|to|divide|decoration|shadow|accent|caret|placeholder';
const VARIANTS = '(?:[a-z-]+:)*!?';
const PALETTE_SCALE = new RegExp(
  `(?:^|[\\s"'\`{:])(${VARIANTS}(?:${PREFIXES})-(?:${HUES})-\\d{2,3}(?:/\\d{1,3})?)\\b`,
);
const SOLID_WB = new RegExp(
  `(?:^|[\\s"'\`{:])(${VARIANTS}(?:text|bg|border|fill|stroke)-(?:white|black))(?![\\w/-])`,
);

const scannable = (name) =>
  (name.endsWith('.ts') || name.endsWith('.tsx')) &&
  !name.endsWith('.d.ts') &&
  !/\.(test|spec|stories)\.tsx?$/.test(name) &&
  !name.endsWith('.generated.ts');

export function scannablePath(file) {
  const segments = file.split(/[\\/]/);
  return !segments.slice(0, -1).some(segment => SKIP_DIRS.has(segment)) && scannable(segments.at(-1));
}

function* files(dir) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    if (e.isDirectory()) {
      if (!SKIP_DIRS.has(e.name)) yield* files(join(dir, e.name));
    } else if (scannablePath(relative(ROOT, join(dir, e.name)))) {
      yield join(dir, e.name);
    }
  }
}

export function checkLine(line) {
  if (line.includes('palette-ok')) {
    return /palette-ok\s*\([^)]*\S[^)]*\)/.test(line) ? null : { kind: 'bare-marker' };
  }
  const m = PALETTE_SCALE.exec(line) ?? SOLID_WB.exec(line);
  return m ? { kind: 'violation', match: m[1] } : null;
}

function main() {
  const violations = [];
  const unjustified = [];
  for (const root of SCAN_ROOTS) {
    let base;
    try {
      base = join(ROOT, root);
      readdirSync(base);
    } catch {
      continue;
    }
    for (const file of files(base)) {
      const rel = relative(ROOT, file);
      readFileSync(file, 'utf8')
        .split('\n')
        .forEach((line, i) => {
          const hit = checkLine(line);
          if (hit?.kind === 'bare-marker') unjustified.push(`${rel}:${i + 1}`);
          if (hit?.kind === 'violation') violations.push(`${rel}:${i + 1}: ${hit.match}`);
        });
    }
  }

  if (violations.length || unjustified.length) {
    for (const v of violations) console.error(`palette class: ${v}`);
    for (const u of unjustified) console.error(`bare palette-ok (needs a "(reason)"): ${u}`);
    console.error(
      `\n${violations.length + unjustified.length} problem(s). Use semantic tokens ` +
        '(bg-background, text-foreground, bg-destructive, text-warning, bg-success, ' +
        'text-muted-foreground, the --status-* roles, …). For a material with no token ' +
        'role, append `palette-ok (reason)`. Catalog: packages/ui/src/tokens/_tokens.generated.css.',
    );
    process.exit(1);
  }
  console.log('palette guard: clean');
}

if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href
) {
  main();
}
