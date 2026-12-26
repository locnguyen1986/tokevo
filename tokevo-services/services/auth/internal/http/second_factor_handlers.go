package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/passwordauth"
	"tokevo/auth/internal/domain/secondfactor"
)

const (
	secondFactorSignInPath  = "/auth/password/login/second-factor"
	secondFactorAccountPath = "/auth/password/second-factor"
	statusSecondFactor      = "second_factor"
	statusSecondFactorSetup = "second_factor_setup"
	statusSecondFactorOn    = "second_factor_enabled"
)

type secondFactorSignInRequest struct {
	Challenge string `json:"challenge"`
	Code      string `json:"code"`
}

type secondFactorAccountRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func handleSecondFactorRoutes(c *gin.Context, authz *authorizer, svc *application.PasswordAuthService) bool {
	path := strings.TrimPrefix(c.Request.URL.Path, "/api")
	method := c.Request.Method
	signIn, isSignIn := strings.CutPrefix(path, secondFactorSignInPath)
	account, isAccount := strings.CutPrefix(path, secondFactorAccountPath)
	switch {
	case isSignIn && method == http.MethodPost:
		credentialCacheHeaders(c)
		handleSecondFactorSignIn(c, svc.SecondFactors(c.Request.Context()), signIn)
	case isAccount && (method == http.MethodPost || method == http.MethodGet):
		credentialCacheHeaders(c)
		handleSecondFactorAccount(c, authz, svc.SecondFactors(c.Request.Context()), account)
	default:
		return false
	}
	return true
}

func handleSecondFactorSignIn(c *gin.Context, factors *application.LocalPasswordVerifier, step string) {
	if step != "" && step != "/setup" && step != "/confirm" {
		c.JSON(http.StatusNotFound, gin.H{"error": "auth route not found"})
		return
	}
	var req secondFactorSignInRequest
	if !bindPasswordRequest(c, &req) || !passwordAttemptAllowed(c, factors.PendingAccount(req.Challenge)) {
		return
	}
	ctx := c.Request.Context()
	switch step {
	case "":
		tokens, err := factors.CompleteSecondFactor(ctx, req.Challenge, req.Code)
		if err != nil {
			writeSecondFactorError(c, err)
			return
		}
		writeTokenSet(c, http.StatusOK, tokens, "")
	case "/setup":
		writeSecondFactorSetup(c)(factors.StartRequiredSetup(ctx, req.Challenge))
	case "/confirm":
		tokens, codes, err := factors.CompleteRequiredSetup(ctx, req.Challenge, req.Code)
		if err != nil && codes == nil {
			writeSecondFactorError(c, err)
			return
		}
		if err != nil {
			writeRecoveryCodes(c, codes)
			return
		}
		writeTokenSet(c, http.StatusOK, tokens, statusSecondFactorOn, gin.H{"recovery_codes": codes})
	}
}

func handleSecondFactorAccount(c *gin.Context, authz *authorizer, factors *application.LocalPasswordVerifier, action string) {
	user, identity, ok := currentUserIdentity(c, authz)
	if !ok {
		return
	}
	if mintedByAPIKey(identity) {
		writePasswordError(c, http.StatusForbidden, "account_login_required", "Sign in to your account to manage its authenticator.")
		return
	}
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		if action != "" {
			c.JSON(http.StatusNotFound, gin.H{"error": "auth route not found"})
			return
		}
		status, err := factors.SecondFactorStatus(ctx, user.ID)
		if err != nil {
			writeSecondFactorError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"available": status.Available, "enabled": status.Enabled, "required": status.Required,
			"recovery_codes_left": status.RecoveryCodes, "confirmed_at": status.ConfirmedAt})
		return
	}
	var req secondFactorAccountRequest
	if !bindPasswordRequest(c, &req) || !passwordAttemptAllowed(c, identity.Email) {
		return
	}
	switch action {
	case "/setup":
		writeSecondFactorSetup(c)(factors.StartSecondFactor(ctx, user.ID, req.Password))
	case "/confirm":
		codes, err := factors.ConfirmSecondFactor(ctx, user.ID, req.Code)
		if err != nil {
			writeSecondFactorError(c, err)
			return
		}
		writeRecoveryCodes(c, codes)
	case "/recovery-codes":
		codes, err := factors.NewRecoveryCodes(ctx, user.ID, req.Password, req.Code)
		if err != nil {
			writeSecondFactorError(c, err)
			return
		}
		writeRecoveryCodes(c, codes)
	case "/disable":
		if err := factors.DisableSecondFactor(ctx, user.ID, req.Password, req.Code); err != nil {
			writeSecondFactorError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "second_factor_disabled"})
	default:
		c.JSON(http.StatusNotFound, gin.H{"error": "auth route not found"})
	}
}

func passwordAttemptAllowed(c *gin.Context, account string) bool {
	if !passwordLoginIPLimiter.allow(c.ClientIP()) {
		rateLimited(c)
		return false
	}
	if key := emailKey(account); key != "" && !passwordLoginEmailLimiter.allow(key) {
		rateLimited(c)
		return false
	}
	return true
}

func writeSecondFactorSetup(c *gin.Context) func(application.SecondFactorSetup, error) {
	return func(setup application.SecondFactorSetup, err error) {
		if err != nil {
			writeSecondFactorError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"secret": setup.Secret, "otpauth_uri": setup.URI})
	}
}

func writeRecoveryCodes(c *gin.Context, codes []string) {
	c.JSON(http.StatusOK, gin.H{"status": statusSecondFactorOn, "recovery_codes": codes})
}

func writeSecondFactorPending(c *gin.Context, pending *secondfactor.Pending) {
	status := statusSecondFactor
	if pending.Setup {
		status = statusSecondFactorSetup
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"status": status, "challenge": pending.Token, "expires_in": int(pending.ExpiresIn.Seconds())})
}

func writeSecondFactorError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, secondfactor.ErrInvalidCode):
		writePasswordError(c, http.StatusBadRequest, "invalid_code", "That code is not right. Enter the newest code from your authenticator app, or an unused recovery code.")
	case errors.Is(err, secondfactor.ErrExpired):
		writePasswordError(c, http.StatusBadRequest, "sign_in_expired", "This sign-in has expired. Enter your password again.")
	case errors.Is(err, secondfactor.ErrLocked):
		c.Header("Retry-After", "900")
		writePasswordError(c, http.StatusTooManyRequests, "rate_limited", "Too many failed attempts. Wait 15 minutes and try again.")
	case errors.Is(err, secondfactor.ErrAlreadyEnabled):
		writePasswordError(c, http.StatusConflict, "second_factor_already_enabled", "This account already has an authenticator. Sign in again and enter its code.")
	case errors.Is(err, secondfactor.ErrNotEnabled):
		writePasswordError(c, http.StatusConflict, "second_factor_not_enabled", "This account has no authenticator.")
	case errors.Is(err, secondfactor.ErrNotStarted), errors.Is(err, secondfactor.ErrStateSuperseded):
		writePasswordError(c, http.StatusConflict, "second_factor_restarted", "The set-up changed meanwhile. Start again.")
	case errors.Is(err, secondfactor.ErrRequired):
		writePasswordError(c, http.StatusConflict, "second_factor_required_by_policy", "Platform administrators must keep an authenticator on this Tokevo.")
	case errors.Is(err, secondfactor.ErrNotAvailable):
		writePasswordError(c, http.StatusConflict, "second_factor_not_available", "This account does not sign in with a Tokevo password.")
	case errors.Is(err, secondfactor.ErrNotSupported):
		writePasswordError(c, http.StatusNotFound, "second_factor_not_available", "Authenticator codes are not available on this deployment.")
	case errors.Is(err, passwordauth.ErrInvalidCredentials):
		writePasswordError(c, http.StatusBadRequest, "invalid_password", "Incorrect password.")
	default:
		writePasswordServiceError(c, err)
	}
}
