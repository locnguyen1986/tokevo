package serviceaccount

const NamePageSize = 100

type PrincipalName struct {
	UserID         uint   `json:"user_id"`
	Name           string `json:"name"`
	OrganizationID uint   `json:"organization_id,omitempty"`
	Deleted        bool   `json:"deleted,omitempty"`
}
