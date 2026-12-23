import { existsSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';

/**
 * A TanStack file route as a URL path: `.` and `/` separate segments, a
 * trailing `_` only un-nests the layout, `index` is the parent path, and a
 * leading `_` is a pathless layout. Returns null for a dynamic route.
 */
function routePath(file: string): string | null {
  const segments: string[] = [];
  for (const raw of file.replace(/\.tsx$/, '').split(/[/.]/)) {
    if (raw.startsWith('$')) return null;
    const seg = raw.replace(/_$/, '');
    if (seg === 'index' || seg.startsWith('_') || seg === '') continue;
    segments.push(seg);
  }
  return `/${segments.join('/')}`;
}

/** Every page of an app that needs no id, read from its route files. None when the sources are absent. */
export function staticRoutes(routesDir: string, excluded: RegExp[]): string[] {
  if (!existsSync(routesDir)) return [];
  const files: string[] = [];
  const walk = (dir: string) => {
    for (const name of readdirSync(dir)) {
      const full = path.join(dir, name);
      if (statSync(full).isDirectory()) walk(full);
      else if (name.endsWith('.tsx') && !/\.(test|spec|stories)\.tsx$/.test(name) && name !== '__root.tsx') {
        files.push(path.relative(routesDir, full).split(path.sep).join('/'));
      }
    }
  };
  walk(routesDir);
  const paths = new Set<string>();
  for (const f of files) {
    const p = routePath(f);
    if (p && !excluded.some((re) => re.test(p))) paths.add(p);
  }
  return [...paths].sort();
}
