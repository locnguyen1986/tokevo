package domain

import (
	"tokevo/core/internal/domain/people/user"
)

func ProvideUserServiceWithHooks(repo user.Repository) *user.Service {
	return user.NewService(repo)
}
