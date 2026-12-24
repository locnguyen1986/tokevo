# ADR-0020 — A computer lends its model by calling out, and an administrator lets it in

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0009](0009-forward-requests-unchanged.md) · [ADR-0015](0015-fallback-for-any-request.md) · [connected-computers.md](../../tokevo-services/docs/reference/connected-computers.md)

## Context

Many teams have a capable machine under a desk that runs a model with Ollama, vLLM or LM Studio. Tokevo could only use it as a provider when the server could reach it, which means an open port, a VPN or a tunnel from a third party.

## Decision

`tokevo connect` runs beside the local model server. It calls Tokevo with the person's API key, waits for a request, runs it locally and streams the answer back. No port is opened. The computer gets an address that works only inside core, `http://<id>.connect.tokevo.internal/v1`, and becomes an ordinary provider with that address.

- **Plain HTTP.** Waiting is a long poll and an answer is one streamed upload. Both pass the gateway, with its authentication and limits, like any other call.
- **Registering does nothing by itself.** A platform administrator adds the provider, with its models and prices. `--approve` does both for a person who is one.
- **Each computer has its own secret**, answered once and stored as a hash. The API key alone cannot take over a computer that is registered.
- **Everything after that is a provider**: prices, access rules, fallback, routing, usage and guardrails.

## Invariants

1. A computer MUST NOT receive a request before a platform administrator adds a provider with its address.
2. The computer MUST refuse a model it does not share and a path that is not an inference call.
3. Only the content type and the API version headers go to the computer. The client's credentials and identity MUST NOT.
4. An answer that breaks off MUST reach the client as broken, never as complete.
5. A computer that is away MUST answer `503` quickly, so that fallback can take over.
6. The host suffix MUST be served by the relay only. It is never looked up in DNS.

## Consequences

- A model at home or in an office can be shared in one command, and stops being shared when the command ends.
- The owner of the computer can read the prompts of everyone who uses its models. The console and the command say so.
- The relay lives in the memory of one core process. With several core processes a computer is reached only by the process it polls, so this needs one core process, as in Tokevo Lite.
- A reverse proxy that buffers request bodies delays streaming until the answer is complete.
- An answer lasts at most as long as one upload through the gateway may last.

## Alternatives considered

- **WebSocket or HTTP/2 stream for everything.** Rejected: a second protocol through every proxy, with its own multiplexing and flow control, for no gain at this size.
- **Bundle a tunnel such as frp or WireGuard.** Rejected: another daemon and another set of keys to run and to trust.
- **Let anyone's computer serve its own organization without an administrator.** Rejected: whoever serves a model reads its prompts, so this is a platform decision like any provider.
- **Relay through the database or Redis.** Rejected for now: it would put prompts at rest, and Lite has no Redis.
