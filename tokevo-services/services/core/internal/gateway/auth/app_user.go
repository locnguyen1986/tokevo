package auth

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/contract/utils/ptr"
	coredomain "tokevo/core/internal/domain"
	"tokevo/core/internal/domain/people/user"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	middleware "tokevo/core/internal/middleware"
	"tokevo/core/internal/responses"
)

func toContractAppUser(usr *user.User) *contract.AppUser {
	if usr == nil {
		return nil
	}
	return &contract.AppUser{
		ID:           usr.ID,
		AuthProvider: usr.AuthProvider,
		Issuer:       usr.Issuer,
		Subject:      usr.Subject,
		Username:     usr.Username,
		Email:        usr.Email,
		Name:         usr.Name,
		Picture:      usr.Picture,
		LastLoginAt:  usr.LastLoginAt,
		CreatedAt:    usr.CreatedAt,
		UpdatedAt:    usr.UpdatedAt,
	}
}

func fromContractAppUser(u *contract.AppUser) *user.User {
	if u == nil {
		return nil
	}
	return &user.User{
		ID:           u.ID,
		AuthProvider: u.AuthProvider,
		Issuer:       u.Issuer,
		Subject:      u.Subject,
		Username:     u.Username,
		Email:        u.Email,
		Name:         u.Name,
		Picture:      u.Picture,
		LastLoginAt:  u.LastLoginAt,
		CreatedAt:    u.CreatedAt,
		UpdatedAt:    u.UpdatedAt,
	}
}

func GetUserFromContext(c *gin.Context) (*user.User, bool) {
	appUsr, ok := contract.AppUserFromContext(c)
	if !ok || appUsr == nil {
		return nil, false
	}
	return fromContractAppUser(appUsr), true
}

func (h *AuthHandler) ensureAppUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.userService == nil {
			c.Next()
			return
		}

		if _, ok := GetUserFromContext(c); ok {
			c.Next()
			return
		}

		loadStart := time.Now()
		refused := func() {
			middleware.ObserveAdmissionStage(c, inferencemetrics.AdmissionUserLoad, inferencemetrics.OutcomeRejected, loadStart)
		}

		principal, ok := middleware.PrincipalFromContext(c)
		if !ok {
			responses.HandleNewError(c, platformerrors.ErrorTypeUnauthorized, "authentication required", "5e1d3524-929e-4c7a-9bb7-0a8b74fa6f10")
			refused()
			c.Abort()
			return
		}

		issuer := principal.Issuer
		if issuer == "" || principal.Subject == "" {
			responses.HandleNewError(c, platformerrors.ErrorTypeUnauthorized, "invalid user identity", "a6c6d3d0-5ca3-4235-9d54-8c4af3b04d62")
			refused()
			c.Abort()
			return
		}

		var usr *user.User
		var err error
		userIDRaw := numericUserIDSubject(principal)
		userID, parseErr := strconv.ParseUint(userIDRaw, 10, 64)
		if parseErr != nil {
			h.logger.Error().Err(parseErr).Str("subject", principal.Subject).Str("principal_id", principal.ID).Msg("invalid user ID in JWT principal")
			responses.HandleNewError(c, platformerrors.ErrorTypeUnauthorized, fmt.Sprintf("invalid user ID: %s", userIDRaw), "b3a1e5f0-8c2d-4a1e-9f3b-7d6c8e9a0b1c")
			refused()
			c.Abort()
			return
		}

		usr, err = h.userService.GetByID(c.Request.Context(), uint(userID))
		if err != nil || usr == nil {
			if saID := delegatedServiceAccountID(c); saID != "" && principal.Email == "" {
				provisioned, perr := h.userService.ProvisionServicePrincipalByID(c.Request.Context(), &user.User{
					ID:           uint(userID),
					AuthProvider: "service_account",
					Issuer:       issuer,
					Subject:      strconv.FormatUint(userID, 10),
					Name:         ptr.ToString(delegatedServiceAccountLabel(c, saID)),
				})
				if perr != nil {
					h.logger.Error().Err(perr).Uint64("user_id", userID).Str("service_account_id", saID).Msg("agent principal provisioning failed")
				} else {
					usr, err = provisioned, nil
				}
			}
			if usr == nil && principal.Email != "" {
				nu := &user.User{
					ID:           uint(userID),
					AuthProvider: string(principal.AuthMethod),
					Issuer:       issuer,
					Subject:      strconv.FormatUint(userID, 10),
					Email:        ptr.ToString(principal.Email),
				}
				if principal.Name != "" {
					nu.Name = ptr.ToString(principal.Name)
				}
				if principal.Username != "" {
					nu.Username = ptr.ToString(principal.Username)
				}
				if provisioned, perr := h.userService.ProvisionByID(c.Request.Context(), nu); perr != nil {
					h.logger.Error().Err(perr).Uint64("user_id", userID).Str("email", principal.Email).Msg("self-heal provisioning failed for delegated user")
				} else {
					usr, err = provisioned, nil
				}
			}
			if usr == nil {
				h.logger.Error().Err(err).Uint64("user_id", userID).Msg("user not found for JWT sub claim")
				responses.HandleNewError(c, platformerrors.ErrorTypeUnauthorized, "user not found", "c4b2f6a1-9d3e-4b2f-a0c4-8e7d6f5a1b2c")
				refused()
				c.Abort()
				return
			}
		}

		if name := delegatedServiceAccountName(c); name != "" {
			if rerr := h.userService.SyncServicePrincipalName(c.Request.Context(), usr, name); rerr != nil {
				h.logger.Warn().Err(rerr).Uint64("user_id", userID).Msg("agent principal rename failed")
			}
		}

		c.Set(appUserContextKey, toContractAppUser(usr))

		if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
			ar.Principal.ID = int64(usr.ID) //nolint:gosec // G115: database-issued id; the conversion cannot overflow
			contract.SetAuthorizedRequest(c, ar)
		}

		if h.attachSnapshot != nil {
			h.attachSnapshot(c)
		}

		middleware.ObserveAdmissionStage(c, inferencemetrics.AdmissionUserLoad, inferencemetrics.OutcomeOK, loadStart)
		c.Next()
	}
}

func numericUserIDSubject(principal coredomain.Principal) string {
	if id := strings.TrimSpace(principal.ID); id != "" {
		return id
	}
	return strings.TrimSpace(principal.Subject)
}

func delegatedServiceAccountID(c *gin.Context) string {
	ar, ok := contract.AuthorizedRequestFromContext(c)
	if !ok || ar.Principal.Type != contract.PrincipalAPIKey {
		return ""
	}
	return ar.Principal.ServiceAccountID
}

func delegatedServiceAccountName(c *gin.Context) string {
	if delegatedServiceAccountID(c) == "" {
		return ""
	}
	ar, _ := contract.AuthorizedRequestFromContext(c)
	return ar.Principal.ServiceAccountName
}

func delegatedServiceAccountLabel(c *gin.Context, saID string) string {
	if name := delegatedServiceAccountName(c); name != "" {
		return name
	}
	return saID
}
