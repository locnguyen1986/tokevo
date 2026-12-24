package prompts

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/promptregistry"
	"tokevo/core/internal/handlers/inference/usagemeta"
)

func TestTheLongestTagIsAValidRequestTag(t *testing.T) {
	tag := promptregistry.Tag("a"+strings.Repeat("z", 47), 99999999)
	normalized, ok := usagemeta.NormalizeTag(tag)
	require.True(t, ok)
	require.Equal(t, tag, normalized)
}
