package contract

import "sync"

var (
	processManifest   []RoutePolicy
	processManifestMu sync.Mutex
)

func recordPolicy(p RoutePolicy) {
	processManifestMu.Lock()
	processManifest = append(processManifest, p)
	processManifestMu.Unlock()
}

func ProcessManifest() []RoutePolicy {
	processManifestMu.Lock()
	defer processManifestMu.Unlock()
	out := make([]RoutePolicy, len(processManifest))
	copy(out, processManifest)
	return out
}

func ResetProcessManifest() {
	processManifestMu.Lock()
	processManifest = nil
	processManifestMu.Unlock()
}
