-- 000003: extra upstream request headers configured beside a credential.
--
-- Some upstreams want more than the key on every request: Anthropic's
-- anthropic-workspace-id, an OpenAI-Organization, a gateway's routing header.
-- An administrator configures them on the credential's owner, and core sends
-- them only with that owner's key (credentialsource.ApplyUpstreamHeaders):
--   * providers.upstream_headers: a platform provider row's, sent with the
--     provider's own key, never with a pooled or organization credential;
--   * org_provider_credentials.upstream_headers: an organization's own key's
--     (bring your own key), sent only with that key to its template endpoint.
-- Each is a JSON object of canonical header name to value, or NULL for none.
-- Names are validated by core (no auth, framing, hop-by-hop or X-Tokevo-*
-- header); values are configuration, not secrets, and are stored in plain
-- text.
--
-- Locks (R6): both tables are non-empty in production. ADD COLUMN with no
-- default is a catalog-only change, and the bound keeps a boot from waiting
-- behind a long transaction. Both statements are idempotent, so a failed boot
-- simply reruns them.
SET LOCAL lock_timeout = '5s';

ALTER TABLE {{SCHEMA}}.providers
    ADD COLUMN IF NOT EXISTS upstream_headers jsonb;

ALTER TABLE {{SCHEMA}}.org_provider_credentials
    ADD COLUMN IF NOT EXISTS upstream_headers jsonb;
