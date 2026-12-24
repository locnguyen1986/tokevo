# tokevo-services/scripts/ops

## sync-model-pricing.py

- `USER_AGENT = ("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 "`: An admin host behind Cloudflare may ban the default "Python-urllib/3.x" agent outright (error 1010, browser_signature_banned) before the request ever reaches core. The token is fine; the agent string is not. Send a normal browser agent so the admin API is reachable at all.
- `PER_TOKEN_SCALE = Decimal(10) ** 9`: Per-token rates: USD/token -> micro-USD per 1000 tokens.
- `PER_UNIT_SCALE = Decimal(10) ** 6`: Flat rates: USD/occurrence -> micro-USD per occurrence.
- `EXPLICIT_MAP = {`: Tokevo model_public_id -> OpenRouter model id.

  Only the pairs a rule cannot derive live here. The normaliser below already handles the mechanical cases: dotted versions written with dashes ('claude-opus-4-6' -> 'claude-opus-4.6'), trailing release dates ('claude-sonnet-4-5-20250929' -> 'claude-sonnet-4.5'), the reasoning-effort suffixes tokevo appends to one upstream model ('-low', '-high', '-medium'), and OpenRouter's '-preview' suffix.

  A value of None means "no OpenRouter equivalent" - the model is skipped and reported, never guessed at. Guessing a sibling model's price here would be indistinguishable from a correct row once it is in the database.
- `"anthropic/claude-3-5-haiku-20241022": None,`: Retired Anthropic models: OpenRouter has dropped the listings, so there is no live rate to copy. Anthropic's own published rates are in the fallback table below rather than being invented here.
- `"anthropic/claude-opus-4-6-thinking": "anthropic/claude-opus-4.6",`: Thinking variants bill at the parent model's token rates.
- `"codex-auto-review": None,`: Internal routing aliases with no upstream listing.
- `FALLBACK_USD_PER_M = {`: Rates Anthropic/OpenAI publish but OpenRouter no longer lists, in USD per 1M tokens as (prompt, completion). Cache lines are derived with the Anthropic multipliers the schema already uses: creation = 1.25x prompt, read = 0.10x prompt. Kept separate from EXPLICIT_MAP so it is obvious which numbers came from a live feed and which are pinned here by hand.
- `SCRIPT_REASON_PREFIX = "sync-model-pricing"`: The prefix every write of this script carries in its reason, so the audit log shows which versions it wrote. It is a label only: no version is classified by its reason.
- `STALE_SELL_VERSION_CODE = "5d0f8a3e-7c41-4b9e-a2d6-91e3f0b4c8a7"`: STALE_SELL_VERSION_CODE is the error code the catalog admin API answers a sell price write with when its expected_open_version_id is no longer the target's open version (catalogadmin AppendSellPriceIfOpen). Only that 409 means "changed concurrently"; every other 409 is a refusal of the write itself, such as the routed-billability guard.
- `STALE_UPSTREAM_CODE = "e1c7a4f2-9b38-4d65-8a0e-3f52d6b9c871"`: STALE_UPSTREAM_CODE is the 409 of a write whose expected_upstream_model_id is no longer the upstream id the offering forwards to: it was remapped after the listing was read (catalogadmin.ErrStaleUpstreamCode).

### `normalise`

Candidate OpenRouter ids for a tokevo model id, best guess first.

- `if "/" in base:`: 'anthropic/claude-opus-4-6' -> 'anthropic/claude-opus-4.6'; also strips a trailing release date, which OpenRouter does not carry.
- `if parts and len(parts[-1]) == 8 and parts[-1].isdigit():`: Drop a trailing 8-digit release date.
- `while parts and parts[-1] in ("low", "medium", "high", "thinking", "minimal"):`: Drop reasoning-effort / variant suffixes tokevo appends locally.
- `rebuilt: list[str] = []`: Rejoin trailing numeric segments with dots: ['claude','opus','4','6'] -> 'claude-opus-4.6'.

### `resolve`

Return (openrouter_id, how) - how is 'explicit', 'exact', 'derived' or ''.

### `micro_per_1k`

USD/token -> micro-USD per 1K tokens, never silently collapsing to free.

- `if rounded == 0 and value > 0:`: A nonzero rate that rounds to zero would be billed as free. Floor it at the smallest representable amount instead; the report flags every such line.

### `micro_per_unit`

USD/occurrence -> micro-USD per occurrence (per_image, per_web_search).

### `build_limits`

OpenRouter context/output caps -> tokevo TokenLimits, or None.

- `limits = {"context_length": min(ctxs)}`: The smaller of the two: the serving provider may accept less than the model advertises, and the clamp must never permit more than it will take.

### `build_lines`

- `p = int((prompt_m * 1000 * margin).quantize(Decimal("1"), rounding=ROUND_HALF_UP))`: USD per 1M -> micro-USD per 1K is a factor of 1000.
- `notes.append("upstream has tiered overrides; base rate used")`: Time-of-day or long-context tiers. The base rate is the one billed for ordinary traffic; a tiered ceiling has no representation in Pricing.Lines, so the base is taken and the divergence is reported.
- `seen = [l["unit"] for l in lines]`: quote.go marks a Pricing with a duplicated unit as Completeness "unknown", which silently disables costing for the model. Refuse to emit one.

### `usd_per_m`

Render a micro-USD-per-1K rate the way humans quote it: USD per 1M.

### `plan`

- `priced_as = row.get("upstream_model_key") or row["model_public_id"]`: The offering is priced as the upstream model it forwards to: an offering of model A remapped to upstream model B bills B's tokens. upstream_model_key is that model's key in the form model_public_id takes (the server's NormalizeModelKey), so the same rules resolve it; it equals model_public_id unless the offering was remapped.
- `"offering_id": row.get("offering_id"),`: The row's numeric id, which /manage/offerings/:offeringId takes.
- `"public_id": row["id"],`: The admin listing returns the pmdl_ public id as `id`.
- `"upstream_model_id": row.get("provider_original_model_id"),`: The upstream id the offering forwards to, which every write is conditional on (expected_upstream_model_id), and its key, which the tariff was resolved from. None when the listing omits them.
- `"catalog_public_id": row.get("model_catalog_id"),`: The owning catalog model's public id (the provider model's link).

### `cmd_sql`

- `log(f"skip {e['model_public_id']} ({e['public_id']}): the listing does not name the upstream "`: Without the upstream id the limits were computed for, the UPDATE could not be conditional on it.
- `print("\n-- Verify before COMMIT. Abort (\\q or ROLLBACK) if these are not what you expect.")`: Verification runs INSIDE the transaction, before COMMIT: with ON_ERROR_STOP=1 a failure here aborts and nothing is written.

### `sql_literal`

A SQL string literal: single-quoted, embedded quotes doubled.

### `canonical`

A price's lines as sorted (unit, amount) pairs, for comparison.

### `classify_sell_prices`

Classifies each offering's sell price from ONE read, the model's price history: whether an override is open, the price in effect and the open override version (0 when none). It replaces o["sell"] (source "override", "default" or "none", and the price) with what the history shows and sets o["open_override_version_id"]. The model detail read before it is a separate snapshot: an override opened between the two reads is seen here as open, so it is skipped (plan_writes never replaces an open override).

### `locate_offerings`

Maps each linked entry's provider-model public id to (model, offering) from the catalog admin API. The owning model is the provider model's own link (model_catalog_id in the provider-model listing, the model's public id), never a text match on the routing key. An unlinked entry is priced by its numeric offering_id (see plan_writes); one the listing gives no offering_id, or a linked entry whose model or offering cannot be resolved, is reported and the run exits 1: nothing in scope is silently left unpriced.

- `models_by_public_id: dict[str, dict] = {}`: The model list is read once per run (the endpoint is unpaginated) and indexed by exact public id; only the detail and price history are read per model.

### `plan_writes`

The catalog writes that bring each offering in the run to its computed price (and limits), and notes for what is skipped. Every price write is per offering and conditional on that offering's own state as read: a linked offering with no open override gets one (expected_open_version_id 0; an open override is never replaced, only noted), an unlinked one the guarded PUT /offerings/{offering_id}/price (expected_price, its legacy price from the listing). No write is a model default, which would also reprice any offering that starts to inherit it after this run read the model.

- `model, o = located[e["public_id"]]`: locate_offerings resolves every linked entry or stops the run.
- `sell_differs = canonical((o["sell"]["price"] or {}).get("lines")) != canonical(lines)`: What a request is charged is the offering's legacy billing price (provider_models.pricing, the listing row's pricing, e["current"]), not its resolved sell price: an offering can inherit a default that matches the computed rate while its own legacy lines bill another one, or have no legacy price at all. Either mismatch needs a write, an open override aside.
- `notes.append(f"{model['public_id']} offering {o['id']} ({o['upstream_model_id']}): "`: An open override is never replaced, whoever wrote it: no provenance is inferred from its reason.
- `writes.append({"label": label,`: Conditional on no override being open (version 0): one opened after the read is a stale-version 409, skipped.

### `unlinked_writes`

The writes for an offering with no model: its price through the guarded PUT /offerings/{offering_id}/price, conditional on the legacy price the listing showed (expected_price), and its token limits.

### `cmd_apply`

- `if reason != SCRIPT_REASON_PREFIX and not reason.startswith(SCRIPT_REASON_PREFIX + ":"):`: Every version this script writes carries its name in the audit log.

### `is_stale_version_conflict`

The write lost a race with another write (409 with the stale-version or the stale-upstream code), not refused for what it would do.

### `error_message`

The API's own words for a refusal, with its error code.

### `apply_writes`

Make the writes in order. A conditional write that lost the race with another sell price write is skipped; any other failure, a 409 refusal included, is reported with the API's message and stops the run with 1.

- `skipped += 1`: The sell price changed after this run read it (an administrator saved one): leave it, and do not touch the rest of the run.
