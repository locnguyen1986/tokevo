package passthrough

import (
	"strings"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func CanonicalModelKey(requested string, providerModel *domainmodel.ProviderModel) string {
	if providerModel != nil {
		if id := strings.TrimSpace(providerModel.ModelPublicID); id != "" {
			return id
		}
	}
	return strings.TrimSpace(requested)
}
