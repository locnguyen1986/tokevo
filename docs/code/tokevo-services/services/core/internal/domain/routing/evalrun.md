# tokevo-services/services/core/internal/domain/routing/evalrun

## evalrun.go

Package evalrun is what the platform keeps of an evaluation: scores and costs, never prompts or answers. A run advises a person; nothing else in core reads it to decide anything.

### `Run.Prepare`

Checks a run sent by a client and counts every total from the case results, so a stored total always agrees with its cases.

### `Candidate.add`

A case that ended in an error counts against the score and not in the median time. Its cost still counts when there is one: the answer was paid for even when the judge failed.
