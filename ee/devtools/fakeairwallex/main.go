package main

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type card struct {
	Brand, Last4, ExpMonth, ExpYear string
}

type customer struct {
	ID                 string
	MerchantCustomerID string
	Email              string
	Metadata           map[string]string
	Created            time.Time
}

type intent struct {
	ID              string
	RequestID       string
	AmountMinor     int64
	CapturedMinor   int64
	Currency        string
	MerchantOrderID string
	CustomerID      string
	Status          string
	ClientSecret    string
	ReturnURL       string
	Metadata        map[string]string
	Attempts        []string
	LastError       *apiError
	Created         time.Time
	Updated         time.Time
	CancelledAt     *time.Time
}

type attempt struct {
	ID            string
	IntentID      string
	Status        string
	AmountMinor   int64
	CapturedMinor int64
	RefundedMinor int64
	Currency      string
	ConsentID     string
	Card          card
	FailureCode   string
	FailureReason string
	Created       time.Time
}

type consent struct {
	ID              string
	CustomerID      string
	Status          string
	Metadata        map[string]string
	Card            card
	PaymentMethodID string
	Script          string
	Created         time.Time
}

type refund struct {
	ID          string
	RequestID   string
	IntentID    string
	AttemptID   string
	AmountMinor int64
	Currency    string
	Status      string
	Reason      string
	Metadata    map[string]string
	Created     time.Time
}

type dispute struct {
	ID          string
	IntentID    string
	AttemptID   string
	Stage       string
	Status      string
	Reason      string
	AmountMinor int64
	Currency    string
	Created     time.Time
	Updated     time.Time
	DueAt       time.Time
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Source  string `json:"source,omitempty"`
}

type server struct {
	mu sync.Mutex

	customers map[string]*customer
	intents   map[string]*intent
	attempts  map[string]*attempt
	consents  map[string]*consent
	refunds   map[string]*refund
	disputes  map[string]*dispute
	idem      map[string]idemEntry
	tokens    map[string]time.Time

	seq           int
	clientID      string
	apiKey        string
	webhookURL    string
	webhookSecret string
	publicURL     string
	settleDelay   time.Duration
	loginStatus   int
	nonce         string
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := flag.String("addr", envOr("FAKEAIRWALLEX_ADDR", "127.0.0.1:12112"), "listen address (loopback by default; the control surface is unauthenticated)")
	clientID := flag.String("client-id", envOr("FAKEAIRWALLEX_CLIENT_ID", ""), "the x-client-id the login must present (empty = any non-empty)")
	apiKey := flag.String("api-key", envOr("FAKEAIRWALLEX_API_KEY", ""), "the x-api-key the login must present (empty = any non-empty)")
	webhookURL := flag.String("webhook-url", envOr("FAKEAIRWALLEX_WEBHOOK_URL", ""), "where to POST signed events (empty = do not deliver)")
	webhookSecret := flag.String("webhook-secret", envOr("FAKEAIRWALLEX_WEBHOOK_SECRET", ""), "the HMAC secret the receiver verifies against")
	publicURL := flag.String("public-url", envOr("FAKEAIRWALLEX_PUBLIC_URL", "http://localhost:12112"), "browser-reachable origin used by the /pay page")
	settleDelay := flag.Duration("refund-settle-delay", time.Second, "how long a refund stays RECEIVED before it settles and emits refund.succeeded (0 = settle inline)")
	flag.Parse()

	s := newServer(*clientID, *apiKey, *webhookURL, *webhookSecret, *publicURL, *settleDelay)
	log.Printf("fakeairwallex listening on %s (webhook -> %q)", *addr, *webhookURL)
	srv := &http.Server{Addr: *addr, Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func newServer(clientID, apiKey, webhookURL, webhookSecret, publicURL string, settleDelay time.Duration) *server {
	return &server{
		customers:     map[string]*customer{},
		intents:       map[string]*intent{},
		attempts:      map[string]*attempt{},
		consents:      map[string]*consent{},
		refunds:       map[string]*refund{},
		disputes:      map[string]*dispute{},
		idem:          map[string]idemEntry{},
		tokens:        map[string]time.Time{},
		clientID:      clientID,
		apiKey:        apiKey,
		webhookURL:    webhookURL,
		webhookSecret: webhookSecret,
		publicURL:     strings.TrimRight(publicURL, "/"),
		settleDelay:   settleDelay,
		nonce:         newNonce(),
	}
}

func newNonce() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%06x%s", time.Now().UnixNano()&0xffffff, hex.EncodeToString(b[:]))
}

func (s *server) id(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s_fake%s%04d", prefix, s.nonce, s.seq)
}

func (s *server) routes() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("POST /api/v1/pa/customers/create", s.createCustomer)
	api.HandleFunc("GET /api/v1/pa/customers", s.listCustomers)
	api.HandleFunc("GET /api/v1/pa/customers/{id}", s.retrieveCustomer)
	api.HandleFunc("GET /api/v1/pa/customers/{id}/generate_client_secret", s.customerClientSecret)
	api.HandleFunc("POST /api/v1/pa/payment_intents/create", s.createIntent)
	api.HandleFunc("GET /api/v1/pa/payment_intents/{id}", s.retrieveIntent)
	api.HandleFunc("POST /api/v1/pa/payment_intents/{id}/confirm", s.confirmIntent)
	api.HandleFunc("POST /api/v1/pa/payment_intents/{id}/cancel", s.cancelIntent)
	api.HandleFunc("GET /api/v1/pa/payment_attempts/{id}", s.retrieveAttempt)
	api.HandleFunc("POST /api/v1/pa/payment_consents/create", s.createConsent)
	api.HandleFunc("GET /api/v1/pa/payment_consents", s.listConsents)
	api.HandleFunc("GET /api/v1/pa/payment_consents/{id}", s.retrieveConsent)
	api.HandleFunc("POST /api/v1/pa/payment_consents/{id}/disable", s.disableConsent)
	api.HandleFunc("POST /api/v1/pa/refunds/create", s.createRefund)
	api.HandleFunc("GET /api/v1/pa/refunds", s.listRefunds)
	api.HandleFunc("GET /api/v1/pa/refunds/{id}", s.retrieveRefund)
	api.HandleFunc("GET /api/v1/pa/payment_disputes", s.listDisputes)
	api.HandleFunc("GET /api/v1/pa/payment_disputes/{id}", s.retrieveDispute)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/authentication/login", s.login)
	mux.Handle("/api/v1/pa/", s.requireBearer(api))
	mux.HandleFunc("/_control/pay", s.controlPay)
	mux.HandleFunc("/_control/decline", s.controlDecline)
	mux.HandleFunc("/_control/require-action", s.controlRequireAction)
	mux.HandleFunc("/_control/verify", s.controlVerify)
	mux.HandleFunc("/_control/pause", s.controlPause)
	mux.HandleFunc("/_control/dispute", s.controlDispute)
	mux.HandleFunc("/_control/dispute-move", s.controlDisputeMove)
	mux.HandleFunc("/_control/external-refund", s.controlExternalRefund)
	mux.HandleFunc("/_control/settle-refunds", s.controlSettleRefunds)
	mux.HandleFunc("/_control/outage", s.controlOutage)
	mux.HandleFunc("/_control/state", s.controlState)
	mux.HandleFunc("/pay/", s.payPage)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	return withCORS(mux)
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	outage := s.loginStatus
	s.mu.Unlock()
	if outage != 0 {
		s.fail(w, outage, "service_unavailable", "the fake is in a scripted outage")
		return
	}
	cid, key := r.Header.Get("x-client-id"), r.Header.Get("x-api-key")
	if cid == "" || key == "" || (s.clientID != "" && cid != s.clientID) || (s.apiKey != "" && key != s.apiKey) {
		s.fail(w, http.StatusUnauthorized, "credentials_invalid", "the client id or api key is not recognised")
		return
	}
	s.mu.Lock()
	tok := "tok_" + s.id("auth")
	exp := time.Now().Add(30 * time.Minute)
	s.tokens[tok] = exp
	s.mu.Unlock()
	writeJSON(w, map[string]any{"token": tok, "expires_at": awxTime(exp)})
}

func (s *server) requireBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		exp, ok := s.tokens[tok]
		s.mu.Unlock()
		if !ok || time.Now().After(exp) {
			s.fail(w, http.StatusUnauthorized, "unauthorized", "the access token is missing, unknown or expired")
			return
		}
		next.ServeHTTP(w, r)
	})
}
