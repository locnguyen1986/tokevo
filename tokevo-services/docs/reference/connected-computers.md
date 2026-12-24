# Connected computers

`tokevo connect` lets a computer that Tokevo cannot reach serve its local models
([ADR-0020](../../../docs/adr/0020-connected-computers.md)). The computer calls out; it needs no open port.

```
client ──> gateway ──> core ── provider http://<id>.connect.tokevo.internal/v1
                        │ relay
computer: GET …/next  ──┤  waits for a request
computer: POST …/jobs ──┘  streams the answer back
          │
          └──> local model server, for example http://localhost:11434/v1
```

## Endpoints for the computer

All need an API key or session, an active organization, and `X-Tokevo-Computer-Secret` once there is a secret.

| Endpoint | What it does |
|---|---|
| `POST /v1/connect/computers` | `{name, models}`. A new name for this person and organization registers a computer and answers its `secret` once. The same name with the secret updates the models. Without the right secret: 409. At most 20 computers a person |
| `GET /v1/connect/computers/:id/next` | Waits up to 20 seconds. 204: nothing, ask again. 200: a request, its raw body in the body, its id, method, path and headers in `X-Tokevo-Job`, `X-Tokevo-Job-Method`, `X-Tokevo-Job-Path` and `X-Tokevo-Job-Header-*` |
| `POST /v1/connect/computers/:id/jobs/:jobId` | The answer, sent while it is made. 404 when nobody waits for it any more |

An answer has three parts: empty lines while the model is still silent, at least one every 45 seconds; one line of JSON,
`{"status":200,"headers":{"content-type":"text/event-stream"}}`; then the body as it is. Its content type is
`application/octet-stream`, so that the gateway does not read it into memory. A connection that breaks before the end gives the
client a broken answer.

## What a caller sees

| Situation | Result |
|---|---|
| No computer is waiting or answering, and none did in the last 45 seconds | 503 `computer_offline` at once |
| The computer closed its connection | 503 `computer_offline` at once |
| Every worker of the computer (`--parallel`) is busy for 30 seconds | 503 `computer_busy` |
| The computer took the request and did not start its upload in 20 seconds | A connection failure, as with any provider |

A 503 and a connection failure both start a [fallback](models.md#fallback). When the caller leaves, core still finishes the exchange
and records its usage, as with every provider.

## Administration

`GET /v1/admin/models/computers` lists every computer with its models, address and whether it is online;
`DELETE /v1/admin/models/computers/:computerId` disconnects it. Both need `admin.models.manage`. The console shows the same list on
**Models › Providers**, with a button that adds a computer as a provider. A provider whose computer was removed stays, and answers 503.

## Limits

- One core process. The relay is in memory, so a computer can be reached only through the process it polls.
- A request of at most 32 MB.
- Chat completions, completions, embeddings, messages and responses. No image, audio, file or realtime calls.
