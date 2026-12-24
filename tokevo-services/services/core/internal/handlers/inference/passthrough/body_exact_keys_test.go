package passthrough

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/inference"
)

// requestRecorder keeps the request a forward sent.
type requestRecorder struct{ got inference.PassthroughRequest }

func (f *requestRecorder) ForwardPassthrough(_ context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error) {
	f.got = req
	w.WriteHeader(http.StatusOK)
	return http.StatusOK, &inference.PassthroughUsage{}, nil
}

// providerView reads a forwarded body as a provider's own parser does: exact
// keys, the last occurrence of a duplicate.
func providerView(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var view map[string]any
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatalf("forwarded body is not a JSON object: %v: %s", err, body)
	}
	return view
}

// Whatever a caller does with key case, duplicates, escapes or nesting, a body
// the provider streams always asks for usage, and a body it does not stream is
// forwarded with only its model changed.
func TestForward_StreamsAreAlwaysMetered(t *testing.T) {
	const forced = `"stream_options":{"include_usage":true}`
	for _, tc := range []struct{ body, want string }{
		{`{"model":"m","stream":true,"stream_options":{"Include_Usage":true}}`, `{"model":"up","stream":true,` + forced + `}`},
		{`{"model":"m","\u0073tream":true}`, `{"model":"up","\u0073tream":true,` + forced + `}`},
		{`{"model":"m","stream":true,"stream\u005foptions":{"include_usage":false}}`, `{"model":"up","stream":true,"stream\u005foptions":{"include_usage":true}}`},
		{`{"model":"m","stream":false,"stream":true}`, `{"model":"up","stream":false,"stream":true,` + forced + `}`},
		{`{"model":"m","stream":true,"stream":false}`, `{"model":"up","stream":true,"stream":false,` + forced + `}`},
		{`{"model":"m","stream":true,"x":{"stream":false,"stream_options":{"include_usage":true}}}`,
			`{"model":"up","stream":true,"x":{"stream":false,"stream_options":{"include_usage":true}},` + forced + `}`},
		{"{ \"model\" : \"m\" ,\n\t\"stream\" : true }", "{ \"model\" : \"up\" ,\n\t\"stream\" : true ," + forced + "}"},
		// Not a stream to the provider: nothing is added.
		{`{"model":"m","stream":false,"stream_options":"odd"}`, `{"model":"up","stream":false,"stream_options":"odd"}`},
		{`{"model":"m","x":{"stream":true}}`, `{"model":"up","x":{"stream":true}}`},
		{`{"model":"m","stream":null}`, `{"model":"up","stream":null}`},
		{`{"\u006dodel":"m"}`, `{"\u006dodel":"up"}`},
	} {
		c, _ := newCtx(tc.body, true)
		fwd := &requestRecorder{}
		handled, err := Forward(c.Request.Context(), c, fwd, &domainmodel.Provider{}, "/chat/completions", nil,
			Admission{UpstreamModel: "up", EnsureStreamUsage: true})
		if !handled || err != nil {
			t.Fatalf("%s: handled=%v err=%v", tc.body, handled, err)
		}
		if got := string(fwd.got.Body); got != tc.want {
			t.Errorf("%s\n got %s\nwant %s", tc.body, got, tc.want)
		}
		view := providerView(t, fwd.got.Body)
		if view["stream"] == true {
			if opts, _ := view["stream_options"].(map[string]any); opts["include_usage"] != true {
				t.Errorf("%s: the provider would stream without reporting usage: %s", tc.body, fwd.got.Body)
			}
		}
		if want := view["stream"] == true; fwd.got.Stream != want {
			t.Errorf("%s: Stream = %v, the provider reads %v", tc.body, fwd.got.Stream, want)
		}
		if view["model"] != "up" {
			t.Errorf("%s: the provider would serve %v", tc.body, view["model"])
		}
	}
}

// A lenient provider reads these as true and would stream with no usage.
func TestForward_RefusesAStreamThatIsNotABoolean(t *testing.T) {
	for _, value := range []string{`"true"`, `1`, `[]`, `{}`} {
		body := `{"model":"m","stream":` + value + `}`
		c, _ := newCtx(body, true)
		fwd := &requestRecorder{}
		if _, err := Forward(c.Request.Context(), c, fwd, &domainmodel.Provider{}, "/chat/completions", nil,
			Admission{UpstreamModel: "up", EnsureStreamUsage: true}); err == nil || fwd.got.Body != nil {
			t.Fatalf("%s: forwarded %s, err %v", body, fwd.got.Body, err)
		}
	}
}

// A provider that folds key case would read these instead of the real key.
func TestForward_RefusesLookAlikeKeys(t *testing.T) {
	for _, body := range []string{
		`{"model":"cheap","Model":"dear"}`, `{"MODEL":"dear"}`,
		`{"model":"m","stream":false,"Stream":true}`, `{"model":"m","\u017ftream":true}`,
		`{"model":"m","stream":true,"Stream_Options":{}}`,
	} {
		for _, metered := range []bool{true, false} {
			c, _ := newCtx(body, true)
			fwd := &requestRecorder{}
			if _, err := Forward(c.Request.Context(), c, fwd, &domainmodel.Provider{}, "/chat/completions", nil,
				Admission{UpstreamModel: "up", EnsureStreamUsage: metered}); err == nil || fwd.got.Body != nil {
				t.Fatalf("%s: forwarded %s, err %v", body, fwd.got.Body, err)
			}
		}
	}
}

func TestModelOfRequest_ReadsTheLastExactKey(t *testing.T) {
	for body, want := range map[string]string{
		`{"model":"a","Model":"b"}`:                  "a",
		`{"MODEL":"b"}`:                              "",
		`{"model":"a","model":"b"}`:                  "b",
		`{"model":"a","\u006dodel":"b"}`:             "b",
		`{"model":"a","model":7}`:                    "",
		`{"x":{"model":"nested"},"model":"a","n":1}`: "a",
	} {
		if got := ModelOfRequest(nil, []byte(body)); got != want {
			t.Errorf("%s: model %q, want %q", body, got, want)
		}
	}
}

// repeatedKeys is a body of about size bytes made of n repeated members.
func repeatedKeys(member string, n int) []byte {
	return []byte(`{"stream":true,` + strings.Repeat(member+",", n) + `"end":0}`)
}

// The rewrite is linear: a body of many repeated keys costs what its size
// costs. The bound is far above a linear pass and far below a quadratic one
// (minutes at this size).
func TestRewriteBody_ManyRepeatedKeysStayLinear(t *testing.T) {
	for _, member := range []string{`"model":"a"`, `"stream_options":{}`} {
		raw := repeatedKeys(member, 200_000)
		start := time.Now()
		out, err := RewriteBody(raw, "upstream", true)
		if err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Fatalf("%s: %d bytes took %s", member, len(raw), took)
		}
		if !json.Valid(out) || strings.Contains(string(out), member+",") {
			t.Fatalf("%s: not every occurrence was rewritten", member)
		}
	}
}

func BenchmarkRewriteBodyRepeatedModel(b *testing.B) {
	for _, n := range []int{5_000, 40_000, 320_000} {
		raw := repeatedKeys(`"model":"a"`, n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				if _, err := RewriteBody(raw, "upstream", true); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
