# tokevo-services/services/core/internal/domain/routing/computer

## computer.go

Package computer lets a machine that core cannot reach serve its local models. The machine asks for work and streams each answer back. A registered computer gets no traffic: a platform administrator first adds a provider with its `BaseURL`.

### `Service.Register`

A known name needs the secret of the first registration. Without that check a stolen API key could take the place of a computer that everyone's prompts already go to.

### `Service.Next`

`last_seen_at` is written at most once a minute. Whether a computer is online comes from the relay's memory.

### `Service.authenticate`

One answer for an unknown computer, another person's computer and a wrong secret, so nothing can be learned about computers of other people.

## relay.go

### `Job`

One request for a computer to run against its local model server.

### `Stream`

The body of an answer that can be given a time limit for the next read.

### `Relay`

Pairs a request of the inference provider with a waiting call of the computer. All state is in memory: a restart drops the waiting requests, and the computers ask again within seconds.

### `line`

The meeting point of one computer. The channel has no buffer, so a job is only ever handed to a caller that is there to take it.

### `line.left`

Runs when a call of the computer ends. When it broke off and was the last one, the computer counts as away at once, so a request does not wait out `queueFor` for a machine that was just closed.

### `Relay.RoundTrip`

- `refusal(req, "computer_offline", …)`: An answer and not an error, so the caller sees why, and a 503 starts a fallback.
- `job.taken`: Closed when the upload with the answer arrives. From then on only the read limits in `readHead` count, because a local model may think for minutes before its first word.
- The job leaves the map when its answer starts, so one job can be answered once.

### `Relay.answer`

Runs inside the computer's upload call and copies the body into the response. Returning ends that call, which tells the computer to stop.

- `context.AfterFunc(job.ctx, …)`: The caller has gone while the computer is silent. Ending the pending read frees the handler.
- `pw.CloseWithError(err)`: An upload that breaks off reaches the caller as an error, not as the end of the answer.

### `readHead`

The computer sends an empty line every ten seconds until its model answers. `silentFor` ends a call whose computer lost its network without closing the connection. After the head there is no limit, because a model can pause in the middle of an answer.

### `response`

Only the content type and `Retry-After` of the local server are passed on. A computer must not set cookies or other headers on Tokevo's answer.
