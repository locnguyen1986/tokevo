# tokevo-services/services/core/internal/infra/database/dbschema

## admin_config.go

### `AdminConfig`

AdminConfig is the GORM schema for the admin_config table.

### `AdminConfig.TableName`

TableName specifies the table name for AdminConfig.

### `AdminConfig.EtoD`

EtoD converts entity (database schema) to domain model.

### `NewSchemaAdminConfig`

NewSchemaAdminConfig converts domain model to entity (database schema).

## auth_sync_outbox.go

### `AuthSyncOutbox`

AuthSyncOutbox is the durable queue of membership/tenancy facts core must deliver to the auth service (the single RBAC writer). Rows are appended by business flows and drained oldest-first by the dispatcher job; dispatched rows keep last_error when auth permanently rejected the event.

### `AuthSyncOutbox.TableName`

TableName returns the table name for AuthSyncOutbox.

### `AuthSyncOutbox.EtoD`

EtoD converts database schema to domain Event (Entity to Domain).

## billing_attempt.go

The billing tables are deliberately NOT registered with database.RegisterSchemaForAutoMigrate.

That registry feeds cmd/gormgen and, historically, GORM's AutoMigrate. Letting GORM derive DDL for these tables would silently drop everything that makes them safe: the schema's CHECK constraints (the projection of SettlementMoney.Validate that no writer can bypass), its immutability and fence-monotonicity triggers, and the partial indexes each sweeper depends on. GORM tags cannot express any of those, so a generated schema would look correct and enforce nothing.

These structs exist only as row mappers for the hand-written migrations. The migration is the schema; this is the reader.

### `BillingAttempt`

BillingAttempt maps billing_attempts (ADR-0002 §3).

### `BillingAttempt.UsageUserID`

Analytics attribution for the settle transaction's token_usage row. See the note on billingattempt.Attempt: they exist so a FINALIZER settlement is attributable, and no money decision reads them.

### `BillingAttempt.TableName`

TableName returns the table name for BillingAttempt.

### `BillingAttempt.EtoD`

EtoD converts the row to the domain entity.

### `DtoEBillingAttempt`

DtoE converts the domain entity to a row.

### `BillingAttemptProvider`

BillingAttemptProvider maps billing_attempt_providers (AT-13 child records).

### `BillingAttemptProvider.CallLeaseUntil`

CallLeaseUntil and CallOwner are the lease that makes resuming an unresolved provider call winner-only. See the domain field for why the deadline lives on the row rather than being computed by each reader.

### `BillingAttemptProvider.TableName`

TableName returns the table name for BillingAttemptProvider.

### `BillingAttemptProvider.EtoD`

EtoD converts the row to the domain child entity.

### `uintPtr`

uintPtr and int64Ptr widen and narrow the nullable organization id between the analytics table's int64 and the admission side's uint.

A nil stays nil, deliberately: token_usage.organization_id is nullable and an unattributed row is a real state — a personal-scope request — rather than a zero org.

## billing_charge_outbox.go

### `BillingChargeOutbox`

BillingChargeOutbox maps billing_charge_outbox (ADR-0002 AT-19).

It is NOT registered for AutoMigrate, for the reason billing_attempt.go gives: the schema carries the envelope-immutability trigger, the delivered-XOR-dead-lettered CHECK and the claim-pair CHECK, none of which a GORM tag can express. The migration is the schema; this is the reader.

### `BillingChargeOutbox.Envelope`

Envelope is the AT-19c payload, stored whole. jsonb rather than a column per field because the wire shape is the unit of immutability (AT-I11a): a column set invites a later migration to add a field, and a field added after the envelope was written is a field the delivered message did not carry.

### `BillingChargeOutbox.TableName`

TableName returns the table name.

### `BillingChargeOutbox.EtoD`

EtoD converts the row to the domain entity.

A STORED ENVELOPE THAT WILL NOT DECODE IS AN ERROR, not an empty payload. The dispatcher validates what it is about to send and dead-letters a malformed row (which is right — the row is immutable, so every retry produces the identical refusal), and an empty envelope would reach that check as a DIFFERENT fault: "this envelope is missing every field" rather than "this envelope cannot be read". The first sends an operator looking for a settlement bug; the second tells them the row is corrupt.

## billing_outbox.go

### `BillingOutbox`

BillingOutbox maps billing_outbox (org lifecycle facts).

As with the attempt tables, this is deliberately NOT registered for AutoMigrate: the schema owns the kind CHECK, the per-subject version uniqueness constraint and the monotonicity trigger, none of which a GORM tag can express.

### `BillingOutbox.TableName`

TableName returns the table name for BillingOutbox.

### `BillingOutbox.EtoD`

EtoD converts the row to the domain event.

## billing_overage_breaker.go

### `BillingOverageBreaker`

BillingOverageBreaker maps billing_overage_breakers (ADR-0001 AZ-29).

As with the attempt tables, this is deliberately NOT registered for AutoMigrate: the schema owns the composite primary key, the key-not-blank and cleared-attribution CHECKs and the write-once trigger on tripped_at, none of which a GORM tag can express — and every one of which is there so a repair command cannot route around it.

### `BillingOverageBreaker.TableName`

TableName returns the table name.

### `BillingOverageBreaker.EtoD`

EtoD converts the row to the domain state.

## billing_settlement.go

The settlement tables are deliberately NOT registered with database.RegisterSchemaForAutoMigrate, for the reason billing_attempt.go already states: letting GORM derive DDL for them would silently drop everything that makes them safe. The schema's CHECK set is the projection of SettlementMoney.Validate that no writer can bypass, and the schema's are the envelope-immutability trigger, the delivered-XOR-dead-lettered rule and the append-only repair log. GORM tags cannot express any of those, so a generated schema would look correct and enforce nothing.

These structs exist only as row mappers for the hand-written migrations. The migration is the schema; this is the reader.

### `BillingSettlementResolution`

BillingSettlementResolution maps billing_settlement_resolutions (ADR-0002 AT-18). Written by the settle transaction, immutable thereafter (AT-38).

### `BillingSettlementResolution.RatedActual`

The four AT-27 money meanings. All numeric(24,12); the three loss columns are NULLABLE because AT-I7 makes exactly one of them meaningful and the others' absence is the discriminator, not a zero.

### `BillingSettlementResolution.TableName`

TableName returns the table name.

### `BillingSettlementResolution.EtoD`

EtoD converts the row to the domain entity.

- `LossAmount:    orZero(e.LossAmount),`: A NULL loss column reads back as the zero amount, which is exactly what the domain means by it: AT-I7 makes the KIND the discriminator, so the two unused amounts are meaningless rather than zero-valued, and a consumer that switched on the kind never looks at them.

### `DtoEBillingSettlementResolution`

DtoEBillingSettlementResolution converts the domain entity to a row.

The three loss amounts are written as NULL unless their KIND selects them. Writing a zero instead would violate AT-I7's exclusivity CHECK — which is the point of the CHECK: "exactly one populated, consistent with the kind" is not expressible if the unused ones are present-and-zero.

- `}`: LossNone carries no amount

### `BillingShadowObservation`

BillingShadowObservation maps billing_shadow_observations (AT-4).

### `BillingShadowObservation.TableName`

TableName returns the table name.

### `DtoEBillingShadowObservation`

DtoEBillingShadowObservation converts the domain entity to a row.

### `BillingSettlementRepair`

BillingSettlementRepair maps billing_settlement_repairs: the append-only audit of the operator verbs.

### `BillingSettlementRepair.TableName`

TableName returns the table name.

### `BillingReconcileWatermark`

BillingReconcileWatermark maps the singleton reconciliation cursor.

### `BillingReconcileWatermark.TableName`

TableName returns the table name.

### `orZero`

orZero renders a NULL numeric as the zero amount.

### `BillingBreakerWork`

BillingBreakerWork maps billing_breaker_work: the AZ-29 trips a settlement owed for provider interactions that did not serve their request (AT-14).

The row is committed WITH the settlement and discharged after it, so neither the customer's authorization nor the settle transaction depends on the breaker store being reachable.

### `BillingBreakerWork.TableName`

TableName returns the table name.

## domain_mapping.go

### `DomainMapping`

DomainMapping is the GORM schema for the domain_mappings table.

### `DomainMapping.TableName`

TableName specifies the fully-qualified table name for DomainMapping.

### `DomainMapping.EtoD`

EtoD converts the GORM schema to the domain entity.

### `NewSchemaDomainMapping`

NewSchemaDomainMapping converts a domain entity to the GORM schema.

## invite_request.go

### `InviteRequest`

InviteRequest represents the database schema for invite requests

### `InviteRequest.TableName`

TableName returns the table name for invite requests

### `NewSchemaInviteRequest`

NewSchemaInviteRequest converts a domain InviteRequest to database schema

### `InviteRequest.EtoD`

EtoD converts the database schema to domain InviteRequest (Entity to Domain)

## media_object.go

### `MediaObject`

MediaObject represents the persisted media metadata.

### `MediaObject.TableName`

TableName specifies the table name for MediaObject

### `MediaObject.EtoD`

EtoD converts database schema to domain media object (Entity to Domain)

### `MediaObjectDtoE`

MediaObjectDtoE converts domain media object to database schema (Domain to Entity)

## model_alias.go

### `ModelAlias`

ModelAlias is the GORM schema for model_aliases: one client-visible second name per catalog model. Both columns are unique so a model has at most one alias and an alias names exactly one model.

## model_catalog.go

### `ModelCatalog.OrganizationID`

OrganizationID is nullable — NULL means platform-wide, inherited from the parent Provider (see dbschema/provider.go's OrganizationID doc).

### `ModelCatalog.PublicID`

- `` PublicID            string         `gorm:"size:64;not null;uniqueIndex:model_catalogs_public_id_unique"` ``: globally unique — organization_id is vestigial (platform-wide), see migration 000052

### `ModelCatalog.SupportsImages`

Capabilities (moved from provider_model)

### `ModelCatalog.SupportsInstruct`

- `` SupportsInstruct   *bool  `gorm:"not null;default:false;index"` ``: Model can use an instruct backup

### `ModelCatalog.SupportsBrowser`

- `` SupportsBrowser    *bool  `gorm:"not null;default:false;index"` ``: Model supports browser/web browsing

### `ModelCatalog.Lifecycle`

Lifecycle: NewSchemaModelCatalog leaves it empty, so a struct Updates skips it. ModelCatalogRepository.Create sets it only from an explicit domain value (otherwise the column default, draft, applies), and SetLifecycle changes it afterwards.

## model_sell_price.go

### `ModelSellPrice`

ModelSellPrice is one append-only sell-price version of a model: the model's default when ProviderModelID is nil, or one offering's override.

### `ModelSellPrice.OrganizationID`

OrganizationID is reserved for per-organization price books; a check constraint keeps it NULL, and nothing writes it.

### `NewSchemaModelSellPrice`

NewSchemaModelSellPrice converts a domain sell-price version.

### `ModelSellPrice.EtoD`

EtoD converts the row to its domain sell-price version.

## offering_cost.go

### `OfferingCost`

OfferingCost is one append-only cost version of an offering. It has no updated_at or deleted_at: a version is closed by setting SupersededAt, never edited or deleted.

### `NewSchemaOfferingCost`

NewSchemaOfferingCost converts a domain cost version.

### `OfferingCost.EtoD`

EtoD converts the row to its domain cost version.

## organization.go

### `StringSliceJSON`

StringSliceJSON stores a string slice as JSONB.

### `FeatureMapJSON`

FeatureMapJSON stores a feature key -> enabled map as JSONB.

### `Organization.OwnerID`

OwnerID is the org's single owner. Nullable: the FK is ON DELETE SET NULL, so deleting the owning user orphans the org rather than cascading it away — recoverable via the platform owner-assignment endpoint.

### `Organization.IsPersonal`

IsPersonal marks the D2 auto-provisioned personal org ( billing subject contract PP-8). Partial unique index uq_organizations_personal_owner enforces one per owner (PP-4).

### `OrganizationMember.DisabledAt`

DisabledAt / DisabledBy: per-organization disable.

## provider.go

### `Provider.OrganizationID`

OrganizationID is nullable — NULL means platform-wide (no owning org). Providers are a platform-admin-only resource (see admin_provider_route.go); this column is a leftover from migration the schema's per-org-scoping experiment, which never shipped.

### `NewSchemaProvider`

- `category := string(p.Category)`: Default category to LLM for backward compatibility

### `orgIDToPtr`

orgIDToPtr/orgIDFromPtr convert between the domain's uint (0 = platform- wide) and the nullable DB column (NULL = platform-wide) — see Provider's OrganizationID doc comment.

### `Provider.EtoD`

EtoD converts a database provider into its domain representation.

- `category := domainmodel.ProviderCategoryLLM`: Default category to LLM for backward compatibility

## provider_discovered_model.go

### `ProviderDiscoveredModel`

ProviderDiscoveredModel is one upstream model a provider's sync listed. It is never routable.

### `NewSchemaProviderDiscoveredModel`

NewSchemaProviderDiscoveredModel converts a domain discovered model. A nil reported price or limits stays NULL.

### `ProviderDiscoveredModel.EtoD`

EtoD converts the row to its domain discovered model.

### `nullableJSON`

nullableJSON marshals v, or returns nil (SQL NULL) for a nil pointer.

### `isJSONValue`

isJSONValue reports whether a jsonb column holds a value other than SQL NULL or JSON null.

## provider_model.go

### `ProviderModel.OrganizationID`

OrganizationID is nullable — NULL means platform-wide, inherited from the parent Provider (see dbschema/provider.go's OrganizationID doc).

### `ProviderModel.RoutePosition`

The offering columns are mapped for reads only. NewSchemaProviderModel leaves them zero, so Create takes NULL or the column default and a struct Updates skips them; the dedicated repository methods are their only writers.

### `ProviderModel.LastMissListedAt`

LastMissListedAt is the listing time of the last missed sync applied.

### `ProviderModel.EtoD`

EtoD converts a database provider model into its domain representation.

## team.go

### `Team`

Team mirrors {{SCHEMA}}.teams.

Not the dropped pm_teams: this is an organization's grouping of its own members. See the team domain package for why the distinction matters.

uq_teams_org_slug is deliberately NOT declared as a GORM uniqueIndex tag. The schema creates it PARTIAL (`WHERE archived_at IS NULL`) so an archived team releases its name; a GORM tag would describe a full unique index and auto-migrate could add a second, stricter one alongside it. Migrations own the DDL here (R6).

### `Team.OwnerID`

OwnerID / CreatedBy are nullable: both FKs are ON DELETE SET NULL, so deleting the user orphans the team rather than cascading it away.

No index tag on owner_id: the schema creates none, and nothing queries teams BY owner (the org-leave cascade lists an org's teams and compares in Go). Migrations are the schema source of truth here, so a tag describing an index that does not exist is just misleading.

### `Team.ParentTeamID`

Hierarchy. No uniqueIndex tag for uq_teams_parent_slug either: it is partial and uses COALESCE, which GORM cannot describe.

### `TeamDtoE`

DtoE converts a domain team to its row. CreatedAt/UpdatedAt are left to GORM's autoCreateTime/autoUpdateTime.

### `TeamKind`

TeamKind mirrors {{SCHEMA}}.team_kinds: the table-driven label a team carries. organization_id NULL is a system kind.

### `TeamMember`

TeamMember mirrors {{SCHEMA}}.team_members.

## user.go

### `User`

User represents the persisted user schema tied to an external identity provider.

### `NewSchemaUser`

NewSchemaUser converts a domain user into a schema instance.

### `User.EtoD`

EtoD converts a schema user back to the domain representation.
