package passthrough

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/trafficlimit"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/routing/credentialsource"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/inference"
	middlewares "tokevo/core/internal/middleware"
)

type fakeForwarder struct {
	gotCapture int
	called     bool
	gotBody    string
	gotPath    string
	status     int
	usage      *inference.PassthroughUsage
	returnErr  error
}

func (f *fakeForwarder) ForwardPassthrough(_ context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error) {
	f.called = true
	f.gotCapture = req.CaptureBody
	f.gotBody = string(req.Body)
	f.gotPath = req.Path
	if f.returnErr != nil {
		return 0, nil, f.returnErr
	}
	w.WriteHeader(f.status)
	_, _ = w.Write([]byte("upstream-bytes"))
	return f.status, f.usage, nil
}

func newCtx(body string, capture bool) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if capture {
		middlewares.CaptureRawBody(c)
	}
	return c, rec
}

func passthroughProvider(bool) *domainmodel.Provider {
	return &domainmodel.Provider{ID: 1, PublicID: "prov_x", DisplayName: "X", Metadata: map[string]string{}}
}

func TestHandle_ForwardsRawBodyAndRecordsUsage(t *testing.T) {
	const body = `{"model":"m","unknown":{"a":1}}`
	c, rec := newCtx(body, true)
	fwd := &fakeForwarder{status: http.StatusOK, usage: &inference.PassthroughUsage{Found: true, PromptTokens: 3, CompletionTokens: 4}}

	var recorded int
	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages",
		func(status int, u *inference.PassthroughUsage, ids UsageIdentity) bool {
			recorded++
			if status != http.StatusOK || u.PromptTokens != 3 || u.CompletionTokens != 4 {
				t.Fatalf("recorder got status=%d usage=%+v", status, u)
			}
			if ids.ExecutionID != nil {
				t.Fatalf("execution id = %q with no admission gate wired in", *ids.ExecutionID)
			}
			if ids.ReservationGroupID != nil {
				t.Fatalf("reservation group = %q with no admission gate wired in", *ids.ReservationGroupID)
			}
			return true
		}, Admission{})

	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v, want handled with no error", handled, err)
	}
	if fwd.gotBody != body {
		t.Fatalf("forwarded body differs.\n got: %s\nwant: %s", fwd.gotBody, body)
	}
	if fwd.gotPath != "/messages" {
		t.Fatalf("path: got %q", fwd.gotPath)
	}
	if recorded != 1 {
		t.Fatalf("expected exactly 1 usage record, got %d", recorded)
	}
	if rec.Body.String() != "upstream-bytes" {
		t.Fatalf("client body: got %q", rec.Body.String())
	}
}

func TestHandle_NoRawBodyFailsClosed(t *testing.T) {
	c, _ := newCtx(`{"model":"m"}`, false)
	fwd := &fakeForwarder{status: http.StatusOK}

	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages", nil, Admission{})

	if handled || err != nil {
		t.Fatalf("handled=%v err=%v, want handled=false", handled, err)
	}
	if fwd.called {
		t.Fatal("must not forward when no raw body was captured — that would send an empty body upstream")
	}
}

func TestHandle_NilProviderAndForwarder(t *testing.T) {
	c, _ := newCtx(`{"model":"m"}`, true)
	if handled, _ := Forward(context.Background(), c, nil, passthroughProvider(true), "/messages", nil, Admission{}); handled {
		t.Fatal("nil forwarder must fall through")
	}
	if handled, _ := Forward(context.Background(), c, &fakeForwarder{}, nil, "/messages", nil, Admission{}); handled {
		t.Fatal("nil provider must fall through")
	}
}

func TestHandle_ForwardErrorIsHandledNotFallenThrough(t *testing.T) {
	c, _ := newCtx(`{"model":"m"}`, true)
	fwd := &fakeForwarder{returnErr: errors.New("upstream unreachable")}

	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages", nil, Admission{})

	if !handled {
		t.Fatal("a forward failure must still count as handled")
	}
	if err == nil {
		t.Fatal("expected the forward error to be returned")
	}
}

func TestHandle_NoUsageStillReachesTheRecorderButWritesNoRow(t *testing.T) {
	c, _ := newCtx(`{"model":"m"}`, true)
	fwd := &fakeForwarder{status: http.StatusOK, usage: &inference.PassthroughUsage{Found: false}}

	called, owned := false, true
	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages",
		func(_ int, u *inference.PassthroughUsage, _ UsageIdentity) bool {
			called = true
			if u != nil && u.Found {
				t.Error("the recorder was told usage was found when it was not")
			}
			owned = false
			return owned
		},
		Admission{})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !handled {
		t.Fatal("the forward was served, so it is handled")
	}
	if !called {
		t.Fatal("the recorder must be reached even with no usage reported, or a forward " +
			"whose upstream said nothing about cost leaves its hold standing until the " +
			"finalizer sweeps it")
	}
	if owned {
		t.Fatal("with nothing recorded and no gate, ownership of the reservation must stay " +
			"with Forward's defer")
	}
}

func TestForward_ReturnsForwardErrorSentinel(t *testing.T) {
	c, rec := newCtx(`{"model":"m"}`, true)
	cause := errors.New("upstream unreachable")
	fwd := &fakeForwarder{returnErr: cause}

	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages", nil, Admission{})

	if !handled {
		t.Fatal("a forward failure must still count as handled")
	}
	var fe *ForwardError
	if !errors.As(err, &fe) {
		t.Fatalf("expected a *ForwardError so callers can detect it, got %T: %v", err, err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("ForwardError must unwrap to the cause, got %v", err)
	}
	if !strings.Contains(fe.Error(), "upstream unreachable") {
		t.Fatalf("message should carry the cause, got %q", fe.Error())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("Forward must not write a body on the error path, got %q", rec.Body.String())
	}
}

func TestForwardError_NilSafety(t *testing.T) {
	var nilErr *ForwardError
	if nilErr.Error() == "" {
		t.Fatal("a nil *ForwardError must still format")
	}
	if nilErr.Unwrap() != nil {
		t.Fatal("a nil *ForwardError must unwrap to nil")
	}
	empty := &ForwardError{}
	if empty.Error() == "" || empty.Unwrap() != nil {
		t.Fatalf("empty ForwardError misbehaves: %q / %v", empty.Error(), empty.Unwrap())
	}
}

type failingTokenRepo struct{ tokenusage.Repository }

func (failingTokenRepo) Create(context.Context, *tokenusage.TokenUsage) error {
	return errors.New("token_usage is unavailable")
}

func (failingTokenRepo) CreateBatchWithRollups(context.Context, []*tokenusage.TokenUsage) (int64, error) {
	return 0, errors.New("token_usage is unavailable")
}

type recordingLimitRepo struct {
	usagelimits.Repository

	mu        sync.Mutex
	finalized []string
	amounts   []usagelimits.Amount
	cancelled []string
}

func (r *recordingLimitRepo) FinalizeReservationGroup(
	_ context.Context, groupID string, actual usagelimits.Amount,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finalized = append(r.finalized, groupID)
	r.amounts = append(r.amounts, actual)
	return nil
}

func (r *recordingLimitRepo) CancelReservationGroup(_ context.Context, groupID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancelled = append(r.cancelled, groupID)
	return nil
}

func (r *recordingLimitRepo) cancels() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.cancelled...)
}

func (r *recordingLimitRepo) snapshot() ([]string, []usagelimits.Amount) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.finalized...), append([]usagelimits.Amount(nil), r.amounts...)
}

func TestRecordUsage_ReleasesTheReservationWhenTheRowCannotBeWritten(t *testing.T) {
	tracking := usagetracking.NewService(
		tokenusage.NewService(failingTokenRepo{}), nil, nil, zerolog.Nop())
	limitRepo := &recordingLimitRepo{}
	limits := usagelimits.NewService(limitRepo)

	c, _ := newCtx(`{"model":"m"}`, false)
	group := "grp_passthrough_1"
	RecordUsage(c, tracking, limits, 42, "gpt-5", "openai", http.StatusOK,
		&inference.PassthroughUsage{Found: true, PromptTokens: 11, CompletionTokens: 7},
		UsageIdentity{ReservationGroupID: &group})

	deadline := time.Now().Add(10 * time.Second)
	for {
		groups, amounts := limitRepo.snapshot()
		if len(groups) == 1 {
			if groups[0] != group {
				t.Fatalf("finalized the wrong group: %q", groups[0])
			}
			if amounts[0].TotalTokens != 18 || amounts[0].Requests != 1 {
				t.Fatalf("finalized with %+v, want 1 request and 18 tokens", amounts[0])
			}
			return
		}
		if len(groups) > 1 {
			t.Fatalf("the reservation must be discharged exactly once, got %d", len(groups))
		}
		if time.Now().After(deadline) {
			t.Fatal("the reservation was never released after the token_usage write was lost")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRecordUsage_ReleasesTheReservationWithNoUsageTrackingWiredIn(t *testing.T) {
	limitRepo := &recordingLimitRepo{}
	limits := usagelimits.NewService(limitRepo)

	c, _ := newCtx(`{"model":"m"}`, false)
	group := "grp_no_tracking"
	RecordUsage(c, nil, limits, 42, "gpt-5", "openai", http.StatusOK,
		&inference.PassthroughUsage{Found: true, PromptTokens: 4, CompletionTokens: 6},
		UsageIdentity{ReservationGroupID: &group})

	groups, amounts := limitRepo.snapshot()
	if len(groups) != 1 || groups[0] != group {
		t.Fatalf("expected exactly one finalize of %q, got %v", group, groups)
	}
	if amounts[0].TotalTokens != 10 {
		t.Fatalf("finalized with %d tokens, want the 10 the upstream reported",
			amounts[0].TotalTokens)
	}
}

func TestRecordUsage_AnInconsistentReportFinalizesTheLimitOnTheHeadlineFigures(t *testing.T) {
	cases := map[string]struct {
		usage inference.PassthroughUsage
		want  int
	}{
		"a negative class is clamped, not subtracted": {
			usage: inference.PassthroughUsage{Found: true, Inconsistent: true, Contradiction: "negative completion_tokens",
				PromptTokens: 1000, CompletionTokens: -400, CacheWriteTokens: 50},
			want: 1050,
		},
		"an overlapping cache-read is not summed on top of the prompt it is part of": {
			usage: inference.PassthroughUsage{Found: true, Inconsistent: true, Contradiction: "cached_tokens exceeds prompt_tokens",
				PromptTokens: 100, CompletionTokens: 5, CacheReadTokens: 400},
			want: 105,
		},
		"a consistent report is unchanged: all four classes": {
			usage: inference.PassthroughUsage{Found: true,
				PromptTokens: 4, CompletionTokens: 91, CacheReadTokens: 120000, CacheWriteTokens: 8000},
			want: 128095,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			limitRepo := &recordingLimitRepo{}
			limits := usagelimits.NewService(limitRepo)
			c, _ := newCtx(`{"model":"m"}`, false)
			group := "grp_inconsistent"
			u := tc.usage
			RecordUsage(c, nil, limits, 42, "gpt-5", "openai", http.StatusOK, &u,
				UsageIdentity{ReservationGroupID: &group})

			groups, amounts := limitRepo.snapshot()
			if len(groups) != 1 || groups[0] != group {
				t.Fatalf("expected exactly one finalize of %q, got %v", group, groups)
			}
			if amounts[0].TotalTokens != int64(tc.want) {
				t.Fatalf("finalized with %d tokens, want %d", amounts[0].TotalTokens, tc.want)
			}
		})
	}

	repo := &capturingTokenRepo{}
	tracking := usagetracking.NewService(tokenusage.NewService(repo), nil, nil, zerolog.Nop())
	c, _ := newCtx(`{"model":"m"}`, false)
	RecordUsage(c, tracking, nil, 42, "gpt-5", "openai", http.StatusOK,
		&inference.PassthroughUsage{Found: true, Inconsistent: true, Contradiction: "cached_tokens exceeds prompt_tokens",
			PromptTokens: 100, CompletionTokens: 5, CacheReadTokens: 400},
		UsageIdentity{})
	rows := repo.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected exactly one token_usage row, got %d", len(rows))
	}
	if rows[0].TotalTokens != 105 || rows[0].CacheReadTokens != 400 || rows[0].PromptTokens != 100 {
		t.Fatalf("row = total %d / prompt %d / cache_read %d; want 105 / 100 / 400", rows[0].TotalTokens, rows[0].PromptTokens, rows[0].CacheReadTokens)
	}
}

func TestRecordUsage_NoUsageMeansNoDischarge(t *testing.T) {
	limitRepo := &recordingLimitRepo{}
	limits := usagelimits.NewService(limitRepo)
	c, _ := newCtx(`{"model":"m"}`, false)
	group := "grp_unfound"

	RecordUsage(c, nil, limits, 42, "gpt-5", "openai", http.StatusOK,
		&inference.PassthroughUsage{Found: false}, UsageIdentity{ReservationGroupID: &group})
	RecordUsage(c, nil, limits, 42, "gpt-5", "openai", http.StatusOK,
		nil, UsageIdentity{ReservationGroupID: &group})

	if groups, _ := limitRepo.snapshot(); len(groups) != 0 {
		t.Fatalf("discharged %v for a request the upstream never reported on", groups)
	}
}

func TestRecordUsage_NilLimitServiceIsSafe(t *testing.T) {
	tracking := usagetracking.NewService(
		tokenusage.NewService(failingTokenRepo{}), nil, nil, zerolog.Nop())
	c, _ := newCtx(`{"model":"m"}`, false)
	RecordUsage(c, tracking, nil, 42, "gpt-5", "openai", http.StatusOK,
		&inference.PassthroughUsage{Found: true, PromptTokens: 1},
		UsageIdentity{})
	time.Sleep(1500 * time.Millisecond)
}

func TestParseBodyShape(t *testing.T) {
	i := func(v int64) *int64 { return &v }
	cases := []struct {
		name string
		body string
		want bodyShape
	}{
		{"empty object", `{}`, bodyShape{}},
		{"not json at all", `<xml/>`, bodyShape{}},
		{"a json array is not an object", `[1,2,3]`, bodyShape{}},
		{"an explicit null is absent, not unreadable", `{"max_tokens":null,"n":3}`,
			bodyShape{Choices: 3}},
		{"openai max_tokens", `{"max_tokens":100}`, bodyShape{MaxOutputTokens: i(100)}},
		{"openai max_completion_tokens", `{"max_completion_tokens":200}`,
			bodyShape{MaxOutputTokens: i(200)}},
		{"responses max_output_tokens", `{"max_output_tokens":300}`,
			bodyShape{MaxOutputTokens: i(300)}},
		{"the largest spelling wins", `{"max_tokens":100,"max_output_tokens":900}`,
			bodyShape{MaxOutputTokens: i(900)}},
		{"a non-positive limit is no limit", `{"max_tokens":0}`, bodyShape{}},
		{"n is read", `{"n":4}`, bodyShape{Choices: 4}},
		{"n of one is read as one", `{"n":1}`, bodyShape{Choices: 1}},
		{"a non-positive n is ignored", `{"n":0}`, bodyShape{}},
		{"both", `{"max_tokens":50,"n":3}`, bodyShape{MaxOutputTokens: i(50), Choices: 3}},

		{"a string limit alongside a valid n keeps the n", `{"max_tokens":"512","n":40}`,
			bodyShape{Choices: 40, Unreadable: "max_tokens"}},
		{"a string limit alongside a readable one keeps the readable one",
			`{"max_tokens":"512","max_output_tokens":900}`,
			bodyShape{MaxOutputTokens: i(900), Unreadable: "max_tokens"}},
		{"an unreadable n is reported", `{"n":{"count":4}}`, bodyShape{Unreadable: "n"}},
		{"an unrelated malformed field does not matter", `{"metadata":{"a":[1,"b"]},"n":2}`,
			bodyShape{Choices: 2}},

		{"a later smaller n does not lower the bound", `{"n":40,"n":1}`, bodyShape{Choices: 40}},
		{"an earlier smaller n does not lower it either", `{"n":1,"n":40}`, bodyShape{Choices: 40}},
		{"the largest duplicate limit wins", `{"max_tokens":900,"max_tokens":100}`,
			bodyShape{MaxOutputTokens: i(900)}},
		{"an unreadable duplicate is still reported", `{"n":4,"n":"many"}`,
			bodyShape{Choices: 4, Unreadable: "n"}},

		{"an upper-cased limit is still read", `{"MAX_TOKENS":900}`,
			bodyShape{MaxOutputTokens: i(900)}},
		{"a mixed-case n is still read", `{"N":40}`, bodyShape{Choices: 40}},
		{"mixed case across spellings", `{"Max_Tokens":100,"MaxOutputTokens":0,"max_output_tokens":900}`,
			bodyShape{MaxOutputTokens: i(900)}},

		{"a truncated object is unboundable", `{"n":2,"max_tokens":`,
			bodyShape{Choices: 2, Unreadable: "<malformed body>"}},

		{"a nested n is not this request's n", `{"metadata":{"n":40},"n":2}`,
			bodyShape{Choices: 2}},
		{"a nested limit is not this request's limit",
			`{"tools":[{"max_tokens":9999}],"max_tokens":100}`,
			bodyShape{MaxOutputTokens: i(100)}},

		{"an integral float is read", `{"max_tokens":100.0}`, bodyShape{MaxOutputTokens: i(100)}},
		{"a fractional limit is unreadable", `{"max_tokens":100.5}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"a vanishing exponent cannot buy a one-token bound", `{"max_tokens":1e-400}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"exponent notation is read", `{"max_tokens":1e3}`, bodyShape{MaxOutputTokens: i(1000)}},
		{"a value past int64 is unreadable", `{"max_tokens":1e30}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"a boolean limit is unreadable", `{"max_tokens":true}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"an object limit is unreadable", `{"max_tokens":{"value":5}}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"an array n is unreadable", `{"n":[1,2]}`, bodyShape{Unreadable: "n"}},

		{"a missing close brace is unboundable", `{"n":2`,
			bodyShape{Choices: 2, Unreadable: "<malformed body>"}},
		{"the wrong close delimiter is unboundable", `{"n":2]`,
			bodyShape{Choices: 2, Unreadable: "<malformed body>"}},
		{"trailing content after the object is unboundable", `{"n":2} {"n":40}`,
			bodyShape{Choices: 2, Unreadable: "<malformed body>"}},
		{"trailing junk after the object is unboundable", `{"n":2}garbage`,
			bodyShape{Choices: 2, Unreadable: "<malformed body>"}},
		{"trailing whitespace is fine", "{\"n\":2}\n  \t",
			bodyShape{Choices: 2}},

		{"a long-s key still names max_tokens", "{\"max_tokenſ\":900}",
			bodyShape{MaxOutputTokens: i(900)}},
		{"a kelvin-sign key is not n", "{\"K\":40}", bodyShape{}},

		{"a fraction under float resolution is still a fraction", `{"max_tokens":100.00000000000000001}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"an integer past 2^53 is exact", `{"max_tokens":9007199254740993}`,
			bodyShape{MaxOutputTokens: i(9007199254740993)}},
		{"2^63 overflows and is unreadable, not absent", `{"max_tokens":9223372036854775808}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"MaxInt64 itself is readable", `{"max_tokens":9223372036854775807}`,
			bodyShape{MaxOutputTokens: i(9223372036854775807)}},
		{"an integral float past MaxInt64 is unreadable", `{"max_tokens":1e19}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"a large integral float in range is exact", `{"max_tokens":1e18}`,
			bodyShape{MaxOutputTokens: i(1000000000000000000)}},
		{"an exponent past big.Rat's own limit is unreadable", `{"max_tokens":1e999999999}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"a short exponent big.Rat WOULD evaluate is refused first", `{"max_tokens":1e1000000}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"a tiny short exponent is refused too", `{"max_tokens":1e-1000000}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"an exponent at the bound is evaluated, then rejected for range",
			`{"max_tokens":1e100}`, bodyShape{Unreadable: "max_tokens"}},
		{"an exponent past the bound is refused without evaluating",
			`{"max_tokens":1e101}`, bodyShape{Unreadable: "max_tokens"}},
		{"a zero exponent however spelled is fine", `{"max_tokens":512e0}`,
			bodyShape{MaxOutputTokens: i(512)}},
		{"a signed zero exponent is fine", `{"max_tokens":512e+00}`,
			bodyShape{MaxOutputTokens: i(512)}},
		{"a literal past the length cap is unreadable",
			`{"max_tokens":11111111111111111111111111111111111111111111}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"a negative fraction is unreadable", `{"max_tokens":-5.5}`,
			bodyShape{Unreadable: "max_tokens"}},
		{"a negative integer is no limit", `{"max_tokens":-5}`, bodyShape{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseBodyShape([]byte(tc.body))
			if got.Choices != tc.want.Choices {
				t.Fatalf("choices: got %d want %d", got.Choices, tc.want.Choices)
			}
			if got.Unreadable != tc.want.Unreadable {
				t.Fatalf("unreadable: got %q want %q", got.Unreadable, tc.want.Unreadable)
			}
			switch {
			case tc.want.MaxOutputTokens == nil && got.MaxOutputTokens != nil:
				t.Fatalf("max output: got %d want nil", *got.MaxOutputTokens)
			case tc.want.MaxOutputTokens != nil && got.MaxOutputTokens == nil:
				t.Fatalf("max output: got nil want %d", *tc.want.MaxOutputTokens)
			case tc.want.MaxOutputTokens != nil && *got.MaxOutputTokens != *tc.want.MaxOutputTokens:
				t.Fatalf("max output: got %d want %d", *got.MaxOutputTokens, *tc.want.MaxOutputTokens)
			}
		})
	}
}

func TestLargerLimit(t *testing.T) {
	i := func(v int64) *int64 { return &v }
	deref := func(p *int64) string {
		if p == nil {
			return "nil"
		}
		return strconv.FormatInt(*p, 10)
	}
	cases := []struct {
		name string
		a, b *int64
		want *int64
	}{
		{"neither", nil, nil, nil},
		{"only the caller's", i(100), nil, i(100)},
		{"only the body's", nil, i(900), i(900)},
		{"the body is larger", i(100), i(900), i(900)},
		{"the caller is larger", i(900), i(100), i(900)},
		{"equal", i(500), i(500), i(500)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := largerLimit(tc.a, tc.b)
			if deref(got) != deref(tc.want) {
				t.Fatalf("got %s want %s", deref(got), deref(tc.want))
			}
		})
	}
}

func TestForward_MergesTheBodyShapeIntoTheAdmission(t *testing.T) {
	cases := []struct {
		name           string
		body           string
		callerLimit    *int64
		wantLimit      *int64
		wantChoices    int64
		wantUnreadable string
	}{
		{
			name:        "the caller's smaller spelling does not win",
			body:        `{"max_tokens":100,"max_output_tokens":900,"n":2}`,
			callerLimit: func() *int64 { v := int64(100); return &v }(),
			wantLimit:   func() *int64 { v := int64(900); return &v }(),
			wantChoices: 2,
		},
		{
			name:        "the caller's larger value survives a smaller body",
			body:        `{"max_tokens":50}`,
			callerLimit: func() *int64 { v := int64(4000); return &v }(),
			wantLimit:   func() *int64 { v := int64(4000); return &v }(),
		},
		{
			name:        "nothing declared anywhere stays nil",
			body:        `{"model":"m"}`,
			callerLimit: nil,
			wantLimit:   nil,
		},
		{
			name:           "an unreadable cost field is reported, and the readable ones survive",
			body:           `{"max_tokens":"512","n":7}`,
			callerLimit:    nil,
			wantLimit:      nil,
			wantChoices:    7,
			wantUnreadable: "max_tokens",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got Admission
			restore := captureAdmission(t, &got)
			defer restore()

			c, _ := newCtx(tc.body, true)
			fwd := &fakeForwarder{status: http.StatusOK}
			handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true),
				"/v1/messages", nil, Admission{DeclaredMaxOutputTokens: tc.callerLimit})
			if err != nil || !handled {
				t.Fatalf("handled=%v err=%v", handled, err)
			}

			switch {
			case tc.wantLimit == nil && got.DeclaredMaxOutputTokens != nil:
				t.Fatalf("limit: got %d want nil", *got.DeclaredMaxOutputTokens)
			case tc.wantLimit != nil && got.DeclaredMaxOutputTokens == nil:
				t.Fatalf("limit: got nil want %d", *tc.wantLimit)
			case tc.wantLimit != nil && *got.DeclaredMaxOutputTokens != *tc.wantLimit:
				t.Fatalf("limit: got %d want %d", *got.DeclaredMaxOutputTokens, *tc.wantLimit)
			}
			if got.Choices != tc.wantChoices {
				t.Fatalf("choices: got %d want %d", got.Choices, tc.wantChoices)
			}
			if got.UnreadableCostField != tc.wantUnreadable {
				t.Fatalf("unreadable: got %q want %q", got.UnreadableCostField, tc.wantUnreadable)
			}
			if fwd.gotBody != tc.body {
				t.Fatalf("the body must go out unchanged.\n got: %s\nwant: %s", fwd.gotBody, tc.body)
			}
		})
	}
}

func captureAdmission(t *testing.T, into *Admission) func() {
	t.Helper()
	original := admitForward
	admitForward = func(ctx context.Context, c *gin.Context, path string, adm Admission, body []byte) (creditgate.Ticket, error) {
		*into = adm
		return original(ctx, c, path, adm, body)
	}
	return func() { admitForward = original }
}

func TestForward_CarriesTheUnreadableFieldIntoTheGateRequest(t *testing.T) {
	var got creditgate.Request
	restore := captureGateRequest(t, &got)
	defer restore()

	c, _ := newCtx(`{"max_tokens":"512","n":40}`, true)
	fwd := &fakeForwarder{status: http.StatusOK}
	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true),
		"/v1/messages", nil, Admission{ModelKey: "gpt-5"})
	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}

	if got.Units.Choices != 40 {
		t.Fatalf("the raw n must be priced in full, got %d", got.Units.Choices)
	}
	if !got.RefuseChoicesAboveCap {
		t.Fatal("passthrough cannot reduce n, so it must refuse above the cap rather than clamp")
	}
	if !strings.Contains(got.UnboundableReason, "max_tokens") {
		t.Fatalf("the unreadable field must reach the gate as a reason, got %q", got.UnboundableReason)
	}

	var clean creditgate.Request
	restoreClean := captureGateRequest(t, &clean)
	defer restoreClean()
	c2, _ := newCtx(`{"max_tokens":512,"n":2}`, true)
	if _, err := Forward(context.Background(), c2, &fakeForwarder{status: http.StatusOK},
		passthroughProvider(true), "/v1/messages", nil, Admission{ModelKey: "gpt-5"}); err != nil {
		t.Fatalf("err: %v", err)
	}
	if clean.UnboundableReason != "" {
		t.Fatalf("a body with nothing wrong must carry no reason, got %q", clean.UnboundableReason)
	}
	if clean.Units.MaxOutputTokens == nil || *clean.Units.MaxOutputTokens != 512 {
		t.Fatalf("the declared limit must reach the ceiling units, got %v", clean.Units.MaxOutputTokens)
	}
}

func captureGateRequest(t *testing.T, into *creditgate.Request) func() {
	t.Helper()
	original := admitForward
	admitForward = func(_ context.Context, _ *gin.Context, _ string, adm Admission, body []byte) (creditgate.Ticket, error) {
		*into = forwardGateRequest(adm, body)
		return creditgate.Ticket{}, nil
	}
	return func() { admitForward = original }
}

func TestUnreadableFieldReason(t *testing.T) {
	if got := unreadableFieldReason(""); got != "" {
		t.Fatalf("an absent field must produce no reason, got %q", got)
	}
	if got := unreadableFieldReason("max_tokens"); !strings.Contains(got, "max_tokens") {
		t.Fatalf("the reason must name the field, got %q", got)
	}
}

func TestSafeToEvaluate(t *testing.T) {
	cases := []struct {
		lit  string
		want bool
	}{
		{"512", true},
		{"512.0", true},
		{"-512", true},
		{"1e3", true},
		{"1e-3", true},
		{"512e0", true},
		{"512e+00", true},
		{"512E-0", true},
		{"1e100", true},
		{"1e101", false},
		{"1e-101", false},
		{"1e1000000", false},
		{"1e-1000000", false},
		{"1e999999999", false},
		{"11111111111111111111111111111111111111111111", false},
		{"1111111111111111111", true},
	}
	for _, tc := range cases {
		if got := safeToEvaluate(tc.lit); got != tc.want {
			t.Errorf("safeToEvaluate(%q) = %v, want %v", tc.lit, got, tc.want)
		}
	}
}

func TestAnAbsurdExponentCostsNothing(t *testing.T) {
	body := []byte(`{"max_tokens":1e1000000,"n":1e-1000000}`)

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := 0; i < 1000; i++ {
		shape := parseBodyShape(body)
		if shape.Unreadable == "" {
			t.Fatal("an unevaluable exponent must be reported unreadable")
		}
	}
	runtime.ReadMemStats(&after)

	const budget = 4 << 20
	if used := after.TotalAlloc - before.TotalAlloc; used > budget {
		t.Fatalf("1000 passes allocated %d bytes, over the %d budget — the exponent "+
			"guard is not running before big.Rat", used, budget)
	}
}

func TestForward_ReservationExitFollowsTheTicket(t *testing.T) {
	group := "grp_lattice"
	admitted := creditgate.Ticket{Decision: billingadmission.Decision{
		Attempt: &billingattempt.Attempt{},
		Limit:   billingadmission.LimitReservation{GroupID: &group},
	}}
	bypassed := creditgate.Ticket{Decision: billingadmission.Decision{
		Bypassed: true,
		Limit:    billingadmission.LimitReservation{GroupID: &group},
	}}
	cases := []struct {
		name          string
		ticket        creditgate.Ticket
		fwd           *fakeForwarder
		wantFinalized int
		wantCancelled int
	}{
		{"admitted, upstream reached, no usage: left to the settlement",
			admitted, &fakeForwarder{status: http.StatusBadGateway}, 0, 0},
		{"bypassed, upstream reached, no usage: finalized at the estimate",
			bypassed, &fakeForwarder{status: http.StatusBadGateway}, 1, 0},
		{"admitted, upstream never reached: cancelled",
			admitted, &fakeForwarder{returnErr: errors.New("dial tcp: connection refused")}, 0, 1},
		{"bypassed, upstream never reached: cancelled",
			bypassed, &fakeForwarder{returnErr: errors.New("dial tcp: connection refused")}, 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			original := admitForward
			admitForward = func(context.Context, *gin.Context, string, Admission, []byte) (creditgate.Ticket, error) {
				return tc.ticket, nil
			}
			defer func() { admitForward = original }()

			limitRepo := &recordingLimitRepo{}
			c, _ := newCtx(`{"model":"m"}`, true)
			_, _ = Forward(context.Background(), c, tc.fwd, passthroughProvider(true), "/v1/messages",
				nil, Admission{Limits: usagelimits.NewService(limitRepo), EstimatedInputTokens: 17})

			finalized, amounts := limitRepo.snapshot()
			if len(finalized) != tc.wantFinalized {
				t.Fatalf("finalized %d time(s) (%v), want %d", len(finalized), amounts, tc.wantFinalized)
			}
			if tc.wantFinalized == 1 && (finalized[0] != group || amounts[0].TotalTokens != 17 || amounts[0].Requests != 1) {
				t.Fatalf("finalized %q with %+v, want %q at 1 request and the 17-token estimate",
					finalized[0], amounts[0], group)
			}
			if got := limitRepo.cancels(); len(got) != tc.wantCancelled {
				t.Fatalf("cancelled %d time(s) (%v), want %d", len(got), got, tc.wantCancelled)
			}
		})
	}
}

func TestRecordUsageMissingCountsPreservesOutcome(t *testing.T) {
	for _, status := range []int{200, 502} {
		for _, finish := range []string{"", "stop", "content_filter"} {
			t.Run(strconv.Itoa(status)+"/"+finish, func(t *testing.T) {
				repo := &capturingTokenRepo{}
				tracking := usagetracking.NewService(tokenusage.NewService(repo), nil, nil, zerolog.Nop())
				c, _ := newCtx(`{"model":"m"}`, false)
				owned := RecordUsage(c, tracking, nil, 42, "gpt-5", "openai", status,
					&inference.PassthroughUsage{Found: false, FinishReason: finish}, UsageIdentity{})
				if owned {
					t.Fatal("unknown usage must leave reservation release to producer")
				}
				rows := repo.snapshot()
				if len(rows) != 1 {
					t.Fatalf("request disappeared: %d rows", len(rows))
				}
				row := rows[0]
				if row.UsageReported == nil || *row.UsageReported {
					t.Fatal("missing usage must be explicitly unknown")
				}
				expected := finish
				if expected == "" {
					expected = "usage_not_reported"
				}
				if row.FinishReason == nil || *row.FinishReason != expected {
					t.Fatalf("finish reason lost: %v", row.FinishReason)
				}
				if row.TotalTokens != 0 || !row.EstimatedCostUSD.IsZero() {
					t.Fatal("unknown usage invented consumption")
				}
				if row.Status == nil || int(*row.Status) != status {
					t.Fatal("status lost")
				}
			})
		}
	}
}

func TestTheCapacityLimiterAssertionStillMatches(t *testing.T) {
	var provider any = &inference.InferenceProvider{}
	if _, ok := provider.(interface {
		ReservePassthrough(context.Context, *domainmodel.Provider, *credentialsource.Credential, int64, string) (*credentialsource.Credential, *trafficlimit.Lease, error)
	}); !ok {
		t.Fatal("InferenceProvider no longer satisfies the capacity-limiter assertion in Forward; " +
			"passthrough would stop reserving capacity with nothing failing to compile")
	}
}

func TestUpstreamModelOfPrefersWhatTheProviderSaw(t *testing.T) {
	if got := upstreamModelOf(Admission{ModelKey: "gpt-5", UpstreamModel: "openai/gpt-5-2026"}); got != "openai/gpt-5-2026" {
		t.Fatalf("upstreamModelOf = %q, want the rewritten name", got)
	}
	if got := upstreamModelOf(Admission{ModelKey: "gpt-5"}); got != "gpt-5" {
		t.Fatalf("upstreamModelOf = %q, want the caller's name", got)
	}
	if got := upstreamModelOf(Admission{}); got != "" {
		t.Fatalf("upstreamModelOf = %q, want empty", got)
	}
}

type reservingForwarder struct {
	fakeForwarder
	tokens int64
}

func (r *reservingForwarder) ReservePassthrough(_ context.Context, _ *domainmodel.Provider, cred *credentialsource.Credential, tokens int64, _ string) (*credentialsource.Credential, *trafficlimit.Lease, error) {
	r.tokens = tokens
	return cred, nil, nil
}

func TestForward_SystemOneCapacityReservationIsBounded(t *testing.T) {
	original := admitForward
	admitForward = func(context.Context, *gin.Context, string, Admission, []byte) (creditgate.Ticket, error) {
		return creditgate.Ticket{}, nil
	}
	defer func() { admitForward = original }()

	body := `{"model":"jev/jev-latest","state":"Help! My payouts have been failing for 3 days.","questions":{"is_urgent":{"type":"noul","instructions":"Does this convey urgency?"}}}`
	fwd := &reservingForwarder{fakeForwarder: fakeForwarder{status: http.StatusOK}, tokens: -99}
	c, _ := newCtx(body, true)
	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/systemone", nil, Admission{})
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if fwd.tokens <= int64(len(body)) {
		t.Fatalf("capacity reservation = %d; a System One body must be bounded above its %d bytes, not handed to Acquire as unbounded", fwd.tokens, len(body))
	}

	fwd = &reservingForwarder{fakeForwarder: fakeForwarder{status: http.StatusOK}, tokens: -99}
	c, _ = newCtx(`{"model":"m","messages":[]}`, true)
	_, _ = Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages", nil, Admission{})
	if fwd.tokens != -1 {
		t.Fatalf("a chat body without max_tokens reserved %d, want -1", fwd.tokens)
	}
}

func TestForward_CommittedStreamFailureIsRecordedNotRendered(t *testing.T) {
	c, rec := newCtx(`{"model":"m","stream":true}`, true)
	fwd := &fakeForwarder{returnErr: &inference.CommittedStreamError{Cause: errors.New("upstream went quiet")}}

	var recordedStatus int
	handled, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages",
		func(status int, _ *inference.PassthroughUsage, ids UsageIdentity) bool {
			recordedStatus = status
			if !ids.Stream {
				t.Error("the row should say the request streamed")
			}
			return false
		}, Admission{})

	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v, want handled with nothing left to render", handled, err)
	}
	if recordedStatus != http.StatusBadGateway {
		t.Fatalf("recorded status %d, want the 502 every failed forward records", recordedStatus)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("Forward itself must write nothing; the forwarder already did: %q", rec.Body.String())
	}
}

func TestForward_PassesTheStreamFlag(t *testing.T) {
	for body, want := range map[string]bool{`{"model":"m","stream":true}`: true, `{"model":"m"}`: false} {
		c, _ := newCtx(body, true)
		fwd := &streamFlagForwarder{}
		if _, err := Forward(context.Background(), c, fwd, passthroughProvider(true), "/messages", nil, Admission{}); err != nil {
			t.Fatalf("forward: %v", err)
		}
		if fwd.stream != want {
			t.Fatalf("%s: Stream=%v, want %v", body, fwd.stream, want)
		}
	}
}

type streamFlagForwarder struct{ stream bool }

func (f *streamFlagForwarder) ForwardPassthrough(_ context.Context, w http.ResponseWriter, req inference.PassthroughRequest) (int, *inference.PassthroughUsage, error) {
	f.stream = req.Stream
	w.WriteHeader(http.StatusOK)
	return http.StatusOK, &inference.PassthroughUsage{}, nil
}

func TestUpstreamRequestID_FollowsWhatTheClientSaw(t *testing.T) {
	c, _ := newCtx(`{}`, false)
	c.Set("X-Request-Id", "gw-req-1")
	upstream := http.Header{"Request-Id": {"req_upstream_1"}}

	if got := upstreamRequestIDOf(c, &inference.PassthroughUsage{ResponseHeader: upstream}); got == nil || *got != "req_upstream_1" {
		t.Fatalf("relayed stream: got %v, want the upstream's id it mirrored", got)
	}
	if got := upstreamRequestIDOf(c, &inference.PassthroughUsage{ResponseHeader: upstream, EarlyCommitted: true}); got == nil || *got != "gw-req-1" {
		t.Fatalf("early-committed stream: got %v, want the gateway id it was sent", got)
	}
}
