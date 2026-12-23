# tokevo-services/services/core/internal/infra/database/repository/insights/requestpromptrepo

## repository.go

Package requestpromptrepo stages request prompts for the session summariser, which adopts them once their session row exists.

### `Repository.StagePrompts`

StagePrompts inserts captures in one statement; a replayed event id stores nothing.
