package capture

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"tokevo/contract/capturecap"
)

type Mode string

const (
	ModeOff          Mode = "off"
	ModeMetadataOnly Mode = "metadata_only"
	ModeFull         Mode = "full"
)

type Images string

const (
	ImagesSidecar Images = "sidecar"
	ImagesInline  Images = "inline"
	ImagesDrop    Images = "drop"
)

const (
	DestinationPlatform = "platform"
	DestinationOrg      = "org"
)

const MemberChoiceHeader = "X-Tokevo-Capture"

type Settings struct {
	OrganizationID      uint      `json:"organization_id"`
	Mode                Mode      `json:"mode"`
	Images              Images    `json:"images"`
	RawSSE              bool      `json:"raw_sse"`
	RetentionDays       int       `json:"retention_days"`
	MemberOptOutAllowed bool      `json:"member_opt_out_allowed"`
	MemberSelfExport    bool      `json:"member_self_export"`
	RequireTag          bool      `json:"require_tag"`
	Redact              bool      `json:"redact"`
	DefaultTags         []string  `json:"default_tags"`
	Rules               Rules     `json:"rules"`
	StorageLimitBytes   int64     `json:"storage_limit_bytes"`
	StorageUsedBytes    int64     `json:"storage_used_bytes"`
	DroppedCount        int64     `json:"dropped_count"`
	UpdatedBy           *uint     `json:"updated_by,omitempty"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func DefaultSettings(orgID uint) Settings {
	return Settings{OrganizationID: orgID, Mode: ModeMetadataOnly, Images: ImagesSidecar,
		RetentionDays: 90, MemberOptOutAllowed: true, Redact: true, DefaultTags: []string{},
		Rules: Rules{Items: []Rule{}, SamplePercent: 100}}
}

const MaxRetentionDays = 730

var ErrInvalid = errors.New("capture: invalid value")

func (s Settings) Validate() error {
	switch s.Mode {
	case ModeOff, ModeMetadataOnly, ModeFull:
	default:
		return invalid("mode must be off, metadata_only or full")
	}
	switch s.Images {
	case ImagesSidecar, ImagesInline, ImagesDrop:
	default:
		return invalid("images must be sidecar, inline or drop")
	}
	if s.RetentionDays < 1 || s.RetentionDays > MaxRetentionDays {
		return invalid("retention_days must be between 1 and 730")
	}
	if s.StorageLimitBytes < 0 {
		return invalid("storage_limit_bytes must not be negative")
	}
	return nil
}

type Destination struct {
	OrganizationID   uint       `json:"organization_id"`
	Bucket           string     `json:"bucket"`
	Region           string     `json:"region"`
	Endpoint         string     `json:"endpoint"`
	Prefix           string     `json:"prefix"`
	PathStyle        bool       `json:"path_style"`
	AccessKeyID      string     `json:"access_key_id"`
	SecretAccessKey  string     `json:"-"`
	SecretCiphertext string     `json:"-"`
	KeyID            string     `json:"-"`
	VerifiedAt       *time.Time `json:"verified_at,omitempty"`
	LastError        *string    `json:"last_error,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

var (
	bucketShape = regexp.MustCompile(`^[a-z0-9][a-z0-9.\-]{1,253}[a-z0-9]$`)
	regionShape = regexp.MustCompile(`^[a-z0-9][a-z0-9\-]{0,62}$`)
)

func (d Destination) Validate(requireSecret bool) error {
	if !bucketShape.MatchString(d.Bucket) {
		return invalid("bucket must be a valid S3 bucket name")
	}
	if strings.TrimSpace(d.AccessKeyID) == "" {
		return invalid("access_key_id is required")
	}
	if requireSecret && strings.TrimSpace(d.SecretAccessKey) == "" {
		return invalid("secret_access_key is required")
	}
	if _, err := netip.ParseAddr(d.Bucket); err == nil {
		return invalid("bucket must not be formatted as an IP address")
	}
	if d.Region != "" && !regionShape.MatchString(d.Region) {
		return invalid("region must look like us-east-1")
	}
	if strings.Contains(d.Prefix, "..") {
		return invalid("prefix must not contain ..")
	}
	return nil
}

func ValidateEndpoint(raw string, allowPrivate bool) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return invalid("endpoint must be an absolute URL such as https://s3.eu-west-1.amazonaws.com")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowPrivate {
			return invalid("endpoint must use https")
		}
	default:
		return invalid("endpoint must use https")
	}
	if u.User != nil {
		return invalid("endpoint must not carry credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return invalid("endpoint must not have a query or fragment")
	}
	if (u.Path != "" && u.Path != "/") || strings.HasSuffix(u.Host, ":") {
		return invalid("endpoint must be scheme://host[:port] with no path")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return invalid("endpoint must name a host")
	}
	if allowPrivate {
		if ip, err := netip.ParseAddr(host); (err == nil && MetadataAddr(ip)) || metadataHostname(host) {
			return invalid("endpoint must not be a link-local or cloud metadata address")
		}
		return nil
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if BlockedAddr(ip) {
			return invalid("endpoint must be a public host, not a loopback, private, link-local or metadata address")
		}
		return nil
	}
	if blockedHostname(host) {
		return invalid("endpoint must be a public host, not a loopback, private, link-local or metadata address")
	}
	return nil
}

func blockedHostname(host string) bool {
	if !strings.Contains(host, ".") {
		return true
	}
	if metadataHostname(host) {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".localdomain", ".home.arpa"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func metadataHostname(host string) bool {
	switch host {
	case "metadata.google.internal", "metadata.goog", "instance-data.ec2.internal", "metadata.azure.com":
		return true
	}
	return false
}

func MetadataAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("fec0::/10"),
}

func BlockedAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	if b := ip.As16(); ip.Is6() {
		switch {
		case nat64.Contains(ip):
			return BlockedAddr(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
		case sixToFour.Contains(ip):
			return BlockedAddr(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
		}
	}
	return false
}

var (
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour = netip.MustParsePrefix("2002::/16")
)

var ErrEndpointBlocked = errors.New("capture: destination address is not public")

func (d Destination) MaskedAccessKey() string {
	k := d.AccessKeyID
	if len(k) <= 8 {
		return strings.Repeat("•", len(k))
	}
	return k[:4] + strings.Repeat("•", 8) + k[len(k)-4:]
}

type invalidError struct{ msg string }

func (e invalidError) Error() string { return e.msg }
func (e invalidError) Unwrap() error { return ErrInvalid }

func invalid(msg string) error { return invalidError{msg: msg} }

type Decision struct {
	Capture        bool
	Mode           Mode
	ContentOmitted bool
	Settings       Settings
	Destination    string
}

func ApplyAgentCap(d Decision, agentCap capturecap.Cap) Decision {
	switch {
	case !d.Capture:
		return d
	case agentCap == capturecap.Off:
		return Decision{}
	case agentCap == capturecap.MetadataOnly && d.Mode == ModeFull:
		d.Mode = ModeMetadataOnly
		d.ContentOmitted = true
	}
	return d
}

func Decide(featureOn bool, s Settings, hasOrgDestination bool, memberChoice string, tagged bool) Decision {
	if !featureOn || s.Mode == ModeOff || s.Mode == "" {
		return Decision{}
	}
	if s.RequireTag && !tagged {
		return Decision{}
	}
	d := Decision{Capture: true, Mode: s.Mode, Settings: s, Destination: DestinationPlatform}
	if hasOrgDestination {
		d.Destination = DestinationOrg
	}
	switch strings.ToLower(strings.TrimSpace(memberChoice)) {
	case "off", "0", "false", "none":
		if s.MemberOptOutAllowed {
			return Decision{}
		}
	case "metadata", "metadata_only":
		if d.Mode == ModeFull {
			d.Mode = ModeMetadataOnly
			d.ContentOmitted = true
		}
	}
	return d
}
