package contract

import (
	"time"

	"github.com/gin-gonic/gin"
)

const AppUserContextKey = "app_user"

type AppUser struct {
	ID           uint
	AuthProvider string
	Issuer       string
	Subject      string
	Username     *string
	Email        *string
	Name         *string
	Picture      *string
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func AppUserFromContext(c *gin.Context) (*AppUser, bool) {
	val, ok := c.Get(AppUserContextKey)
	if !ok || val == nil {
		return nil, false
	}
	usr, ok := val.(*AppUser)
	return usr, ok && usr != nil
}

func SetAppUser(c *gin.Context, usr *AppUser) {
	c.Set(AppUserContextKey, usr)
}

type AuthGate interface {
	RequireAuth() gin.HandlerFunc
	WithAppUserAuthChain(handlers ...gin.HandlerFunc) []gin.HandlerFunc
}
