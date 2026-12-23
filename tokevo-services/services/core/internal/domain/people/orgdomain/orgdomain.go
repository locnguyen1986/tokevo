package orgdomain

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"
)

const (
	StatusPending  = "pending"
	StatusVerified = "verified"

	MethodDNSTXT = "dns_txt"
	MethodLegacy = "legacy"

	PublicIDPrefix = "odom_"
	RecordLabel    = "_tokevo-verification"
	RecordPrefix   = "tokevo-domain-verification="
)

var (
	ErrInvalid        = errors.New("invalid domain")
	ErrNotFound       = errors.New("domain not found")
	ErrExists         = errors.New("domain already added")
	ErrClaimed        = errors.New("domain verified by another organization")
	ErrPublic         = errors.New("public email provider domains cannot be claimed")
	ErrNotVerified    = errors.New("domain is not verified")
	ErrNotEligible    = errors.New("this organization cannot claim domains")
	ErrDNSMismatch    = errors.New("verification record not found")
	ErrDNSUnavailable = errors.New("DNS lookup failed")
)

type Domain struct {
	ID              uint
	PublicID        string
	OrganizationID  uint
	Domain          string
	Status          string
	Method          string
	Token           string
	AutoJoin        bool
	CreatedByUserID *uint
	VerifiedAt      *time.Time
	LastCheckedAt   *time.Time
	LastCheckError  string
	FailingSince    *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (d *Domain) Verified() bool { return d != nil && d.Status == StatusVerified }

func (d *Domain) RecordName() string { return RecordLabel + "." + d.Domain }

func (d *Domain) RecordValue() string { return RecordPrefix + d.Token }

type Store interface {
	ListDomains(ctx context.Context, organizationID uint) ([]Domain, error)
	GetDomain(ctx context.Context, organizationID uint, publicID string) (*Domain, error)
	CreateDomain(ctx context.Context, domain *Domain) error
	DomainVerifiedElsewhere(ctx context.Context, domain string, organizationID uint) (bool, error)
	MarkDomainVerified(ctx context.Context, id uint, method string, at time.Time) error
	RecordDomainCheck(ctx context.Context, id uint, observed *time.Time, at time.Time, checkErr string, failingSince *time.Time) (bool, error)
	UnverifyDomain(ctx context.Context, id uint, observed *time.Time, at time.Time, reason string) (bool, error)
	SetDomainAutoJoin(ctx context.Context, id uint, autoJoin bool) error
	DeleteDomain(ctx context.Context, id uint) error
	ListDomainsDueForRecheck(ctx context.Context, checkedBefore time.Time, limit int) ([]Domain, error)
	WithOrganizationDomainLock(ctx context.Context, organizationID uint, fn func(ctx context.Context) error) error
}

type OrganizationReader interface {
	DomainClaimEligible(ctx context.Context, organizationID uint) (bool, error)
}

type DomainReleaser interface {
	ReleaseDomain(ctx context.Context, organizationID uint, domain string) error
}

type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

func NewResolver(server string) Resolver {
	server = strings.TrimSpace(server)
	if server == "" {
		return net.DefaultResolver
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, server)
		},
	}
}
