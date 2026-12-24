# tokevo-services/services/contract/serviceaccount

## name.go

Package serviceaccount holds the agent (service account) facts more than one service checks: today, the shape of an agent's display name.

### `namePattern`

namePattern mirrors auth's serviceaccount name rule (the schema's ck_service_accounts_name): lowercase letters, digits and inner hyphens, 3–40 characters.

### `ValidName`

ValidName reports whether s is an agent name auth could have issued. The name is a display label carried on the delegation JWT; a value that fails this check is dropped, never shown.

## names.go

### `PrincipalName`

PrincipalName is one agent's backing principal in auth's service-principal directory. OrganizationID and Deleted let core check a budget's target agent belongs to the acting organization; older auth builds omit them, so a zero OrganizationID means "unknown", never "no organization".
