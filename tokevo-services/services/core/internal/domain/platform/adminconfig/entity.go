package adminconfig

import (
	"context"
	"time"
)

type ConfigSource string

const (
	SourceEnv   ConfigSource = "env"
	SourceAdmin ConfigSource = "admin"
)

type ConfigStatus string

const (
	StatusSynced     ConfigStatus = "synced"
	StatusMissing    ConfigStatus = "missing"
	StatusOverridden ConfigStatus = "overridden"
)

type ReloadClass string

const (
	ReloadHot     ReloadClass = "hot"
	ReloadRestart ReloadClass = "restart"
)

type AdminConfigEntry struct {
	ID          uint         `json:"id"`
	ConfigKey   string       `json:"config_key"`
	ConfigValue string       `json:"config_value"`
	EnvValue    string       `json:"env_value"`
	Source      ConfigSource `json:"source"`
	IsSensitive bool         `json:"is_sensitive"`
	Category    string       `json:"category"`
	Description string       `json:"description"`
	UpdatedBy   string       `json:"updated_by,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
	Status      ConfigStatus `json:"status,omitempty"`

	Service        string      `json:"service"`
	RuntimeName    string      `json:"runtime_name"`
	ValueType      string      `json:"value_type"`
	Options        []string    `json:"options,omitempty"`
	DefaultValue   string      `json:"default_value"`
	AppliedValue   string      `json:"applied_value"`
	Reload         ReloadClass `json:"reload_class,omitempty"`
	Editable       bool        `json:"editable"`
	PendingRestart bool        `json:"pending_restart"`
}

type RegistryEntry struct {
	ConfigKey    string
	RuntimeName  string
	Service      string
	Category     string
	Description  string
	IsSensitive  bool
	ValueType    string
	DefaultValue string
	Options      []string
	Reload       ReloadClass
	Editable     bool
	MaskDisplay  bool
	Validate     func(string) error
}

var Registry []RegistryEntry

var ReadOnlyRegistry []RegistryEntry

var RegistryMap map[string]RegistryEntry

var PeerServices map[string]bool

func init() {
	Registry, ReadOnlyRegistry = buildRegistry()
	RegistryMap = make(map[string]RegistryEntry, len(Registry))
	PeerServices = make(map[string]bool, 2)
	for _, e := range Registry {
		RegistryMap[e.ConfigKey] = e
		if e.Service != "core" {
			PeerServices[e.Service] = true
		}
	}
}

type Repository interface {
	List(ctx context.Context) ([]AdminConfigEntry, error)
	GetByKey(ctx context.Context, key string) (*AdminConfigEntry, error)
	Upsert(ctx context.Context, entry *AdminConfigEntry) (*AdminConfigEntry, error)
	BulkUpsertEnvValues(ctx context.Context, entries []AdminConfigEntry) error
	ResetAllToEnv(ctx context.Context) error
	ResetKeyToEnv(ctx context.Context, key string) error
	RetireKeys(ctx context.Context, keys []string) error
	Fingerprint(ctx context.Context) (string, error)
}
