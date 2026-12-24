package capturecap

import "strings"

type Cap string

const (
	Inherit      Cap = "inherit"
	MetadataOnly Cap = "metadata_only"
	Off          Cap = "off"
)

func Parse(raw string) (Cap, bool) {
	switch Cap(strings.ToLower(strings.TrimSpace(raw))) {
	case "", Inherit:
		return Inherit, true
	case MetadataOnly:
		return MetadataOnly, true
	case Off:
		return Off, true
	}
	return "", false
}

func (c Cap) OrInherit() Cap {
	if c == "" {
		return Inherit
	}
	return c
}

func (c Cap) Stored() string { return string(c.OrInherit()) }

func (c Cap) Claim() string {
	if c == MetadataOnly || c == Off {
		return string(c)
	}
	return ""
}

func FromClaim(raw string) Cap {
	if strings.TrimSpace(raw) == "" {
		return Inherit
	}
	if c, ok := Parse(raw); ok {
		return c
	}
	return Off
}
