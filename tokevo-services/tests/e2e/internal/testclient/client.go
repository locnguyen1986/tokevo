package testclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var (
	BaseURL     string
	GatewayURL  string
	AuthURL     string
	AccessToken string
	TestRunID   string
	HTTPClient  *http.Client
)

var (
	cleanupMu      sync.Mutex
	cleanupEntries []cleanupEntry
)

type cleanupEntry struct {
	method string
	url    string
}

func Setup() {
	BaseURL = envOr("TEST_LLM_API_URL", "http://localhost:8080")
	GatewayURL = envOr("TEST_GATEWAY_URL", BaseURL)
	AuthURL = os.Getenv("TEST_AUTH_DIRECT_URL")

	HTTPClient = &http.Client{Timeout: 30 * time.Second}
	TestRunID = generateRunID()

	if err := authenticate(); err != nil {
		fmt.Fprintf(os.Stderr, "testclient: authentication warning: %v\n", err)
	}
}

func RunSuite(m *testing.M) int {
	Setup()
	code := m.Run()
	Teardown()
	return code
}

func Teardown() {
	cleanupMu.Lock()
	entries := make([]cleanupEntry, len(cleanupEntries))
	copy(entries, cleanupEntries)
	cleanupEntries = nil
	cleanupMu.Unlock()

	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		req, err := http.NewRequestWithContext(context.Background(), entry.method, entry.url, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "testclient: cleanup build %s %s: %v\n", entry.method, entry.url, err)
			continue
		}
		if AccessToken != "" {
			req.Header.Set("Authorization", "Bearer "+AccessToken)
		}
		resp, err := HTTPClient.Do(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "testclient: cleanup do %s %s: %v\n", entry.method, entry.url, err)
			continue
		}
		_ = resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		default:
			fmt.Fprintf(os.Stderr, "testclient: cleanup unexpected status %d for %s %s\n",
				resp.StatusCode, entry.method, entry.url)
		}
	}
}

func TrackForCleanup(method, path string) {
	TrackURL(method, BaseURL+path)
}

func TrackURL(method, url string) {
	cleanupMu.Lock()
	defer cleanupMu.Unlock()
	cleanupEntries = append(cleanupEntries, cleanupEntry{method: method, url: url})
}

func SkipIfNoAPI(t *testing.T) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, BaseURL+"/healthz", nil)
	require.NoError(t, err, "build health request")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		t.Skipf("API not reachable at %s: %v", BaseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Skipf("API health check failed with status %d", resp.StatusCode)
	}
}

func SkipIfNoAuth(t *testing.T) {
	t.Helper()
	SkipIfNoAPI(t)
	if AccessToken == "" {
		t.Skip("no access token available")
	}
}

func SkipIfNoDirect(t *testing.T, url, envName string) {
	t.Helper()
	if url == "" {
		t.Skipf("%s not set; skipping direct-service test", envName)
	}
}

func Get(t *testing.T, path string) (*http.Response, []byte) {
	return Do(t, http.MethodGet, BaseURL+path, nil, "")
}
func Post(t *testing.T, path string, body interface{}) (*http.Response, []byte) {
	return Do(t, http.MethodPost, BaseURL+path, body, "")
}
func Put(t *testing.T, path string, body interface{}) (*http.Response, []byte) {
	return Do(t, http.MethodPut, BaseURL+path, body, "")
}
func Patch(t *testing.T, path string, body interface{}) (*http.Response, []byte) {
	return Do(t, http.MethodPatch, BaseURL+path, body, "")
}
func Delete(t *testing.T, path string) (*http.Response, []byte) {
	return Do(t, http.MethodDelete, BaseURL+path, nil, "")
}

func DoURL(t *testing.T, method, url string, body interface{}) (*http.Response, []byte) {
	return Do(t, method, url, body, "")
}

func DoWithToken(t *testing.T, method, path string, body interface{}, token string) (*http.Response, []byte) {
	return Do(t, method, BaseURL+path, body, token)
}

func Do(t *testing.T, method, url string, body interface{}, token string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		j, err := json.Marshal(body)
		require.NoError(t, err, "marshal body")
		r = bytes.NewReader(j)
	}
	req, err := http.NewRequestWithContext(context.WithoutCancel(t.Context()), method, url, r)
	require.NoError(t, err, "build request")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	switch {
	case token == "-":
	case token != "":
		req.Header.Set("Authorization", "Bearer "+token)
	case AccessToken != "":
		req.Header.Set("Authorization", "Bearer "+AccessToken)
	}
	resp, err := HTTPClient.Do(req)
	require.NoError(t, err, "do request")
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	require.NoError(t, err, "read body")
	return resp, out
}

func AssertStatus(t *testing.T, resp *http.Response, expected int, body []byte) {
	t.Helper()
	if resp.StatusCode != expected {
		t.Errorf("expected status %d, got %d. Body: %s", expected, resp.StatusCode, string(body))
	}
}

func RequireStatus(t *testing.T, resp *http.Response, expected int, body []byte) {
	t.Helper()
	require.Equalf(t, expected, resp.StatusCode, "unexpected status. Body: %s", string(body))
}

func ParseJSON(t *testing.T, body []byte) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(body, &m), "parse JSON: %s", string(body))
	return m
}

func ParseJSONInto(t *testing.T, body []byte, dest interface{}) {
	t.Helper()
	require.NoError(t, json.Unmarshal(body, dest), "parse JSON: %s", string(body))
}

func authenticate() error {
	token := os.Getenv("TEST_ACCESS_TOKEN")
	if token == "" {
		token = os.Getenv("TEST_API_KEY")
	}
	if token == "" {
		if os.Getenv("TEST_PREVIEW_LOGIN") == "" {
			return fmt.Errorf("no TEST_ACCESS_TOKEN or TEST_API_KEY set (set TEST_PREVIEW_LOGIN=1 to use /auth/preview-login)")
		}
		t, err := previewLogin()
		if err != nil {
			return err
		}
		token = t
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, GatewayURL+"/v1/me/identity", nil)
	if err != nil {
		return fmt.Errorf("build identity request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("identity request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token validation failed: %d %s", resp.StatusCode, string(body))
	}
	AccessToken = token
	return nil
}

func previewLogin() (string, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, GatewayURL+"/auth/preview-login", bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", fmt.Errorf("build preview-login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("preview-login: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("preview-login failed: %d %s", resp.StatusCode, string(body))
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("preview-login: no access_token in response")
	}
	return out.AccessToken, nil
}

func generateRunID() string {
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	return "e2e_" + hex.EncodeToString(buf) + "_"
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
