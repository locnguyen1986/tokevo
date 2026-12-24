import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createMDX } from 'fumadocs-mdx/next';

const docsRoot = path.dirname(fileURLToPath(import.meta.url));
const workspaceRoot = path.join(docsRoot, '..');

/** @type {import('next').NextConfig} */
const config = {
  reactStrictMode: true,
  basePath: '/docs',
  turbopack: {
    root: workspaceRoot,
  },
  outputFileTracingRoot: workspaceRoot,
  output:
    process.env.BUILD_MODE === 'export'
      ? 'export'
      : process.env.BUILD_MODE === 'standalone'
        ? 'standalone'
        : undefined,
};

const withMDX = createMDX();

export default withMDX(config);
