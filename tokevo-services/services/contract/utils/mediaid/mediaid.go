package mediaid

import (
	"crypto/rand"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// New returns a jan_* ULID string.
func New() string {
	id := ulid.MustNew(ulid.Timestamp(time.Now()), rand.Reader)
	return "jan_" + strings.ToLower(id.String())
}
