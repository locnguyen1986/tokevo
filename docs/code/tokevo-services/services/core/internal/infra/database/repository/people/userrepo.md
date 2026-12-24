# tokevo-services/services/core/internal/infra/database/repository/people/userrepo

## user_repository.go

### `UserGormRepository.List`

- `query := repo.db.WithContext(ctx).Model(&dbschema.User{}).`: An organization's agent is mirrored here as its backing principal; it is not a person and never appears in a people listing. Lookups by id (above) still resolve it, for usage labels.

### `UserGormRepository.RenameServicePrincipal`

RenameServicePrincipal renames an agent's backing row. The predicate keeps it to service_account rows, so a person's name can never be written here, and skips the write when the name is already current.

### `UserGormRepository.Upsert`

- `schemaUser := dbschema.NewSchemaUser(usr)`: Prepare schema model from domain user
- `reloadCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)`: Retrieve the persisted user to capture ID and timestamps Use a background context with timeout for the reload to avoid context cancellation if the client disconnects after the upsert succeeds

### `UserGormRepository.ProvisionByID`

ProvisionByID inserts usr under its caller-supplied primary key, leaving any conflicting row (same id, or same issuer/subject) untouched, then reloads by id so the caller gets the canonical row whether it was just created or already existed. See user.Repository.ProvisionByID for why Core mirrors an Auth account under the Auth user id rather than letting the sequence assign one.
