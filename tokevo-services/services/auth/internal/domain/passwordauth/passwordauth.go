package passwordauth

import (
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"
)

const (
	MinPasswordLength = 10
	MaxPasswordLength = 128
	MaxEmailLength    = 254
	MaxNameLength     = 120
)

var (
	ErrDisabled              = errors.New("password sign-in is not enabled")
	ErrSignupDisabled        = errors.New("self-service sign-up is not enabled")
	ErrMailUnavailable       = errors.New("account email delivery is not configured")
	ErrInvalidCredentials    = errors.New("invalid email or password")
	ErrEmailNotVerified      = errors.New("email address is not verified")
	ErrAccountSetupRequired  = errors.New("account needs a step only the hosted sign-in can complete")
	ErrSecondFactorRequired  = errors.New("account uses a second factor that emailed-code sign-in cannot satisfy")
	ErrProviderUnavailable   = errors.New("identity provider unavailable")
	ErrInvalidLink           = errors.New("link is invalid or has expired")
	ErrInvalidEmail          = errors.New("enter a valid email address")
	ErrInvalidName           = errors.New("name is too long or contains control characters")
	ErrUserExists            = errors.New("an account with this email already exists")
	ErrDirectoryUserNotFound = errors.New("directory user not found")
)

type WeakPasswordError struct{ Message string }

func (e *WeakPasswordError) Error() string { return e.Message }

func IsWeakPassword(err error) (string, bool) {
	var weak *WeakPasswordError
	if errors.As(err, &weak) {
		return weak.Message, true
	}
	return "", false
}

func NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || len(email) > MaxEmailLength || strings.ContainsAny(email, "\r\n\t ") {
		return "", ErrInvalidEmail
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || parsed.Name != "" {
		return "", ErrInvalidEmail
	}
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", ErrInvalidEmail
	}
	return email, nil
}

func ValidatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n < MinPasswordLength {
		return &WeakPasswordError{Message: fmt.Sprintf("Use at least %d characters.", MinPasswordLength)}
	}
	if len(password) > MaxPasswordLength {
		return &WeakPasswordError{Message: fmt.Sprintf("Use at most %d characters.", MaxPasswordLength)}
	}
	if !utf8.ValidString(password) {
		return &WeakPasswordError{Message: "Password contains invalid characters."}
	}
	return nil
}

func NormalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if utf8.RuneCountInString(name) > MaxNameLength {
		return "", ErrInvalidName
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", ErrInvalidName
		}
	}
	return name, nil
}

func SplitName(name string) (first, last string) {
	name = strings.TrimSpace(name)
	first, last, _ = strings.Cut(name, " ")
	return strings.TrimSpace(first), strings.TrimSpace(last)
}

type TokenSet struct {
	AccessToken      string
	RefreshToken     string
	TokenType        string
	ExpiresIn        int
	RefreshExpiresIn int
	Scope            string
	EmailVerified    bool
}

type DirectoryUser struct {
	ID              string
	Email           string
	EmailVerified   bool
	Enabled         bool
	FirstName       string
	LastName        string
	RequiredActions []string
}

func (u DirectoryUser) PendingActions() []string {
	var out []string
	for _, a := range u.RequiredActions {
		if a != "VERIFY_EMAIL" {
			out = append(out, a)
		}
	}
	return out
}

func (u DirectoryUser) DisplayName() string {
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

type NewUser struct {
	Email         string
	Password      string
	FirstName     string
	LastName      string
	EmailVerified bool
}
