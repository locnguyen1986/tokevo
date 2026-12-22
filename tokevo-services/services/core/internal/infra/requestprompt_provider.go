package infrastructure

import (
	"github.com/rs/zerolog"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/organization"
	"tokevo/core/internal/domain/requestprompt"
	"tokevo/core/internal/infra/database/repository/requestpromptrepo"
)

// ProvideRequestPromptService builds request prompt staging on the
// core pool. Never nil; it stages only for organizations whose prompt-summary
// switch is on.
func ProvideRequestPromptService(coreDB *gorm.DB, orgs *organization.Service, log zerolog.Logger) *requestprompt.Service {
	return requestprompt.NewService(requestpromptrepo.NewRepository(coreDB), orgs, log.With().Str("component", "requestprompt").Logger())
}
