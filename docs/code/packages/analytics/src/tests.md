# packages/analytics/src: tests

## source.test.ts

### `createHttpAnalyticsSource`

- `for (const u of urls) expect(u).not.toContain("user_id");`: user_id was not in filterKeys, so it never left the client.
