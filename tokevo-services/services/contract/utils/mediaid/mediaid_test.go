package mediaid

import (
	"strings"
	"sync"
	"testing"

	"github.com/oklog/ulid/v2"
)

func TestConcurrentIDsAreUniqueAndValid(t *testing.T) {
	identifiers := make(chan string, 256)
	var workers sync.WaitGroup
	for attempt := 0; attempt < cap(identifiers); attempt++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			identifiers <- New()
		}()
	}
	workers.Wait()
	close(identifiers)
	seen := make(map[string]bool)
	for identifier := range identifiers {
		id, prefixed := strings.CutPrefix(identifier, "jan_")
		if _, err := ulid.Parse(id); seen[identifier] || !prefixed || err != nil {
			t.Fatalf("invalid or duplicate ID %q", identifier)
		}
		seen[identifier] = true
	}
}
