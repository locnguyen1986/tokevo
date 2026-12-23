# tokevo-services/services/core/internal/domain/platform/platformstatus

## evaluate.go

### `definition`

definition is one feature's identity plus the rule that evaluates it. eval returns whether the feature is enabled and records its checks on the ctx.

### `evalCtx`

evalCtx is the evidence one definition reads, plus what it found.

### `evalCtx.view`

view returns a service's fresh reports, or nil when no pod reported.

### `evalCtx.lookup`

lookup returns a setting; known is false when the service is unobserved. A setting absent from a fresh report (an older image) reads as unset.

### `evalCtx.lower`

lower reads an enum setting the way its service parses it: trimmed and case-insensitive (auth's preview mode, billing's provider name and deployment band, the gateway's rate-limit mode, core's media backend).

### `evalCtx.flag`

flag reads a boolean setting; unset or unparsable reads as false.

### `evalCtx.require`

require records a config check that fails when the setting is unset.

### `evalCtx.want`

want records a config check that only warns when the setting is unset.

### `evalCtx.probe`

probe records a live check from a collector probe.

### `evalCtx.pair`

pair records one of adminconfig's secret comparisons. What "mismatch" means depends on the pair: a shared token pair mismatches when the sides differ, a rotation pair when the next/previous key equals the current one.

### `evalCtx.reporting`

reporting records whether a service has reported recently.

### `evalCtx.unobserved`

unobserved explains why a service has no evidence.

### `evalCtx.strict`

strict is true outside dev, where unsafe switches fail instead of warn.

### `evalCtx.unsafe`

unsafe records a check for a switch that must be off outside dev.

### `Evaluate`

Evaluate turns the evidence into the status snapshot. It never fails: a missing input becomes an "unknown" check, not an error.

### `finish`

finish derives configured / correct / status from the checks.

- `}`: values not listed above need no handling here
- `for _, level := range []Level{LevelFail, LevelWarn, LevelUnknown} {`: A problem outranks the feature's own one-line description of itself.

### `serviceProbes`

serviceProbes names the liveness probe shown on each service card.

### `PublicStatus`

PublicStatus is the unauthenticated summary behind GET /v1/status. It names components and their state only: no settings, versions, pods or check details, so it is safe to serve to anyone (e.g. a status site).

### `PublicComponent`

PublicComponent is one public line item.

### `PublicOperational`

Public statuses, in the vocabulary status pages use.

### `publicComponents`

publicComponents maps each public line item to the services and features whose status it summarises. Only features on the request path belong here: an optional integration being misconfigured is not a public outage.

- `gate     string`: gate, when set, is a feature whose being disabled removes the component: a deployment without billing has no billing to report.

### `Public`

Public projects a snapshot onto the public component list. A component whose services and features are all disabled is omitted.

### `publicStatus`

- `}`: values not listed above need no handling here

## features.go

### `GroupPlatform`

Feature groups, in display order.

### `Groups`

Groups lists the feature groups in display order.

### `pairBillingService`

Names of adminconfig's cross-service comparisons (domain/platform/adminconfig/environment.go).

### `definitions`

definitions is the feature catalog. Each rule reads only reported settings, probes and counts; a setting name is checked against the configuration catalog by the package tests, so a typo cannot silently read as "unset".

- `if !coreKnown {`: Core decides whether the browser is sent to the provider (/v1/auth-config, the token proxy); auth only validates what comes back. Auth validating while core does not offer SSO is a normal preview setup, not a fault.
- `band, _ := c.lower("billing", "TOKEVO_BILLING_DEPLOYMENT_BAND")`: stripegw.ParseBand folds case
- `if !on || !url {`: Boot registers the provider only when both are set; the switch alone (the example env ships it on) registers nothing.

### `evalCtx.billingMode`

billingMode reads core's billing mode the way config.Load does: case does not matter, so "disabled" is DISABLED.

### `signInMethod`

signInMethod reads one switch from the auth service's live sign-in state (which includes console overrides), falling back to unknown without it.

### `toggle`

toggle is a feature that is exactly one boolean setting.

### `setting`

setting is a feature switched by an enum setting, read the way its service parses it (trimmed, case-insensitive): Yes when the value is one of okValues, No for any other value, Unknown when the setting is unset or unreported.

### `perService`

perService is a feature switched by the same setting in every service.

## status.go

Package platformstatus answers "what does this deployment run, and does it run correctly?" for every optional feature and integration of Tokevo.

It is a read-only view over evidence other parts of core already collect: the environment reports every service publishes (adminconfig), a handful of live probes and catalog counts. Evaluate is a pure function of that evidence, so a status can be explained from its inputs and tested without a network. Nothing here is authorization, admission or billing evidence.

### `Status`

Status is a feature's (or the deployment's) overall state.

### `StatusOperational`

- `StatusOperational   Status = "operational"`: enabled, configured, every check passes

### `StatusDegraded`

- `StatusDegraded      Status = "degraded"`: works, with a warning worth reading

### `StatusUnknown`

- `StatusUnknown       Status = "unknown"`: evidence is missing (no fresh report, probe skipped)

### `StatusMisconfigured`

- `StatusMisconfigured Status = "misconfigured"`: enabled but a required setting is missing or wrong

### `StatusFailing`

- `StatusFailing       Status = "failing"`: configured, but a live check fails

### `StatusDisabled`

- `StatusDisabled      Status = "disabled"`: switched off in this deployment

### `severity`

severity orders statuses for "worst of": disabled never wins.

### `Worst`

Worst returns the most severe of the given statuses (operational for none).

### `Tri`

Tri is a yes/no answer that may not be known.

### `Level`

Level is one check's outcome.

### `CheckKind`

CheckKind separates "is it configured" from "does it work".

### `KindConfig`

- `KindConfig CheckKind = "config"`: a setting is present / valid

### `KindLive`

- `KindLive   CheckKind = "live"`: a probe, a peer comparison or stored state

### `Check`

Check is one piece of evidence behind a feature's status.

### `Feature`

Feature is one row of the status page.

### `Feature.Settings`

Settings are the runtime setting names the feature reads, so the console can link to them in the environment view.

### `Probe`

Probe is the result of one live call made while collecting.

### `Probe.Skipped`

Skipped means the probe had no target (e.g. no URL configured).

### `ProbeCoreDatabase`

Probe names the collector fills.

### `CatalogCounts`

CatalogCounts summarises the routable catalog.

### `SignIn`

SignIn mirrors the auth service's sign-in switches (signinsettings.State).

### `Inputs`

Inputs is all the evidence Evaluate reads.

### `Inputs.Reports`

Reports are the observed environment reports of every service.

### `Inputs.Pairs`

Pairs are adminconfig's cross-service secret comparisons, by name.

### `Inputs.ReportsError`

ReportsError is set when the stored reports could not be read at all, so "no report" means the read failed, not that services are silent.

### `Inputs.Catalog`

Catalog, SignIn and OpenBreakers are nil when they could not be read.

### `ServiceStatus`

ServiceStatus summarises one service binary.

### `ServiceStatus.Pods`

Pods reported in the last few minutes; StalePods have gone quiet (restarted away, scaled down or unable to report).

### `Snapshot`

Snapshot is the full platform-admin view.

### `Snapshot.Coverage`

Coverage repeats adminconfig's caveat: only pods that reported in the last hour are evidence; other replicas are not observed.

### `Snapshot.Notices`

Notices are collection problems that make the whole snapshot weaker.

### `reportFreshness`

reportFreshness is how recent a report must be to count as "this pod is up". Every service reports about once a minute, so three minutes tolerates two missed rounds; adminconfig marks a report stale only after an hour, which is right for configuration evidence but too lax for liveness (a pod replaced by a restart would keep counting).

### `Services`

Services in display order.

### `row`

row is one setting as a service's fresh pods report it.

### `serviceView`

serviceView folds a service's fresh pod reports into one lookup. The most recent pod's settings win. Versions and setting drift come only from live pods (or the most recent one when none is live): a pod a rolling deploy replaced keeps a non-stale report for an hour, and counting it would show drift after every deploy.

### `buildViews`

- `evidence := live || first`: Reports are newest first, so a quiet first pod means none is live.

### `row.isSet`

isSet reports whether a setting carries a usable value.
