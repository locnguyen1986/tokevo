# tokevo-services/services/core/internal/handlers/insights/projects

## handler.go

### `Handler.RegisterRouter`

The member view. It needs a member of the organization and no permission, and the service decides what they may see. The other `/v1/usage/active-org` reads answer 403 when the organization shows usage to administrators only. This one leaves out the cost of the whole project instead, because a person's own part says nothing about others.

### `moment`

A day as the end of a window includes that day, as in Analytics.

### `Handler.finish`

Answers a change and records it. A refused change is recorded too.
