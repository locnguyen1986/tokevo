package postgres

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/token"
)

type signedIn struct {
	id   string
	pair *token.Pair
}

func signIn(t *testing.T, store *Store, issuer *token.Issuer, user identity.User) signedIn {
	t.Helper()
	s := signedIn{id: uuid.NewString()}
	var err error
	if s.pair, err = issuer.IssuePair(user, nil, 1, s.id); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreRefreshToken(ctx(), user.ID, s.id, token.Hash(s.pair.RefreshToken), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return s
}

func accepted(t *testing.T, store *Store, raw string) bool {
	t.Helper()
	_, ok, err := store.IdentityFromBearer(ctx(), raw)
	if !ok && !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("refused with %v, want ErrInvalidCredential", err)
	}
	return ok
}

func signOutFixture(t *testing.T) (*Store, *token.Issuer, identity.User) {
	t.Helper()
	store := openTestStore(t)
	store.jwtSecret = strings.Repeat("fixture-", 8)
	issuer, err := token.NewIssuer([]byte(store.jwtSecret), store.jwtIssuer, "", time.Hour, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return store, issuer, mustUser(t, store, "sign-out", "sign-out@example.com")
}

func TestSigningOutEndsThatSessionsAccess(t *testing.T) {
	store, issuer, user := signOutFixture(t)
	laptop, phone := signIn(t, store, issuer, user), signIn(t, store, issuer, user)

	next, err := issuer.IssuePair(user, nil, 1, laptop.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RotateRefreshToken(ctx(), user.ID, laptop.id, token.Hash(laptop.pair.RefreshToken), token.Hash(next.RefreshToken), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{laptop.pair.AccessToken, next.AccessToken, phone.pair.AccessToken} {
		if !accepted(t, store, raw) {
			t.Fatal("a refresh ended access")
		}
	}

	if err := store.RevokeRefreshToken(ctx(), token.Hash(laptop.pair.RefreshToken)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{laptop.pair.AccessToken, next.AccessToken} {
		if accepted(t, store, raw) {
			t.Fatal("a token of the signed-out session still works")
		}
	}
	if _, _, err := store.ValidateRefreshToken(ctx(), token.Hash(next.RefreshToken)); !errors.Is(err, ErrInvalidCredential) {
		t.Fatalf("signing out with an older refresh token left the newest one alive: %v", err)
	}
	if !accepted(t, store, phone.pair.AccessToken) {
		t.Fatal("signing out one browser ended another")
	}
}

func TestEndingEverySessionEndsAccess(t *testing.T) {
	store, issuer, user := signOutFixture(t)
	other := mustUser(t, store, "sign-out-other", "sign-out-other@example.com")
	kept := signIn(t, store, issuer, other)
	for name, end := range map[string]func() error{
		"administrator": func() error { _, err := store.AdminRevokeSessions(ctx(), user.ID); return err },
		"password":      func() error { return store.RevokeUserSessions(ctx(), user.Issuer, user.Subject) },
	} {
		session := signIn(t, store, issuer, user)
		if err := end(); err != nil {
			t.Fatal(err)
		}
		if accepted(t, store, session.pair.AccessToken) {
			t.Errorf("%s: the access token still works", name)
		}
	}
	if !accepted(t, store, kept.pair.AccessToken) {
		t.Error("another person was signed out")
	}
}

func TestASessionBelongsToItsPerson(t *testing.T) {
	store, issuer, user := signOutFixture(t)
	other := mustUser(t, store, "sign-out-other", "sign-out-other@example.com")
	session := signIn(t, store, issuer, other)
	for _, id := range []string{session.id, uuid.NewString(), "", "not-a-uuid"} {
		pair, err := issuer.IssuePair(user, nil, 1, id)
		if err != nil {
			t.Fatal(err)
		}
		if accepted(t, store, pair.AccessToken) {
			t.Errorf("a token naming session %q was accepted", id)
		}
	}
}

func TestSignOutDuringARefreshEndsTheNewToken(t *testing.T) {
	store, issuer, user := signOutFixture(t)
	for range 20 {
		session := signIn(t, store, issuer, user)
		next, err := issuer.IssuePair(user, nil, 1, session.id)
		if err != nil {
			t.Fatal(err)
		}
		rotated := make(chan error, 1)
		go func() {
			rotated <- store.RotateRefreshToken(ctx(), user.ID, session.id, token.Hash(session.pair.RefreshToken), token.Hash(next.RefreshToken), time.Now().Add(time.Hour))
		}()
		if err := store.RevokeRefreshToken(ctx(), token.Hash(session.pair.RefreshToken)); err != nil {
			t.Fatal(err)
		}
		if err := <-rotated; err != nil && !errors.Is(err, ErrInvalidCredential) {
			t.Fatal(err)
		}
		if accepted(t, store, next.AccessToken) || accepted(t, store, session.pair.AccessToken) {
			t.Fatal("the refresh outlived the sign-out")
		}
	}
}
