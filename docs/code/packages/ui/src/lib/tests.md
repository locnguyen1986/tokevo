# packages/ui/src/lib: tests

## use-mobile.test.tsx

### `setViewport`

jsdom doesn't implement matchMedia or a real viewport, so stub both to a chosen width before rendering the hook.

## utils.test.ts

### `cn`

- `expect(cn("p-2", "p-4")).toBe("p-4");`: This is the whole reason cn() wraps tailwind-merge rather than plain clsx: a consumer's className should override a variant's default.
