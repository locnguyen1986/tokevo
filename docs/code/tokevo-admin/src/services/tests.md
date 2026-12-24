# tokevo-admin/src/services: tests

## billing-admin-service.test.ts

### `billingAdminService`

- `expect(url).not.toContain("frozen");`: A false flag is a filter that is off, not "frozen=false".

## byok-admin-service.test.ts

### `parsing`

- `expect(out.organizations[1]).toMatchObject({ keys: 0, internal_value_usd: "0", fallback_usd: "0", fee_bps: ...`: Missing counters and money read as zero, never undefined or NaN.
- `allow_fallback: true,`: Absent means the platform default: fallback allowed.
