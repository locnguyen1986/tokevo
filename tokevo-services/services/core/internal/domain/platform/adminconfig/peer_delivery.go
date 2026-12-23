package adminconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"

	"github.com/rs/zerolog/log"
)

var ErrNotPeerService = errors.New("service has no admin-editable settings")

type PeerSnapshot struct {
	Service     string            `json:"service"`
	Fingerprint string            `json:"fingerprint"`
	Settings    map[string]string `json:"settings"`
}

func (s *Service) PeerSnapshot(ctx context.Context, service string) (*PeerSnapshot, error) {
	if !PeerServices[service] {
		return nil, fmt.Errorf("%w: %q", ErrNotPeerService, service)
	}
	entries, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	settings := make(map[string]string)
	for _, e := range entries {
		reg, ok := RegistryMap[e.ConfigKey]
		if !ok || !reg.Editable || reg.Service != service {
			continue
		}
		if e.Source != SourceAdmin || e.ConfigValue == "" {
			continue
		}
		if err := validateValue(e.ConfigKey, e.ConfigValue); err != nil {
			log.Warn().Err(err).Str("config_key", e.ConfigKey).Str("service", service).
				Msg("platform settings: stored peer override rejected, not delivered")
			continue
		}
		settings[reg.RuntimeName] = e.ConfigValue
	}
	return &PeerSnapshot{
		Service:     service,
		Fingerprint: peerFingerprint(settings),
		Settings:    settings,
	}, nil
}

func peerFingerprint(settings map[string]string) string {
	keys := make([]string, 0, len(settings))
	for k := range settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		fmt.Fprintf(h, "%d:%s=%d:%s\n", len(k), k, len(settings[k]), settings[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}
