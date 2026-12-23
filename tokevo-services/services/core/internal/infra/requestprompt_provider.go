package infrastructure

import (
	"github.com/rs/zerolog"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/insights/requestprompt"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/infra/database/repository/insights/requestpromptrepo"
)

func ProvideRequestPromptService(coreDB *gorm.DB, orgs *organization.Service, log zerolog.Logger) *requestprompt.Service {
	return requestprompt.NewService(requestpromptrepo.NewRepository(coreDB), orgs, log.With().Str("component", "requestprompt").Logger())
}
