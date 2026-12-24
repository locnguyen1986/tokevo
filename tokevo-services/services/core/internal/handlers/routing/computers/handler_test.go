package computers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/routing/computer"
)

type memory struct {
	mu  sync.Mutex
	all map[string]computer.Computer
}

func (m *memory) List(context.Context) ([]computer.Computer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []computer.Computer{}
	for _, c := range m.all {
		out = append(out, c)
	}
	return out, nil
}

func (m *memory) Get(_ context.Context, id string) (*computer.Computer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.all[id]; ok {
		return &c, nil
	}
	return nil, nil
}

func (m *memory) GetByName(ctx context.Context, owner computer.Owner, name string) (*computer.Computer, error) {
	all, _ := m.List(ctx)
	for _, c := range all {
		if c.Name == name && c.UserID == owner.UserID && c.OrganizationID == owner.OrganizationID {
			return &c, nil
		}
	}
	return nil, nil
}

func (m *memory) Count(ctx context.Context, _ computer.Owner) (int, error) {
	all, _ := m.List(ctx)
	return len(all), nil
}

func (m *memory) Create(_ context.Context, c computer.Computer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.all[c.ID] = c
	return nil
}

func (m *memory) Update(context.Context, string, []string, time.Time) error { return nil }
func (m *memory) Seen(context.Context, string, time.Time) error             { return nil }

func (m *memory) Delete(_ context.Context, id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.all[id]
	delete(m.all, id)
	return ok, nil
}

type gate struct {
	contract.AuthGate
	user int64
}

func (g gate) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: g.user, OrgID: 1}})
	}
}

type setup struct {
	relay  *computer.Relay
	server *httptest.Server
	id     string
	secret string
	client http.Client
}

func connect(t *testing.T) *setup {
	t.Helper()
	gin.SetMode(gin.TestMode)
	s := &setup{relay: computer.NewRelay()}
	engine := gin.New()
	NewHandler(computer.NewService(&memory{all: map[string]computer.Computer{}}, s.relay), gate{user: 2}).RegisterRouter(engine.Group("/v1"))
	s.server = httptest.NewServer(engine)
	t.Cleanup(s.server.Close)
	s.client.Transport = s.relay
	resp, err := http.Post(s.server.URL+"/v1/connect/computers", "application/json", strings.NewReader(`{"name":"mac","models":["qwen3"]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out RegisterResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Secret == "" {
		t.Fatalf("%+v %v", out, err)
	}
	s.id, s.secret = out.ID, out.Secret
	return s
}

func (s *setup) call(method, path, secret string, body io.Reader) (*http.Response, error) {
	req, _ := http.NewRequest(method, s.server.URL+"/v1/connect/computers/"+s.id+path, body)
	req.Header.Set(secretHeader, secret)
	req.Header.Set("Content-Type", "application/octet-stream")
	return http.DefaultClient.Do(req)
}

func (s *setup) ask(ctx context.Context) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+s.id+".connect.tokevo.internal/v1/chat/completions", strings.NewReader(`{"model":"qwen3"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer provider-key")
	return s.client.Do(req)
}

func (s *setup) work(t *testing.T, answer func(job *http.Response, body string) io.Reader) <-chan int {
	t.Helper()
	status := make(chan int, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		job, err := s.call(http.MethodGet, "/next", s.secret, nil)
		if err != nil {
			status <- 0
			return
		}
		body, _ := io.ReadAll(job.Body)
		_ = job.Body.Close()
		resp, err := s.call(http.MethodPost, "/jobs/"+job.Header.Get(jobHeader), s.secret, answer(job, string(body)))
		if err != nil {
			status <- 0
			return
		}
		_ = resp.Body.Close()
		status <- resp.StatusCode
	}()
	<-started
	time.Sleep(50 * time.Millisecond)
	return status
}

func TestAnAnswerStreamsBackFromTheComputer(t *testing.T) {
	s := connect(t)
	pr, pw := io.Pipe()
	seen := make(chan *http.Response, 1)
	status := s.work(t, func(job *http.Response, body string) io.Reader {
		if body != `{"model":"qwen3"}` {
			t.Errorf("body %s", body)
		}
		seen <- job
		return pr
	})
	go func() {
		_, _ = io.WriteString(pw, "\n\n{\"status\":200,\"headers\":{\"content-type\":\"text/event-stream\",\"set-cookie\":\"x\"}}\ndata: one\n")
	}()
	resp, err := s.ask(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	job := <-seen
	if job.Header.Get(pathHeader) != "/chat/completions" || job.Header.Get(methodHeader) != "POST" || job.Header.Get(forwardPrefix+"Content-Type") != "application/json" {
		t.Errorf("job %v", job.Header)
	}
	if strings.Contains(strings.Join(job.Header.Values(forwardPrefix+"Authorization"), ""), "provider-key") {
		t.Error("the provider key went to the computer")
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("Set-Cookie") != "" {
		t.Errorf("%d %v", resp.StatusCode, resp.Header)
	}
	lines := bufio.NewReader(resp.Body)
	if first, _ := lines.ReadString('\n'); first != "data: one\n" {
		t.Errorf("first line %q", first)
	}
	_, _ = io.WriteString(pw, "data: two\n")
	_ = pw.Close()
	if rest, err := io.ReadAll(lines); err != nil || string(rest) != "data: two\n" {
		t.Errorf("rest %q %v", rest, err)
	}
	if got := <-status; got != http.StatusNoContent {
		t.Errorf("the computer got %d", got)
	}
}

func TestABrokenAnswerIsNotACompleteOne(t *testing.T) {
	s := connect(t)
	pr, pw := io.Pipe()
	s.work(t, func(*http.Response, string) io.Reader { return pr })
	go func() {
		_, _ = io.WriteString(pw, "{\"status\":200}\nhalf")
		time.Sleep(50 * time.Millisecond)
		_ = pw.CloseWithError(errors.New("the model died"))
	}()
	resp, err := s.ask(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, err := io.ReadAll(resp.Body); err == nil {
		t.Errorf("read %q as complete", body)
	}
}

func TestTheComputerIsToldWhenNobodyWaits(t *testing.T) {
	s := connect(t)
	pr, pw := io.Pipe()
	defer pw.Close()
	status := s.work(t, func(*http.Response, string) io.Reader { return pr })
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if resp, err := s.ask(ctx); err == nil {
		_ = resp.Body.Close()
		t.Fatal("answered")
	}
	select {
	case got := <-status:
		if got == http.StatusNoContent {
			t.Errorf("the computer got %d", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the computer still works on it")
	}
}

func TestAComputerThatIsAwayAnswers503(t *testing.T) {
	s := connect(t)
	resp, err := s.ask(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 503 || !strings.Contains(string(body), "computer_offline") {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
}

func TestAComputerThatHangsUpIsAwayAtOnce(t *testing.T) {
	s := connect(t)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.server.URL+"/v1/connect/computers/"+s.id+"/next", nil)
	req.Header.Set(secretHeader, s.secret)
	if resp, err := http.DefaultClient.Do(req); err == nil {
		_ = resp.Body.Close()
		t.Fatal("got a job")
	}
	time.Sleep(100 * time.Millisecond)
	began := time.Now()
	resp, err := s.ask(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 503 || time.Since(began) > 5*time.Second {
		t.Errorf("%d after %s", resp.StatusCode, time.Since(began))
	}
}

func TestOnlyTheComputerItselfMayWork(t *testing.T) {
	s := connect(t)
	for _, secret := range []string{"", "tkc_wrong"} {
		resp, err := s.call(http.MethodGet, "/next", secret, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("secret %q got %d", secret, resp.StatusCode)
		}
	}
	resp, err := s.call(http.MethodPost, "/jobs/unknown", s.secret, strings.NewReader("{\"status\":200}\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown job got %d", resp.StatusCode)
	}
	again, err := http.Post(s.server.URL+"/v1/connect/computers", "application/json", strings.NewReader(`{"name":"mac","models":["x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Body.Close()
	if again.StatusCode != http.StatusConflict {
		t.Errorf("a second computer got %d", again.StatusCode)
	}
}
