package config

import (
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

var pgIdentRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var globalConfig *Config

const (
	BillingModeDisabled = "DISABLED"

	BillingModeShadow = "SHADOW"

	BillingModeAuthority = "AUTHORITY"
)

type Config struct {
	MCPAllowedOrigins      []string        `env:"TOKEVO_MCP_ALLOWED_ORIGINS" envSeparator:","`
	GitHubAppID            int64           `env:"TOKEVO_GITHUB_APP_ID"`
	GitHubPrivateKey       string          `env:"TOKEVO_GITHUB_PRIVATE_KEY"`
	GitHubWebhookSecret    string          `env:"TOKEVO_GITHUB_WEBHOOK_SECRET"`
	GitHubApprovedBindings string          `env:"TOKEVO_GITHUB_APPROVED_BINDINGS"`
	GitHubBindings         map[int64]int64 `env:"-"`

	InferenceTrafficPolicy string        `env:"INFERENCE_TRAFFIC_POLICY"`
	InferenceCooldownMax   time.Duration `env:"INFERENCE_COOLDOWN_MAX" envDefault:"60s"`
	HTTPPort               int           `env:"HTTP_PORT" envDefault:"8080"`
	MetricsPort            int           `env:"METRICS_PORT" envDefault:"9091"`

	InferenceDialectRefusals []string `env:"INFERENCE_DIALECT_REFUSALS" envSeparator:","`

	UnknownModelRejectTTL time.Duration

	DBPostgresqlWriteDSN string `env:"DB_POSTGRESQL_WRITE_DSN,notEmpty"`
	DBPostgresqlRead1DSN string `env:"DB_POSTGRESQL_READ1_DSN"`
	DBSchema             string `env:"TOKEVO_CORE_DB_SCHEMA" envDefault:"llm_api"`

	JWTSigningSecret       string        `env:"TOKEVO_CORE_IMPERSONATION_SIGNING_SECRET"`
	JWTAccessTokenTTL      time.Duration `env:"JWT_ACCESS_TOKEN_TTL" envDefault:"1h"`
	JWTIssuer              string        `env:"JWT_ISSUER" envDefault:"tokevo"`
	OAuthRedirectURI       string        `env:"OAUTH_REDIRECT_URI" envDefault:"http://localhost:8080/auth/callback"`
	OAuthRedirectURIsExtra []string      `env:"OAUTH_REDIRECT_URIS_EXTRA" envSeparator:","`
	AuthServiceURL         string        `env:"TOKEVO_AUTH_URL" envDefault:"http://tokevo-auth:8092"`

	InsightsSummaryBaseURL          string `env:"TOKEVO_INSIGHTS_SUMMARY_BASE_URL"`
	InsightsSummaryAPIKey           string `env:"TOKEVO_INSIGHTS_SUMMARY_API_KEY"`
	InsightsSummaryModel            string `env:"TOKEVO_INSIGHTS_SUMMARY_MODEL"`
	InsightsSummaryTimeout          time.Duration
	InsightsSummaryInterval         time.Duration
	InsightsSummaryCaptureRetention time.Duration `env:"TOKEVO_INSIGHTS_SUMMARY_CAPTURE_RETENTION" envDefault:"72h"`

	NotificationSMTPHost         string `env:"TOKEVO_NOTIFICATION_SMTP_HOST"`
	NotificationSMTPPort         int    `env:"TOKEVO_NOTIFICATION_SMTP_PORT" envDefault:"587"`
	NotificationSMTPUsername     string `env:"TOKEVO_NOTIFICATION_SMTP_USERNAME"`
	NotificationSMTPPassword     string `env:"TOKEVO_NOTIFICATION_SMTP_PASSWORD"`
	NotificationSMTPFrom         string `env:"TOKEVO_NOTIFICATION_SMTP_FROM"`
	NotificationSMTPRequireTLS   bool   `env:"TOKEVO_NOTIFICATION_SMTP_REQUIRE_TLS" envDefault:"true"`
	NotificationAppURL           string `env:"TOKEVO_NOTIFICATION_APP_URL"`
	NotificationDispatchInterval time.Duration
	InsightsLinkInterval         time.Duration
	InsightsLinkLookback         time.Duration
	InsightsAPISessionGap        time.Duration
	AuthServiceToken             string `env:"TOKEVO_AUTH_SERVICE_TOKEN" envDefault:"svc_tokevo_auth_service_token_dev"`

	BillingURL               string `env:"TOKEVO_BILLING_URL"`
	BillingServiceToken      string `env:"TOKEVO_BILLING_SERVICE_TOKEN"`
	BillingServiceTokenScope string
	BillingOpsToken          string `env:"TOKEVO_BILLING_OPS_TOKEN"`

	BillingMode string `env:"TOKEVO_BILLING_MODE" envDefault:"DISABLED"`

	BillingUIDisabled bool `env:"BILLING_UI_DISABLED" envDefault:"false"`

	BillingHTTPTimeout        time.Duration
	BillingActivationLeaseTTL time.Duration

	BillingJobsEnabled bool `env:"TOKEVO_BILLING_JOBS_ENABLED" envDefault:"false"`

	BillingReaperInterval         time.Duration
	BillingOutboxDispatchInterval time.Duration

	BillingMaxRequestDuration time.Duration `env:"TOKEVO_BILLING_MAX_REQUEST_DURATION" envDefault:"1h"`
	BillingClockSkewAllowance time.Duration

	BillingEvidenceWindow    time.Duration
	OrgProvisioningEnabled   bool `env:"ORG_PROVISIONING_ENABLED" envDefault:"false"`
	OrgProvisioningInterval  time.Duration
	OrgProvisioningBatchSize int

	OrgDomainDNSServer        string `env:"ORG_DOMAIN_DNS_SERVER" envDefault:""`
	OrgDomainRecheckInterval  time.Duration
	OrgDomainRecheckGrace     time.Duration
	OrgDomainRecheckBatchSize int

	BillingSettlePersistTimeout time.Duration

	BillingChargeDispatchInterval time.Duration
	BillingChargeDispatchBatch    int

	BillingChargeClaimLease time.Duration

	BillingChargeBackoffBase time.Duration
	BillingChargeBackoffMax  time.Duration

	BillingChargeMaxAttempts int

	BillingFinalizerInterval time.Duration
	BillingFinalizerBatch    int

	BillingFinalizerLease time.Duration

	BillingReconcileEnabled  bool `env:"TOKEVO_BILLING_RECONCILE_ENABLED" envDefault:"false"`
	BillingReconcileInterval time.Duration
	BillingReconcileBatch    int

	BillingCeilingInputSafetyBasisPoints int64

	BillingCeilingOpaqueInputEnvelopeTokens int64

	BillingMaxInFlightPerSubject int `env:"TOKEVO_BILLING_MAX_IN_FLIGHT_PER_SUBJECT" envDefault:"64"`

	BillingMaxExposurePerSubject string `env:"TOKEVO_BILLING_MAX_EXPOSURE_PER_SUBJECT" envDefault:"250"`

	BillingMaxImagesPerRequest int64 `env:"TOKEVO_BILLING_MAX_IMAGES_PER_REQUEST" envDefault:"10"`

	RealtimeEnabled            bool   `env:"TOKEVO_CORE_REALTIME_ENABLED" envDefault:"true"`
	RealtimeMaxSessionSeconds  int    `env:"TOKEVO_CORE_REALTIME_MAX_SESSION_SECONDS" envDefault:"900"`
	RealtimeIdleTimeoutSeconds int    `env:"TOKEVO_CORE_REALTIME_IDLE_TIMEOUT_SECONDS" envDefault:"300"`
	RealtimeMaxOutputTokens    int    `env:"TOKEVO_CORE_REALTIME_OUTPUT_CAP" envDefault:"4096"`
	RealtimeMaxSessionsPerOrg  int    `env:"TOKEVO_CORE_REALTIME_MAX_SESSIONS_PER_ORG" envDefault:"20"`
	RealtimeTranscriptionModel string `env:"TOKEVO_CORE_REALTIME_TRANSCRIPTION_MODEL" envDefault:""`

	SpeechEnabled       bool   `env:"TOKEVO_CORE_SPEECH_ENABLED" envDefault:"true"`
	SpeechModel         string `env:"TOKEVO_CORE_SPEECH_MODEL" envDefault:"openai/gpt-realtime-2.1-mini"`
	SpeechFallbackModel string `env:"TOKEVO_CORE_SPEECH_FALLBACK_MODEL" envDefault:""`
	SpeechVoice         string `env:"TOKEVO_CORE_SPEECH_VOICE" envDefault:"marin"`
	SpeechFormat        string `env:"TOKEVO_CORE_SPEECH_FORMAT" envDefault:"wav"`
	SpeechRetries       int    `env:"TOKEVO_CORE_SPEECH_RETRIES" envDefault:"2"`
	SpeechMaxInputChars int    `env:"TOKEVO_CORE_SPEECH_MAX_INPUT_CHARS" envDefault:"4096"`

	BillingMaxWebSearchesPerRequest int64 `env:"TOKEVO_BILLING_MAX_WEB_SEARCHES_PER_REQUEST" envDefault:"5"`

	BillingMaxChoicesPerRequest int64 `env:"TOKEVO_BILLING_MAX_CHOICES_PER_REQUEST" envDefault:"8"`

	KeycloakEnabled   bool   `env:"KEYCLOAK_ENABLED" envDefault:"false"`
	KeycloakBaseURL   string `env:"TOKEVO_OIDC_BASE_URL"`
	KeycloakPublicURL string `env:"TOKEVO_OIDC_PUBLIC_URL"`
	KeycloakRealm     string `env:"TOKEVO_OIDC_REALM"`
	KeycloakClientID  string `env:"TOKEVO_OIDC_CLIENT_ID"`

	APIKeyPrefix string `env:"API_KEY_PREFIX" envDefault:"sk_live"`

	ModelProviderSecretPrevious string `env:"MODEL_PROVIDER_SECRET_PREVIOUS"`
	ModelProviderSecret         string `env:"MODEL_PROVIDER_SECRET" envDefault:"dev-only-model-provider-secret"`

	BYOKAllowEndpointOverride bool   `env:"TOKEVO_BYOK_ALLOW_ENDPOINT_OVERRIDE" envDefault:"false"`
	BYOKEndpointOverrides     string `env:"TOKEVO_BYOK_ENDPOINT_OVERRIDES"`

	ClaudePoolEnabled                      bool    `env:"TOKEVO_CLAUDE_POOL_ENABLED" envDefault:"false"`
	ClaudePoolTokenEncryptionKey           string  `env:"TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY"`
	ClaudePoolTokenEncryptionKeyID         string  `env:"TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY_ID" envDefault:"v1"`
	ClaudePoolTokenEncryptionKeyPrevious   string  `env:"TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY_PREVIOUS"`
	ClaudePoolTokenEncryptionKeyIDPrevious string  `env:"TOKEVO_CLAUDE_POOL_TOKEN_ENCRYPTION_KEY_ID_PREVIOUS"`
	ClaudePoolUtilizationCeiling           float64 `env:"TOKEVO_CLAUDE_POOL_UTILIZATION_CEILING" envDefault:"0.9"`
	ClaudePoolAffinityTTL                  time.Duration
	ClaudePoolValidationBaseURL            string
	ClaudePoolAllowedHosts                 []string `env:"TOKEVO_CLAUDE_POOL_ALLOWED_HOSTS" envDefault:"api.anthropic.com" envSeparator:","`
	ClaudePoolMaxRetries                   int
	RemoteLLMEnabled                       bool   `env:"REMOTE_LLM_ENABLED" envDefault:"false"`
	RemoteLLMProviderURL                   string `env:"REMOTE_LLM_PROVIDER_URL"`
	RemoteAPIKey                           string `env:"REMOTE_API_KEY"`

	providerEntry *ProviderBootstrapEntry

	ModelSyncIntervalMinutes int    `env:"MODEL_SYNC_INTERVAL_MINUTES" envDefault:"60"`
	ModelSyncEnabled         bool   `env:"MODEL_SYNC_ENABLED" envDefault:"true"`
	ReferencePricesURL       string `env:"REFERENCE_PRICES_URL" envDefault:"https://openrouter.ai/api/v1/models"`
	CatalogSyncMode          string `env:"CATALOG_SYNC_MODE" envDefault:"legacy"`
	PriceSource              string `env:"PRICE_SOURCE" envDefault:"legacy"`

	ServiceName string
	Environment string `env:"ENVIRONMENT" envDefault:"development"`
	LogLevel    string `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat   string `env:"LOG_FORMAT" envDefault:"console"`

	CORSExtraOrigins string `env:"CORS_EXTRA_ORIGINS"`

	AutoMigrate bool `env:"AUTO_MIGRATE" envDefault:"true"`

	MediaStorageBackend        string `env:"MEDIA_STORAGE_BACKEND" envDefault:"s3"`
	MediaS3Endpoint            string `env:"MEDIA_S3_ENDPOINT" envDefault:"https://s3.example.com"`
	MediaS3PublicEndpoint      string `env:"MEDIA_S3_PUBLIC_ENDPOINT"`
	MediaS3URLEnabled          bool   `env:"MEDIA_S3_URL_ENABLED" envDefault:"false"`
	MediaS3Region              string `env:"MEDIA_S3_REGION" envDefault:"us-west-2"`
	MediaS3Bucket              string `env:"MEDIA_S3_BUCKET"`
	MediaS3AccessKeyID         string `env:"MEDIA_S3_ACCESS_KEY_ID"`
	MediaS3SecretAccessKey     string `env:"MEDIA_S3_SECRET_ACCESS_KEY"`
	MediaS3UsePathStyle        bool   `env:"MEDIA_S3_USE_PATH_STYLE" envDefault:"true"`
	MediaLocalStoragePath      string `env:"MEDIA_LOCAL_STORAGE_PATH"`
	MediaLocalStorageURL       string `env:"MEDIA_LOCAL_STORAGE_BASE_URL"`
	MediaMaxBytes              int64  `env:"MEDIA_MAX_BYTES" envDefault:"52428800"`
	MediaProxyDownload         bool   `env:"MEDIA_PROXY_DOWNLOAD" envDefault:"true"`
	MediaRetentionDays         int    `env:"MEDIA_RETENTION_DAYS" envDefault:"30"`
	ResponseRouteRetentionDays int
	MediaRemoteFetchTimeout    time.Duration
	MediaPublicURL             string `env:"MEDIA_PUBLIC_URL" envDefault:"http://localhost:8080"`

	StreamTimeout           time.Duration `env:"STREAM_TIMEOUT" envDefault:"3600s"`
	StreamIdleTimeout       time.Duration `env:"STREAM_IDLE_TIMEOUT" envDefault:"300s"`
	StreamKeepAliveInterval time.Duration `env:"STREAM_KEEPALIVE_INTERVAL" envDefault:"15s"`
	StreamEarlyCommitAfter  time.Duration `env:"STREAM_EARLY_COMMIT_AFTER" envDefault:"30s"`

	OAuthFrontendURL string `env:"OAUTH_FRONTEND_URL" envDefault:"http://localhost:3001"`

	InternalEmailDomains string `env:"INTERNAL_EMAIL" envDefault:""`

	RedisURL                string `env:"REDIS_URL"`
	RedisMode               string `env:"REDIS_MODE" envDefault:"single"`
	RedisPassword           string `env:"REDIS_PASSWORD"`
	RedisDB                 int    `env:"REDIS_DB" envDefault:"0"`
	RedisSentinelMasterName string `env:"REDIS_SENTINEL_MASTER_NAME"`
	RedisSentinelPassword   string `env:"REDIS_SENTINEL_PASSWORD"`
	RedisPoolSize           int
	RedisMinIdleConns       int

	ArchiveS3Bucket          string `env:"ARCHIVE_S3_BUCKET"`
	ArchiveS3Region          string `env:"ARCHIVE_S3_REGION" envDefault:"us-west-2"`
	ArchiveS3Endpoint        string `env:"ARCHIVE_S3_ENDPOINT"`
	ArchiveS3AccessKeyID     string `env:"ARCHIVE_S3_ACCESS_KEY_ID"`
	ArchiveS3SecretAccessKey string `env:"ARCHIVE_S3_SECRET_ACCESS_KEY"`
	ArchiveS3UsePathStyle    bool   `env:"ARCHIVE_S3_USE_PATH_STYLE" envDefault:"false"`

	CaptureEnabled                          bool   `env:"CAPTURE_ENABLED" envDefault:"true"`
	CaptureS3KeyPrefix                      string `env:"CAPTURE_S3_KEY_PREFIX" envDefault:"captures"`
	CaptureDBDSN                            string `env:"CAPTURE_DB_DSN"`
	CaptureDBMaxOpen                        int
	CaptureQueueSize                        int
	CaptureBatchRows                        int
	CaptureFlushInterval                    time.Duration
	CaptureMaxResponseBytes                 int `env:"CAPTURE_MAX_RESPONSE_BYTES" envDefault:"8388608"`
	CaptureMemoryBudgetBytes                int64
	CaptureOutboxMaxBytes                   int64 `env:"CAPTURE_OUTBOX_MAX_BYTES" envDefault:"21474836480"`
	CaptureUploadWorkers                    int
	CaptureUploadInterval                   time.Duration
	CaptureMaxAttempts                      int
	CapturePolicyTTL                        time.Duration
	CaptureRetentionInterval                time.Duration
	CapturePlatformQuota                    int64 `env:"CAPTURE_PLATFORM_QUOTA_BYTES" envDefault:"53687091200"`
	CapturePresignTTL                       time.Duration
	CaptureLocalStoragePath                 string `env:"CAPTURE_LOCAL_STORAGE_PATH"`
	GuardrailsCloakSecret                   string `env:"TOKEVO_GUARDRAILS_CLOAK_SECRET"`
	CaptureDestinationAllowPrivateEndpoints bool   `env:"CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS" envDefault:"false"`

	UsageWriterBuffer  int
	UsageWriterBatch   int
	UsageWriterFlushMS int
	UsageJournalMode   string `env:"USAGE_JOURNAL_MODE" envDefault:"db"`

	UsageRetentionDays int `env:"USAGE_RETENTION_DAYS" envDefault:"0"`

	PreviewAuthMode string `env:"PREVIEW_AUTH_MODE" envDefault:"oauth"`

	LoginMethods []string `env:"LOGIN_METHODS" envSeparator:"," envDefault:"google"`

	CLICommand string `env:"CLI_COMMAND"`

	AdminImpersonationEnabled bool `env:"ADMIN_IMPERSONATION_ENABLED" envDefault:"false"`

	EnvReloadedAt time.Time
}

var (
	sharedOnce sync.Once
	sharedCfg  *Config
	sharedErr  error
)

func Shared() (*Config, error) {
	sharedOnce.Do(func() {
		sharedCfg, sharedErr = Load()
	})
	return sharedCfg, sharedErr
}

func (c *Config) GetDatabaseWriteDSN() string {
	return c.DBPostgresqlWriteDSN
}

func (c *Config) GetDatabaseReadDSN() string {
	if c.DBPostgresqlRead1DSN != "" {
		return c.DBPostgresqlRead1DSN
	}
	return c.GetDatabaseWriteDSN()
}

func GetGlobal() *Config {
	return globalConfig
}

func GetEnvReloadedAt() time.Time {
	if globalConfig != nil {
		return globalConfig.EnvReloadedAt
	}
	return time.Time{}
}

func (c *Config) ProviderBootstrapEntries() []ProviderBootstrapEntry {
	if c == nil || c.providerEntry == nil {
		return nil
	}
	return []ProviderBootstrapEntry{*c.providerEntry}
}

func (c *Config) IsMediaLocalStorage() bool {
	return strings.ToLower(strings.TrimSpace(c.MediaStorageBackend)) == "local"
}

var Version = "dev"

func IsDev() bool {
	return strings.HasPrefix(Version, "dev")
}

func (c *Config) BillingMaxExposurePerSubjectDecimal() decimal.Decimal {
	if c == nil {
		return decimal.Zero
	}
	raw := strings.TrimSpace(c.BillingMaxExposurePerSubject)
	if raw == "" {
		return decimal.Zero
	}
	v, err := decimal.NewFromString(raw)
	if err != nil || v.IsNegative() {
		return decimal.Zero
	}
	return v
}

const DefaultModelProviderSecret = "dev-only-model-provider-secret" //nolint:gosec // G101: public dev placeholder that boot warns about, not a credential
