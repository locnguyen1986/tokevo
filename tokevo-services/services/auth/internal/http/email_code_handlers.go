package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/application"
	"tokevo/auth/internal/domain/emaillogin"
	"tokevo/auth/internal/domain/passwordauth"
)

var (
	emailCodeStartIPLimiter    = newRateLimiter(10, 10*time.Minute)
	emailCodeStartEmailLimiter = newRateLimiter(5, 10*time.Minute)
	emailCodeVerifyIPLimiter   = newRateLimiter(30, time.Minute)
)

type emailCodeStartRequest struct {
	Email string `json:"email"`
}

type emailCodeVerifyRequest struct {
	ChallengeID string `json:"challenge_id"`
	Code        string `json:"code"`
	LinkSecret  string `json:"link_secret"`
}

func handleEmailCodeRoutes(c *gin.Context, svc *application.EmailLoginService) bool {
	path := strings.TrimPrefix(c.Request.URL.Path, "/api")
	if !strings.HasPrefix(path, "/auth/email-code/") || c.Request.Method != http.MethodPost {
		return false
	}
	switch path {
	case "/auth/email-code/start":
		handleEmailCodeStart(c, svc)
	case "/auth/email-code/verify":
		handleEmailCodeVerify(c, svc)
	default:
		return false
	}
	return true
}

func handleEmailCodeStart(c *gin.Context, svc *application.EmailLoginService) {
	credentialCacheHeaders(c)
	if !sessionOriginAllowed(c, hasRefreshCookie(c)) {
		return
	}
	var req emailCodeStartRequest
	if !bindPasswordRequest(c, &req) {
		return
	}
	if !emailCodeStartIPLimiter.allow(c.ClientIP()) {
		rateLimited(c)
		return
	}
	if key := emailKey(req.Email); key != "" && !emailCodeStartEmailLimiter.allow(key) {
		rateLimited(c)
		return
	}
	res, err := svc.Start(c.Request.Context(), req.Email)
	if err != nil {
		writeEmailCodeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusAccepted, gin.H{
		"challenge_id": res.ChallengeID,
		"expires_in":   int(res.ExpiresIn.Seconds()),
	})
}

func handleEmailCodeVerify(c *gin.Context, svc *application.EmailLoginService) {
	credentialCacheHeaders(c)
	if !sessionOriginAllowed(c, hasRefreshCookie(c)) {
		return
	}
	var req emailCodeVerifyRequest
	if !bindPasswordRequest(c, &req) {
		return
	}
	if !emailCodeVerifyIPLimiter.allow(c.ClientIP()) {
		rateLimited(c)
		return
	}
	resp, err := svc.Verify(c.Request.Context(), req.ChallengeID, emaillogin.Guess{Code: req.Code, LinkSecret: req.LinkSecret})
	if err != nil {
		writeEmailCodeError(c, err)
		return
	}
	setRefreshCookie(c, resp.RefreshToken, resp.RefreshExpiresAt)
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.JSON(http.StatusOK, resp)
}

func writeEmailCodeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, emaillogin.ErrInvalidCode):
		writePasswordError(c, http.StatusUnauthorized, "invalid_code", "That code is wrong or has expired. Check the latest email, or ask for a new code.")
	case errors.Is(err, passwordauth.ErrSecondFactorRequired), errors.Is(err, passwordauth.ErrAccountSetupRequired):
		writePasswordServiceError(c, err)
	case errors.Is(err, emaillogin.ErrDisabled):
		writePasswordError(c, http.StatusNotFound, "email_code_disabled", "Email code sign-in is not enabled here.")
	case errors.Is(err, passwordauth.ErrInvalidEmail):
		writePasswordError(c, http.StatusBadRequest, "invalid_email", passwordauth.ErrInvalidEmail.Error()+".")
	case errors.Is(err, passwordauth.ErrMailUnavailable):
		writePasswordError(c, http.StatusServiceUnavailable, "email_unavailable", "We could not send the email. Try again shortly.")
	case errors.Is(err, passwordauth.ErrProviderUnavailable):
		writePasswordError(c, http.StatusServiceUnavailable, "identity_provider_unavailable", "Sign-in is temporarily unavailable. Try again shortly.")
	default:
		log.Error().Err(err).Str("path", c.Request.URL.Path).Msg("email code request failed")
		writePasswordError(c, http.StatusInternalServerError, "internal_error", "Something went wrong. Try again.")
	}
}
