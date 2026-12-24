package identity

import "time"

type User struct {
	ID                   int64
	PublicID             string
	AuthProvider         string
	Issuer               string
	Subject              string
	Username             string
	Email                string
	EmailVerified        bool
	Name                 string
	Picture              string
	ActiveOrganizationID int64
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type ExternalIdentity struct {
	Provider      string
	Issuer        string
	Subject       string
	Username      string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
}

type OrganizationMembership struct {
	ID         int64
	PublicID   string
	Name       string
	Slug       string
	Role       string
	Active     bool
	IsPersonal bool
}
