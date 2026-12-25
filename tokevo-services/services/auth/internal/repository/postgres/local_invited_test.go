package postgres

import (
	"context"
	"errors"
	"testing"

	"tokevo/auth/internal/domain/localpassword"
)

func TestInvitedAccountNeedsAPlatformAdministratorAndANewAddress(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	hash, _ := localpassword.Hash("first password value")
	account := func(email string) int64 {
		user, _, err := store.SetLocalPassword(ctx, LocalPasswordInput{Email: email, Hash: hash, CreateIfMissing: true})
		if err != nil {
			t.Fatal(err)
		}
		return user.ID
	}
	operator, member := account("operator@example.com"), account("member@example.com")
	if _, err := store.EnsurePlatformOwnerByUserID(ctx, operator); err != nil {
		t.Fatal(err)
	}

	if err := store.CreateInvitedAccount(ctx, member, "new@example.com", "New", hash); !errors.Is(err, localpassword.ErrInviterNotOperator) {
		t.Fatalf("a member's invitation: %v", err)
	}
	if err := store.CreateInvitedAccount(ctx, operator, "Member@example.com", "", hash); !errors.Is(err, localpassword.ErrAccountExists) {
		t.Fatalf("an address with an account: %v", err)
	}
	if err := store.CreateInvitedAccount(ctx, operator, "new@example.com", "New Person", hash); err != nil {
		t.Fatal(err)
	}
	if cred, found, err := store.LocalCredentialByEmail(ctx, "new@example.com"); err != nil || !found || cred.Hash != hash {
		t.Fatalf("the new account cannot sign in: %v %v", found, err)
	}
	if err := store.CreateInvitedAccount(ctx, operator, "new@example.com", "Again", hash); !errors.Is(err, localpassword.ErrAccountExists) {
		t.Fatalf("a second use of the link: %v", err)
	}
	_, _, err := store.SetLocalPassword(ctx, LocalPasswordInput{Email: "new@example.com", Hash: hash, CreateIfMissing: true, onlyNew: true})
	if !errors.Is(err, localpassword.ErrAccountExists) {
		t.Fatalf("two people race for one address: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `UPDATE users SET disabled_at = now() WHERE id = $1`, operator); err != nil {
		t.Fatal(err)
	}
	if err := store.InvitedAccountAllowed(ctx, operator, "later@example.com"); !errors.Is(err, localpassword.ErrInviterNotOperator) {
		t.Fatalf("a disabled administrator's invitation: %v", err)
	}
}
