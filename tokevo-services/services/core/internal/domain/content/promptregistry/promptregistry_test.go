package promptregistry

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVariables(t *testing.T) {
	require.Equal(t, []string{"company", "tone"}, Variables(`Help {{company}} in a {{ tone }} tone, {{company}}. Not {{1}}, {x} or {{a b}}.`))
	require.Empty(t, Variables("nothing"))
}

func TestCreateRefusesBadInput(t *testing.T) {
	service := NewService(nil)
	for name, in := range map[string][3]string{
		"capital letters": {"Support", "", "x"},
		"a slash":         {"a/b", "", "x"},
		"a long name":     {strings.Repeat("a", 49), "", "x"},
		"no text":         {"a", "", " \n"},
		"long text":       {"a", "", strings.Repeat("x", MaxTextBytes+1)},
		"a zero byte":     {"a", "", "x\x00"},
		"a long summary":  {"a", strings.Repeat("d", 301), "x"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.Create(context.Background(), 1, in[0], in[1], Draft{Text: in[2]})
			require.ErrorIs(t, err, ErrInvalid)
		})
	}
}
