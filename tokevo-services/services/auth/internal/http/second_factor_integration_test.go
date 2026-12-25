package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/secondfactor"
	authdatabase "tokevo/auth/internal/infrastructure/database"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

const factorPassword = "a long enough password"

type factorFixture struct {
	t      *testing.T
	db     *sql.DB
	store  *authpostgres.Store
	router http.Handler
}

func newFactorFixture(t *testing.T) *factorFixture {
	t.Helper()
	dsn := os.Getenv("TOKEVO_AUTH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_AUTH_TEST_DB_DSN not set")
	}
	schema := "factor_http_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithCancel(context.Background())
	db, err := sql.Open("pgx", dsn+map[bool]string{true: "&", false: "?"}[strings.Contains(dsn, "?")]+"search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _, _ = db.Exec(fmt.Sprintf(`DROP SCHEMA %q CASCADE`, schema)); _ = db.Close() })
	if err := authdatabase.RunMigrations(ctx, authdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatal(err)
	}
	cfg := Config{DBDSN: dsn, DBSchema: schema, JWTSecret: "test-only-signing-secret-0123456789", JWTIssuer: "tokevo-auth",
		EncryptionSecret: "0123456789abcdef0123456789abcdef", PasswordDirectory: "local"}
	store, err := authpostgres.OpenStore(ctx, authpostgres.StoreConfig{DSN: dsn, Schema: schema, EncryptionSecret: cfg.EncryptionSecret})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	router, err := NewRouter(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ip, account := passwordLoginIPLimiter, passwordLoginEmailLimiter
	passwordLoginIPLimiter, passwordLoginEmailLimiter = newRateLimiter(1000, time.Minute), newRateLimiter(1000, time.Minute)
	t.Cleanup(func() { passwordLoginIPLimiter, passwordLoginEmailLimiter = ip, account })
	return &factorFixture{t: t, db: db, store: store, router: router}
}

func (f *factorFixture) account(email string, owner bool) int64 {
	f.t.Helper()
	hash, err := localpassword.Hash(factorPassword)
	if err != nil {
		f.t.Fatal(err)
	}
	user, _, err := f.store.SetLocalPassword(context.Background(), authpostgres.LocalPasswordInput{Email: email, Hash: hash, CreateIfMissing: true})
	if err != nil {
		f.t.Fatal(err)
	}
	if owner {
		if _, err := f.store.EnsurePlatformOwnerByUserID(context.Background(), user.ID); err != nil {
			f.t.Fatal(err)
		}
	}
	return user.ID
}

func (f *factorFixture) call(method, path, bearer string, body map[string]string) (int, map[string]any) {
	f.t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	f.router.ServeHTTP(rec, req)
	out := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		f.t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	if rec.Code == http.StatusOK && !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
		f.t.Errorf("%s may be cached", path)
	}
	return rec.Code, out
}

func (f *factorFixture) post(path, bearer string, body map[string]string) (int, map[string]any) {
	return f.call(http.MethodPost, path, bearer, body)
}

func (f *factorFixture) login(email string) map[string]any {
	f.t.Helper()
	code, out := f.post("/auth/password/login", "", map[string]string{"email": email, "password": factorPassword})
	if code != http.StatusOK {
		f.t.Fatalf("login: %d %v", code, out)
	}
	return out
}

func (f *factorFixture) code(secret any) string {
	f.t.Helper()
	if _, err := f.db.Exec(`UPDATE second_factors SET last_step = 0`); err != nil {
		f.t.Fatal(err)
	}
	return f.repeatedCode(secret)
}

func (f *factorFixture) repeatedCode(secret any) string {
	code, err := secondfactor.CodeAt(fmt.Sprint(secret), secondfactor.Step(time.Now()))
	if err != nil {
		f.t.Fatal(err)
	}
	return code
}

func (f *factorFixture) enrol(email string) (bearer string, secret any, recovery []any) {
	f.t.Helper()
	bearer = f.login(email)["access_token"].(string)
	code, setup := f.post("/auth/password/second-factor/setup", bearer, map[string]string{"password": factorPassword})
	if code != http.StatusOK || setup["secret"] == "" || !strings.HasPrefix(setup["otpauth_uri"].(string), "otpauth://totp/") {
		f.t.Fatalf("setup: %d %v", code, setup)
	}
	code, done := f.post("/auth/password/second-factor/confirm", bearer, map[string]string{"code": f.code(setup["secret"])})
	if code != http.StatusOK || len(done["recovery_codes"].([]any)) != secondfactor.RecoveryCodeCount {
		f.t.Fatalf("confirm: %d %v", code, done)
	}
	return bearer, setup["secret"], done["recovery_codes"].([]any)
}

func (f *factorFixture) actions() []string {
	f.t.Helper()
	rows, err := f.db.Query(`SELECT action FROM rbac_audit_log WHERE action LIKE 'second_factor.%' ORDER BY id`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func TestSignInWithAnAuthenticator(t *testing.T) {
	f := newFactorFixture(t)
	const email = "ann@example.com"
	userID := f.account(email, false)
	bearer, secret, recovery := f.enrol(email)

	var stored string
	if err := f.db.QueryRow(`SELECT secret || ' ' || (SELECT string_agg(code_hash, ' ') FROM second_factor_recovery_codes) FROM second_factors WHERE user_id = $1`, userID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, fmt.Sprint(secret)) || strings.Contains(strings.ToUpper(stored), strings.ReplaceAll(recovery[0].(string), "-", "")) {
		t.Fatal("the secret and the recovery codes must not be readable in the database")
	}

	pending := f.login(email)
	challenge, _ := pending["challenge"].(string)
	if pending["status"] != "second_factor" || challenge == "" || pending["access_token"] != nil || pending["refresh_token"] != nil {
		t.Fatalf("a correct password must return only a challenge: %v", pending)
	}
	if code, _ := f.call(http.MethodGet, "/auth/password/second-factor", challenge, nil); code != http.StatusUnauthorized {
		t.Fatalf("a challenge is not an access token: %d", code)
	}
	for _, step := range []string{"/setup", "/confirm"} {
		if code, out := f.post("/auth/password/login/second-factor"+step, "", map[string]string{"challenge": challenge, "code": f.code(secret)}); code != http.StatusBadRequest || out["code"] != "sign_in_expired" {
			t.Fatalf("a challenge must not reach enrolment (%s): %d %v", step, code, out)
		}
	}
	finish := func(code string) (int, map[string]any) {
		return f.post("/auth/password/login/second-factor", "", map[string]string{"challenge": challenge, "code": code})
	}
	if code, out := finish("not a code"); code != http.StatusBadRequest || out["code"] != "invalid_code" {
		t.Fatalf("%d %v", code, out)
	}
	good := f.code(secret)
	if code, out := finish(good); code != http.StatusOK || out["access_token"] == nil || out["refresh_token"] == nil {
		t.Fatalf("%d %v", code, out)
	}
	if code, out := finish(good); code != http.StatusBadRequest || out["code"] != "invalid_code" {
		t.Fatalf("the same step must not work twice: %d %v", code, out)
	}
	if code, _ := finish(strings.ToLower(recovery[0].(string))); code != http.StatusOK {
		t.Fatalf("recovery code: %d", code)
	}
	if code, _ := finish(recovery[0].(string)); code != http.StatusBadRequest {
		t.Fatalf("a recovery code must work once: %d", code)
	}

	if code, out := f.call(http.MethodGet, "/auth/password/second-factor", bearer, nil); code != http.StatusOK || out["enabled"] != true || out["recovery_codes_left"] != 9.0 {
		t.Fatalf("%d %v", code, out)
	}
	code, replaced := f.post("/auth/password/second-factor/recovery-codes", bearer, map[string]string{"password": factorPassword, "code": f.code(secret)})
	if code != http.StatusOK || len(replaced["recovery_codes"].([]any)) != 10 {
		t.Fatalf("%d %v", code, replaced)
	}
	if code, _ := finish(recovery[1].(string)); code != http.StatusBadRequest {
		t.Fatalf("replaced recovery codes must stop working: %d", code)
	}

	hash, _ := localpassword.Hash(factorPassword)
	if _, _, err := f.store.SetLocalPassword(context.Background(), authpostgres.LocalPasswordInput{Email: email, Hash: hash}); err != nil {
		t.Fatal(err)
	}
	if code, out := finish(f.code(secret)); code != http.StatusBadRequest || out["code"] != "sign_in_expired" {
		t.Fatalf("a new password ends the old challenge: %d %v", code, out)
	}
	if f.login(email)["status"] != "second_factor" {
		t.Fatal("a new password must keep the authenticator")
	}
}

func TestDisablingAnAuthenticatorNeedsPasswordAndCode(t *testing.T) {
	f := newFactorFixture(t)
	const email = "ann@example.com"
	f.account(email, false)
	bearer, secret, _ := f.enrol(email)
	if code, out := f.post("/auth/password/second-factor/setup", bearer, map[string]string{"password": factorPassword}); code != http.StatusConflict {
		t.Fatalf("a confirmed authenticator must not be replaced: %d %v", code, out)
	}
	for want, body := range map[string]map[string]string{
		"invalid_password": {"password": "not the password", "code": f.repeatedCode(secret)},
		"invalid_code":     {"password": factorPassword, "code": ""},
	} {
		if code, out := f.post("/auth/password/second-factor/disable", bearer, body); code != http.StatusBadRequest || out["code"] != want {
			t.Fatalf("%s: %d %v", want, code, out)
		}
	}
	if code, out := f.post("/auth/password/second-factor/disable", bearer, map[string]string{"password": factorPassword, "code": f.code(secret)}); code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	if f.login(email)["access_token"] == nil {
		t.Fatal("without an authenticator the password signs in")
	}
	if got := f.actions(); !slices.Equal(got, []string{"second_factor.enabled", "second_factor.disabled"}) {
		t.Fatalf("audit = %v", got)
	}
}

func TestWrongCodesLockTheAccountLikeWrongPasswords(t *testing.T) {
	f := newFactorFixture(t)
	const email = "ann@example.com"
	f.account(email, false)
	_, secret, recovery := f.enrol(email)
	challenge := fmt.Sprint(f.login(email)["challenge"])
	for i := range localpassword.MaxFailedAttempts {
		if i%3 == 0 {
			challenge = fmt.Sprint(f.login(email)["challenge"])
		}
		if code, out := f.post("/auth/password/login/second-factor", "", map[string]string{"challenge": challenge, "code": "AAAA-AAAA-AAAA-AAAA"}); code != http.StatusBadRequest {
			t.Fatalf("%d: %d %v", i, code, out)
		}
	}
	for _, code := range []string{f.code(secret), recovery[0].(string)} {
		if status, out := f.post("/auth/password/login/second-factor", "", map[string]string{"challenge": challenge, "code": code}); status != http.StatusTooManyRequests {
			t.Fatalf("the account must be locked: %d %v", status, out)
		}
	}
	if status, _ := f.post("/auth/password/login", "", map[string]string{"email": email, "password": factorPassword}); status != http.StatusUnauthorized {
		t.Fatalf("the lock covers the password too: %d", status)
	}
}

func TestAttemptsShareThePasswordLimits(t *testing.T) {
	f := newFactorFixture(t)
	const email = "ann@example.com"
	f.account(email, false)
	f.enrol(email)
	challenge := fmt.Sprint(f.login(email)["challenge"])
	passwordLoginEmailLimiter = newRateLimiter(1, time.Minute)
	for want := range map[int]bool{http.StatusBadRequest: true} {
		if code, _ := f.post("/auth/password/login/second-factor", "", map[string]string{"challenge": challenge, "code": "000000"}); code != want {
			t.Fatalf("%d", code)
		}
	}
	if code, out := f.post("/auth/password/login", "", map[string]string{"email": email, "password": factorPassword}); code != http.StatusTooManyRequests {
		t.Fatalf("%d %v", code, out)
	}
}

func TestRequiredAuthenticatorLeadsAnAdministratorToSetup(t *testing.T) {
	f := newFactorFixture(t)
	f.account("owner@example.com", true)
	f.account("ann@example.com", false)
	bearer := f.login("owner@example.com")["access_token"].(string)
	if err := f.store.SetSignInOverrides(context.Background(), map[string]bool{authpostgres.AdminSecondFactorKey: true}, "test"); err != nil {
		t.Fatal(err)
	}
	if f.login("ann@example.com")["access_token"] == nil {
		t.Fatal("the setting must not affect other people")
	}
	if code, out := f.call(http.MethodGet, "/auth/password/second-factor", bearer, nil); code != http.StatusOK || out["required"] != true {
		t.Fatalf("a session that exists continues: %d %v", code, out)
	}
	pending := f.login("owner@example.com")
	token := fmt.Sprint(pending["challenge"])
	if pending["status"] != "second_factor_setup" || pending["access_token"] != nil {
		t.Fatalf("%v", pending)
	}
	if code, _ := f.call(http.MethodGet, "/v1/me/organizations", token, nil); code != http.StatusUnauthorized {
		t.Fatalf("the set-up token must not be an access token: %d", code)
	}
	if code, _ := f.post("/auth/password/login/second-factor", "", map[string]string{"challenge": token, "code": "123456"}); code != http.StatusBadRequest {
		t.Fatalf("the set-up token must only enrol: %d", code)
	}
	if code, out := f.post("/auth/password/login/second-factor/confirm", "", map[string]string{"challenge": token, "code": "123456"}); code != http.StatusConflict {
		t.Fatalf("confirm before set-up: %d %v", code, out)
	}
	code, setup := f.post("/auth/password/login/second-factor/setup", "", map[string]string{"challenge": token})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, setup)
	}
	code, done := f.post("/auth/password/login/second-factor/confirm", "", map[string]string{"challenge": token, "code": f.code(setup["secret"])})
	if code != http.StatusOK || done["access_token"] == nil || len(done["recovery_codes"].([]any)) != 10 {
		t.Fatalf("%d %v", code, done)
	}
	for _, step := range []string{"/setup", "/confirm"} {
		if code, _ := f.post("/auth/password/login/second-factor"+step, "", map[string]string{"challenge": token, "code": f.code(setup["secret"])}); code != http.StatusConflict {
			t.Fatalf("a spent set-up token must not enrol again (%s): %d", step, code)
		}
	}
	if code, out := f.post("/auth/password/second-factor/disable", fmt.Sprint(done["access_token"]), map[string]string{"password": factorPassword, "code": f.code(setup["secret"])}); code != http.StatusConflict || out["code"] != "second_factor_required_by_policy" {
		t.Fatalf("%d %v", code, out)
	}
}

func TestOperatorResetIsAudited(t *testing.T) {
	f := newFactorFixture(t)
	owner, ann := f.account("owner@example.com", true), f.account("ann@example.com", false)
	f.enrol("ann@example.com")
	ctx := context.Background()
	if on, err := f.store.SecondFactorEnabled(ctx, ann); err != nil || !on {
		t.Fatalf("%v %v", on, err)
	}
	for _, want := range []bool{true, false} {
		if reset, err := f.store.RemoveSecondFactor(ctx, ann, owner); err != nil || reset != want {
			t.Fatalf("%v %v", reset, err)
		}
	}
	var actor, target int64
	if err := f.db.QueryRow(`SELECT actor_id, target_id FROM rbac_audit_log WHERE action = 'second_factor.reset'`).Scan(&actor, &target); err != nil || actor != owner || target != ann {
		t.Fatalf("%d %d %v", actor, target, err)
	}
	if f.login("ann@example.com")["access_token"] == nil {
		t.Fatal("after a reset the password signs in")
	}
	if code, _ := f.call(http.MethodDelete, fmt.Sprintf("/api/auth/internal/users/%d/second-factor?actor_id=%d", ann, owner), "", nil); code != http.StatusUnauthorized {
		t.Fatalf("the internal route needs a service token: %d", code)
	}
}
