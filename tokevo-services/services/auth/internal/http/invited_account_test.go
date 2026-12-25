package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/invite"
	"tokevo/auth/internal/domain/localpassword"
)

const invitationOperator, invitationMember = int64(1), int64(2)

type stubInvitations struct {
	application.LocalCredentialStore
	accounts map[string]localpassword.Credential
}

func (s *stubInvitations) InspectOrgInviteToken(_ context.Context, token string) (invite.Invite, error) {
	org, by := int64(9), invitationOperator
	row := invite.Invite{Email: "New@example.com", OrganizationID: &org, InvitedByUserID: &by, Status: invite.StatusApproved}
	switch token {
	case "good":
	case "member":
		member := invitationMember
		row.InvitedByUserID = &member
	case "used":
		now := time.Now()
		row.UsedAt = &now
	case "expired":
		return row, invite.ErrExpired
	default:
		return invite.Invite{}, invite.ErrNotFound
	}
	return row, nil
}

func (s *stubInvitations) InvitedAccountAllowed(_ context.Context, inviter int64, email string) error {
	if _, ok := s.accounts[email]; ok {
		return localpassword.ErrAccountExists
	}
	if inviter != invitationOperator {
		return localpassword.ErrInviterNotOperator
	}
	return nil
}

func (s *stubInvitations) CreateInvitedAccount(ctx context.Context, inviter int64, email, _, hash string) error {
	if err := s.InvitedAccountAllowed(ctx, inviter, email); err != nil {
		return err
	}
	s.accounts[email] = localpassword.Credential{UserID: 7, Hash: hash}
	return nil
}

func (s *stubInvitations) LocalCredentialByEmail(_ context.Context, email string) (localpassword.Credential, bool, error) {
	c, ok := s.accounts[email]
	return c, ok, nil
}

func (s *stubInvitations) FinalizeLocalLogin(context.Context, int64, string) (bool, error) {
	return true, nil
}

func (s *stubInvitations) LocalCredentialStillCurrent(context.Context, int64, string) (bool, error) {
	return true, nil
}

func (s *stubInvitations) FindUserByID(_ context.Context, id int64) (identity.User, bool, error) {
	return identity.User{ID: id, Email: "new@example.com", EmailVerified: true}, true, nil
}

func (s *stubInvitations) IssueSession(context.Context, identity.User) (*application.AccessTokenResponse, error) {
	return &application.AccessTokenResponse{AccessToken: "session"}, nil
}

func TestAnInvitationCreatesTheAccountOnce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	resetPasswordLimiters()
	stub := &stubInvitations{accounts: map[string]localpassword.Credential{}}
	svc := application.NewLocalPasswordAuthService(application.NewLocalPasswordVerifier(stub, stub), application.PasswordAuthConfig{LoginEnabled: true})
	r := gin.New()
	r.Any("/*path", func(c *gin.Context) { handlePasswordRoutes(c, svc) })
	const register, lookup = "/auth/password/invitation", "/auth/password/invitation/lookup"

	if w := postJSON(r, lookup, `{"token":"good"}`); w.Code != http.StatusForbidden || codeOf(t, w) != "signup_disabled" {
		t.Fatalf("without invitations: %d %s", w.Code, w.Body)
	}
	svc.SetInvitedAccounts(stub, stub)

	for _, tc := range []struct {
		path, body string
		status     int
		code       string
	}{
		{lookup, `{"token":"nothing"}`, http.StatusBadRequest, "invalid_link"},
		{lookup, `{"token":"expired"}`, http.StatusBadRequest, "invalid_link"},
		{register, `{"token":"used","password":"long enough pw"}`, http.StatusBadRequest, "invalid_link"},
		{register, `{"token":"member","password":"long enough pw"}`, http.StatusForbidden, "administrator_required"},
		{register, `{"token":"good","password":"short"}`, http.StatusBadRequest, "weak_password"},
		{lookup, `{"token":"good"}`, http.StatusOK, ""},
		{register, `{"token":"good","name":"New","password":"long enough pw"}`, http.StatusCreated, ""},
		{register, `{"token":"good","name":"Other","password":"another password"}`, http.StatusConflict, "account_exists"},
		{"/auth/password/login", `{"email":"new@example.com","password":"long enough pw"}`, http.StatusOK, ""},
	} {
		if w := postJSON(r, tc.path, tc.body); w.Code != tc.status || codeOf(t, w) != tc.code {
			t.Errorf("%s %s: %d %s", tc.path, tc.body, w.Code, w.Body)
		}
	}
}
