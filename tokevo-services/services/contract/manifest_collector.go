package contract

import "sync"

// Process-wide route-policy collector.
//
// A Registrar built without an explicit slice writes here, so route files need
// no slice threaded through their constructors. Tests read it to check what an
// HTTP server registered.
var (
	processManifest   []RoutePolicy
	processManifestMu sync.Mutex
)

// recordPolicy appends to the process-wide buffer. It is intentionally
// unexported — call sites should always go through Registrar.Register.
func recordPolicy(p RoutePolicy) {
	processManifestMu.Lock()
	processManifest = append(processManifest, p)
	processManifestMu.Unlock()
}

// ProcessManifest returns a snapshot of every RoutePolicy that has been
// registered through any Registrar built without an explicit slice.
func ProcessManifest() []RoutePolicy {
	processManifestMu.Lock()
	defer processManifestMu.Unlock()
	out := make([]RoutePolicy, len(processManifest))
	copy(out, processManifest)
	return out
}

// ResetProcessManifest clears the buffer. Tests use it; production code
// must not.
func ResetProcessManifest() {
	processManifestMu.Lock()
	processManifest = nil
	processManifestMu.Unlock()
}
