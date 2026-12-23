# tokevo-services/services/core/internal/domain/billing/billingroute: tests

## conformance_test.go

Discovery

The conformance check discovers provider-reaching handler packages from the SOURCE TREE, not from the registry. That direction is the whole design: a check driven by the registry can only verify what someone already thought to declare, and the failure mode AT-41 exists to prevent is a route nobody thought about. Discovery finds the code and demands a declaration for it.

### `handlersRoot`

handlersRoot is where the discovery walk starts, relative to this package.

### `registerSite`

registerSite is one route-registration call found in the tree.

### `discovered`

discovered is what the walk found about one handler package.

### `discovered.MutatingRoutes`

MutatingRoutes are the POST/PUT/PATCH registrations. GET and DELETE are excluded deliberately: a read cannot start a generation, and including them would bury the signal under two dozen list endpoints.

### `discovered.Unresolvable`

Unresolvable are registrar calls whose method or path this walk could not constant-fold — `reg.RegisterCatchAll(proxyPath, …)` with a package constant, say, or a method held in a variable.

Recorded rather than skipped, because skipping is fail-OPEN in the exact direction that matters: a provider-reaching package could mount an unclassified billable route through a constant and leave the declared/ registered counts in agreement, so conformance would pass. Making them visible turns "the walk cannot see this" into a reviewable failure instead of silence.

### `mutatingMethods`

mutatingMethods are the http.Method\* selector names that can begin a generation.

### `discoverPackages`

discoverPackages walks root (the handler areas) and reports, per directory under it, whether it imports the provider-reaching client and which mutating routes it registers.

- `if f.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {`: Test files are excluded: a fake inference client in a test must not make its package a producer.
- `var (`: The two registrar entry points have DIFFERENT argument shapes, and conflating them is how a mount goes missing:

  ```text
  Register(method, path, policy, handler, ...)
  RegisterCatchAll(path, policy, handler, ...)
  ```

  Reading Args[0] as a method for both means every RegisterCatchAll fails the http.Method\* match and is silently skipped — so a catch-all mount inside a provider-reaching handler package would never reach the count comparison, and the package would pass conformance with an unclassified billable surface.
- `return true`: Cannot start a generation; correctly ignored.
- `}`: values not listed above need no handling here
- `method = catchAllMethod`: A catch-all answers every verb, so it certainly answers POST. Recorded as ANY rather than dropped: it must be classified.

### `catchAllMethod`

catchAllMethod is the verb recorded for a RegisterCatchAll mount, which accepts every method and therefore accepts the mutating ones.

### `stringArg`

stringArg unquotes a string-literal argument.

### `nonProducingMethods`

nonProducingMethods are the http.Method\* names that cannot begin a customer generation, so a route registered under one needs no billing classification.

AN EXACT ALLOWLIST, not "anything absent from mutatingMethods". The earlier form accepted any selector whose name merely started with "Method" and called it a read, so http.MethodConnect fell into neither MutatingRoutes nor Unresolvable — a provider-reaching route mounted under it would not exist as far as the gate was concerned. Enumerating instead forces a new or unusual verb to be classified deliberately.

The membership test is "can this verb start a generation", not "is this verb safe". DELETE changes state and is still here: starting a generation needs a request that describes the work, and a delete cancels or removes rather than commissioning anything. OPTIONS and TRACE are preflight and echo. CONNECT is deliberately ABSENT — nothing in this repo mounts one, and a tunnel is exactly the kind of surface that should be looked at rather than assumed harmless.

### `methodClass`

methodClass is what the walk concluded about a Register call's method argument.

### `methodNonProducing`

methodNonProducing is a verb that cannot begin a generation; ignore it.

### `methodMutating`

methodMutating is a verb that can; record the route.

### `methodUnknown`

methodUnknown means the walk could not fold the argument, or folded it to a verb nobody has classified. Fail closed.

### `classifyMethod`

classifyMethod resolves a Register call's first argument.

httpAlias is the local name this file binds net/http to, resolved from the import rather than assumed, so a file that imports it as `nethttp` is read correctly and a local variable coincidentally named `http` is not mistaken for the package.

### `httpLocalName`

httpLocalName reports the identifier this file binds net/http to.

### `conformance`

conformance compares discovery against the registry and returns every problem. It takes the discovery result as a parameter so the "prove it goes red" test can feed it a synthetic package (see TestConformance_IsRedOnAnUnclassifiedRoute) instead of having to write a file into the real tree.

- `if len(d.Unresolvable) > 0 && d.ReachesProvider {`: Fail closed before anything else. An unfoldable mount means the counts below are computed from an incomplete picture, so agreement between them proves nothing — and the missing route is exactly the kind this gate exists to catch.
- `if decl.ReachesProvider != d.ReachesProvider {`: A declaration that has gone stale in either direction is worth failing on: "declared not to reach a provider" while importing the client is a classification made against code that has since changed.
- `declaredRoutes := 0`: The package asserts every mutating route it registers is a declared producer, so the counts must agree. A count comparison is used rather than a path comparison because the full path depends on the gin group prefix, which is assembled at run time from router.Group(...) calls — resolving it statically would mean re-implementing the registrar, and a resolver with a bug would fail open.
- `problems = append(problems, billingroute.Validate()...)`: Registry-side problems are reported through the same channel so one failure message covers both halves.

### `isMutating`

- `if method == catchAllMethod {`: A catch-all counts: it answers every verb, so a declaration that classifies one must be able to say so and have it counted against the discovered mount. Without this a correctly-declared catch-all would still fail the count comparison, and the only way to go green would be to stop declaring it — the opposite of what the gate is for.

### `TestConformance_EveryProviderReachingRouteIsClassified`

TestConformance_EveryProviderReachingRouteIsClassified is the CI gate of AT-41. It fails when a handler package can reach a provider and nobody has recorded whether its routes cost money.

- `var reaching int`: Guard the guard: if the walk finds nothing that reaches a provider, the check is vacuous and would pass over a tree with every classification deleted.

### `TestDiscovery_ParsesBothRegistrarArgumentShapes`

TestDiscovery_ParsesBothRegistrarArgumentShapes pins the arg-shape handling the walk depends on.

The registrar has two entry points with the path in DIFFERENT positions — Register(method, path, …) and RegisterCatchAll(path, …). Reading Args[0] as a method for both makes every catch-all fail the http.Method\* match and vanish from discovery, so a catch-all mount in a provider-reaching package would slip past the count comparison. That is a silent hole in a gate whose only job is to not have one.

- `if len(d.MutatingRoutes) != 2 {`: The POST and the catch-all, but not the GET: a read cannot start a generation.
- `if !isMutating(catchAllMethod) {`: And a declared catch-all must be countable, or a correct declaration could never satisfy the count comparison.
- `if len(d.Unresolvable) != 3 {`: The three unclassifiable mounts must be visible, not skipped. Silence there is fail-open: an unclassified billable route mounted through a constant, a variable verb, or an unenumerated http.Method\* would leave the counts in agreement and pass.
- `for _, s := range d.Unresolvable {`: Non-producing verbs must NOT be reported — that distinction is what keeps the fail-closed rule from drowning in false positives and being switched off. DELETE in particular: the repo registers many, and flagging them all would have made this gate unusable.

### `TestClassifyMethodResolvesTheHTTPImport`

TestClassifyMethodResolvesTheHTTPImport pins that the walk trusts the import, not the spelling of the identifier.

- `expr := parse(t, "package p\nvar v = http.MethodPost\n").Decls[0].(*ast.GenDecl).`: With no net/http import, `http.MethodPost` cannot be the stdlib constant, so it must fail closed rather than be read as a POST.

### `TestConformance_IsRedOnAnUnclassifiedRoute`

TestConformance_IsRedOnAnUnclassifiedRoute proves the gate actually bites, by feeding it a package that reaches a provider and is absent from the registry.

Proving this matters more than it looks: a conformance check that silently passes is worse than none, because it is evidence that a review will trust. The synthetic package is fed through the same conformance() the real test uses, so what is proven is the production check and not a copy of it.

- `found := map[string]discovered{`: A brand-new inference handler package, exactly as a contributor would add it: it imports the provider client and mounts a POST.

### `TestConformance_IsRedOnANewRouteInADeclaredPackage`

TestConformance_IsRedOnAnUncllassifiedRouteInAKnownPackage covers the other half: a new POST added to a package that IS declared. That is the more likely regression — nobody adds a handler package often, but adding a route to handlers/inference/chat is a normal afternoon.

### `TestRegistry_IsInternallyConsistent`

TestRegistry_IsInternallyConsistent runs the registry's own rules with no discovery involved, so a registry problem is reported separately from a discovery problem.

### `TestRegistry_MustLookupPanicsOnAnUnknownRoute`

TestRegistry_MustLookupPanicsOnAnUnknownRoute pins the boot-time behaviour. The zero Classification is the most PERMISSIVE possible answer (no admission, no charge), so returning it for an unknown route would let unmetered spend boot cleanly.

### `TestRegistry_KnownRoutesResolve`

TestRegistry_KnownRoutesResolve pins the inference routes.

### `TestRegistry_OTLPIsUsageOnly`

TestRegistry_OTLPIsUsageOnly pins the OTLP classification explicitly, because "OTLP = usage-only" is the one classification the table states as a value rather than as a rule.
