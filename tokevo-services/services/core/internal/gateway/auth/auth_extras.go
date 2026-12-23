package auth

import (
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/core/internal/domain/people/user"
)

const appUserContextKey = contract.AppUserContextKey

type AuthHandler struct {
	userService    *user.Service
	logger         zerolog.Logger
	attachSnapshot func(*gin.Context)
}

func (h *AuthHandler) SetSnapshotAttacher(attach func(*gin.Context)) {
	if h != nil {
		h.attachSnapshot = attach
	}
}

func NewAuthHandler(userService *user.Service, logger zerolog.Logger) *AuthHandler {
	return &AuthHandler{
		userService: userService,
		logger:      logger,
	}
}

func ProvideAuthHandler(userService *user.Service, logger zerolog.Logger) *AuthHandler {
	return NewAuthHandler(userService, logger)
}

func (h *AuthHandler) WithAppUserAuthChain(handlers ...gin.HandlerFunc) []gin.HandlerFunc {
	chain := []gin.HandlerFunc{h.ensureAppUser()}
	return append(chain, handlers...)
}

func (h *AuthHandler) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		h.ensureAppUser()(c)
	}
}
