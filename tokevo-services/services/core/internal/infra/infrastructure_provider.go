package infrastructure

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/wire"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/content/media"
	"tokevo/core/internal/domain/insights/insightlink"
	"tokevo/core/internal/domain/insights/insightsummary"
	"tokevo/core/internal/domain/limits/budgetalerts"
	"tokevo/core/internal/domain/people/apikey"
	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/domain/people/authz"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/orgprovisioning"
	"tokevo/core/internal/domain/people/signinsettings"
	"tokevo/core/internal/domain/people/team"
	"tokevo/core/internal/domain/people/user"
	"tokevo/core/internal/domain/people/userbootstrap"
	"tokevo/core/internal/domain/platform/autosetup"
	"tokevo/core/internal/domain/platform/notificationwebhook"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/domain/routing/responseroute"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/billing"
	claudepoolinfra "tokevo/core/internal/infra/claudepool"
	"tokevo/core/internal/infra/crontab"
	"tokevo/core/internal/infra/database"
	"tokevo/core/internal/infra/database/repository"
	"tokevo/core/internal/infra/database/repository/billing/billinggenerationrepo"
	"tokevo/core/internal/infra/database/repository/content/guardrailrepo"
	"tokevo/core/internal/infra/database/repository/insights/insightlinkrepo"
	"tokevo/core/internal/infra/database/repository/insights/insightsummaryrepo"
	"tokevo/core/internal/infra/database/repository/limits/budgetalertrepo"
	"tokevo/core/internal/infra/database/repository/people/authsyncoutboxrepo"
	"tokevo/core/internal/infra/database/repository/platform/notificationwebhookrepo"
	"tokevo/core/internal/infra/database/repository/routing/orgcredentialrepo"
	"tokevo/core/internal/infra/database/repository/usage/usagereportrepo"
	"tokevo/core/internal/infra/database/transaction"
	"tokevo/core/internal/infra/inference"
	"tokevo/core/internal/infra/insightsummarizer"
	"tokevo/core/internal/infra/jevclassifier"
	"tokevo/core/internal/infra/jobs"
	"tokevo/core/internal/infra/logger"
	"tokevo/core/internal/infra/mediafetch"
	"tokevo/core/internal/infra/notifymail"
	"tokevo/core/internal/infra/notifywebhook"
	orgcredentialinfra "tokevo/core/internal/infra/orgcredential"
	redisinfra "tokevo/core/internal/infra/redis"
	"tokevo/core/internal/infra/storage"
	middlewares "tokevo/core/internal/middleware"
)

type RBACMirrorWired struct{}

func ProvideOutboxSyncAdapter(recorder *authsync.Recorder) *auth.OutboxSyncAdapter {
	return auth.NewOutboxSyncAdapter(recorder)
}

func ProvideAuthSyncRecorder(outbox authsync.Outbox) *authsync.Recorder {
	return authsync.NewRecorder(outbox)
}

func ProvideAuthSyncDispatcher(outbox authsync.Outbox, cfg *config.Config) *authsync.Dispatcher {
	return authsync.NewDispatcher(outbox, auth.NewSyncSender(cfg))
}

func ProvideMemberFactSync(outbox *authsyncoutboxrepo.PostgresRepository, dispatcher *authsync.Dispatcher) *auth.MemberFactSync {
	return auth.NewMemberFactSync(outbox, dispatcher, auth.DefaultMemberFactBound)
}

func ProvideAuthSyncDispatcherJob(dispatcher *authsync.Dispatcher, recorder *authsync.Recorder, log zerolog.Logger) *jobs.AuthSyncDispatcherJob {
	return jobs.NewAuthSyncDispatcherJob(dispatcher, 0, log).WithWake(recorder.DispatchRequests())
}

func ProvideOrgProvisioningDriver(
	cfg *config.Config,
	client *auth.OrgProvisioningClient,
	orgSvc *organization.Service,
	outbox *authsyncoutboxrepo.PostgresRepository,
	log zerolog.Logger,
) *orgprovisioning.Driver {
	batch := 0
	if cfg != nil {
		batch = cfg.OrgProvisioningBatchSize
	}
	return orgprovisioning.NewDriver(
		client,
		orgprovisioning.NewOrgServiceProvisioner(orgSvc),
		outbox,
		nil,
		batch,
		log,
	)
}

func ProvideOrgProvisioningClient(cfg *config.Config) *auth.OrgProvisioningClient {
	return auth.NewOrgProvisioningClient(cfg)
}

func ProvideOrgProvisioningBootstrap(
	cfg *config.Config,
	client *auth.OrgProvisioningClient,
	orgSvc *organization.Service,
	recorder *authsync.Recorder,
	log zerolog.Logger,
) *orgprovisioning.BootstrapService {
	enabled := false
	if cfg != nil {
		enabled = cfg.OrgProvisioningEnabled
	}
	return orgprovisioning.NewBootstrapService(enabled, orgSvc, client, log).WithSyncDispatch(recorder.RequestDispatch)
}

func ProvideUsageBillingStatusWiring(svc *tokenusage.Service, repo *billinggenerationrepo.PostgresRepository) tokenusage.BillingStatusWired {
	if svc != nil && repo != nil {
		svc.SetBillingStatusResolver(repo)
	}
	return tokenusage.BillingStatusWired{}
}

func ProvideOrgProvisioningDriverJob(driver *orgprovisioning.Driver, bootstrap *orgprovisioning.BootstrapService, cfg *config.Config, log zerolog.Logger) *jobs.OrgProvisioningDriverJob {
	enabled, interval := false, time.Duration(0)
	if cfg != nil {
		enabled = cfg.OrgProvisioningEnabled
		interval = cfg.OrgProvisioningInterval
	}
	return jobs.NewOrgProvisioningDriverJob(driver, enabled, interval, log).WithWake(bootstrap.Waiting())
}

func ProvideAccessReader(cfg *config.Config) authz.AccessReader {
	return auth.NewAccessClient(cfg)
}

func ProvideConfig() (*config.Config, error) {
	return config.Shared()
}

func ProvideLogger(cfg *config.Config) (zerolog.Logger, error) {
	return logger.New(cfg.LogLevel, cfg.LogFormat)
}

func ProvideJWTIssuer(cfg *config.Config) (*auth.TokenIssuer, error) {
	return auth.NewTokenIssuer(
		[]byte(cfg.JWTSigningSecret),
		cfg.JWTIssuer,
		cfg.JWTAccessTokenTTL,
	)
}

func ProvideAPIKeyValidator(cfg *config.Config) *auth.APIKeyValidator {
	return auth.NewAPIKeyValidator(cfg.AuthServiceURL)
}

func ProvideDatabase(cfg *config.Config, log zerolog.Logger) (*gorm.DB, error) {
	dsn, err := dbutil.WithSearchPath(cfg.GetDatabaseWriteDSN(), cfg.DBSchema)
	if err != nil {
		return nil, err
	}
	db, err := database.NewDB(dsn)
	if err != nil {
		return nil, err
	}
	database.DB = db

	if cfg.AutoMigrate {
		log.Info().Str("schema", cfg.DBSchema).Msg("Running database migrations...")
		if err := database.AutoMigrate(db, cfg.DBSchema); err != nil {
			log.Error().Err(err).Msg("Failed to run database migrations")
			return nil, err
		}
		log.Info().Msg("Database migrations completed successfully")
	}

	return db, nil
}

func ProvideTransactionDatabase(db *gorm.DB) *transaction.Database {
	return transaction.NewDatabase(db)
}

func ProvideMediaConfig(cfg *config.Config) *media.MediaConfig {
	return &media.MediaConfig{
		MaxMediaBytes:      cfg.MediaMaxBytes,
		RetentionDays:      cfg.MediaRetentionDays,
		RemoteFetchTimeout: cfg.MediaRemoteFetchTimeout,
		ProxyDownload:      cfg.MediaProxyDownload,
		S3URLEnabled:       cfg.MediaS3URLEnabled,
		S3PublicEndpoint:   cfg.MediaS3PublicEndpoint,
		PublicURL:          cfg.MediaPublicURL,
	}
}

func ProvideMediaFetcher(cfg *config.Config) media.RemoteFetcher {
	return mediafetch.New(cfg.MediaRemoteFetchTimeout)
}

func ProvideMediaStorage(cfg *config.Config, log zerolog.Logger) (media.Storage, error) {
	if cfg.IsMediaLocalStorage() {
		log.Info().
			Str("path", cfg.MediaLocalStoragePath).
			Msg("Using local media storage")
		return storage.NewLocalStorage(&storage.LocalStorageConfig{
			BasePath: cfg.MediaLocalStoragePath,
			BaseURL:  cfg.MediaLocalStorageURL,
		}, log)
	}
	log.Info().
		Str("endpoint", cfg.MediaS3Endpoint).
		Str("bucket", cfg.MediaS3Bucket).
		Str("region", cfg.MediaS3Region).
		Msg("Using S3 media storage")
	return storage.NewS3Storage(context.Background(), &storage.S3Config{
		Endpoint:     cfg.MediaS3Endpoint,
		Region:       cfg.MediaS3Region,
		Bucket:       cfg.MediaS3Bucket,
		AccessKeyID:  cfg.MediaS3AccessKeyID,
		SecretKey:    cfg.MediaS3SecretAccessKey,
		UsePathStyle: cfg.MediaS3UsePathStyle,
	}, log)
}

func ProvideAdminAuditLogger(db *gorm.DB, logger zerolog.Logger) *audit.AdminAuditLogger {
	return audit.NewAdminAuditLogger(db, logger)
}

func ProvideResponseRouteReaperJob(routes responseroute.Repository, cfg *config.Config, log zerolog.Logger) *jobs.ResponseRouteReaperJob {
	return jobs.NewResponseRouteReaperJob(routes, cfg.ResponseRouteRetentionDays, log)
}

func ProvideBudgetAlertService(cfg *config.Config, repo budgetalerts.Repository, db *gorm.DB, cipher claudepool.Cipher, log zerolog.Logger) (*budgetalerts.Service, error) {
	sender, err := notifymail.New(notifymail.Config{
		Host: cfg.NotificationSMTPHost, Port: cfg.NotificationSMTPPort,
		Username: cfg.NotificationSMTPUsername, Password: cfg.NotificationSMTPPassword,
		From: cfg.NotificationSMTPFrom, RequireTLS: cfg.NotificationSMTPRequireTLS,
	})
	if err != nil {
		return nil, err
	}
	var mailer budgetalerts.Mailer
	if sender != nil {
		mailer = sender
	}
	service := budgetalerts.NewService(repo, mailer, cfg.NotificationAppURL, log.With().Str("component", "budget-alerts").Logger())
	if cfg.ClaudePoolTokenEncryptionKey != "" {
		service.Webhooks = notificationwebhook.New(notificationwebhookrepo.New(db), cipher, notifywebhook.New())
	}
	return service, nil
}

func ProvideBudgetAlertJob(svc *budgetalerts.Service, cfg *config.Config, log zerolog.Logger) *jobs.BudgetAlertJob {
	return jobs.NewBudgetAlertJob(svc, cfg.NotificationDispatchInterval, log)
}

func ProvideInsightsSummaryGenerator(cfg *config.Config, orgs *organization.Service, resolver *models.ProviderHandler, inferenceProvider *inference.InferenceProvider, pool *claudepool.Service) insightsummary.Generator {
	external := insightsummarizer.New(cfg.InsightsSummaryBaseURL, cfg.InsightsSummaryAPIKey, cfg.InsightsSummaryModel, cfg.InsightsSummaryTimeout)
	return insightsummarizer.NewRouted(orgs, resolver, inferenceProvider, insightsummarizer.ClaudePoolSessions(pool), cfg.InsightsSummaryModel, external, cfg.InsightsSummaryTimeout)
}

func ProvideAutoSetup(models *models.ModelHandler, virtual *model.VirtualModelService, policies *modelrouter.Service, orgs *organization.Service, generator insightsummary.Generator) (*autosetup.Service, error) {
	writer, ok := generator.(autosetup.Writer)
	if !ok {
		return nil, errors.New("the insights summary generator cannot try a model")
	}
	return autosetup.NewService(models, virtual, policies, orgs, writer), nil
}

func ProvideModelRouterCatalog(resolver *models.ProviderHandler) modelrouter.Catalog {
	return jevclassifier.NewCatalog(resolver)
}

func ProvideModelRouterClassifier(resolver *models.ProviderHandler, inferenceProvider *inference.InferenceProvider) modelrouter.Classifier {
	return jevclassifier.New(resolver, inferenceProvider)
}

func ProvideModelRouter(policies *modelrouter.Service, classifier modelrouter.Classifier, resolver *models.ProviderHandler, access modelrouter.AccessPolicies, spend modelrouter.EscalationSpendReader) *modelrouter.Router {
	return modelrouter.NewRouter(policies, classifier, resolver, access).CapEscalationSpend(spend)
}

func ProvideInsightsSummaryJob(svc *insightsummary.Service, cfg *config.Config, log zerolog.Logger) *jobs.InsightsSummaryJob {
	if svc == nil || !svc.Enabled() {
		return nil
	}
	return jobs.NewInsightsSummaryJob(svc, cfg.InsightsSummaryInterval, cfg.InsightsSummaryCaptureRetention, log)
}

func ProvideInsightsLinkConfig(cfg *config.Config) insightlink.Config {
	return insightlink.Config{Interval: cfg.InsightsLinkInterval, Lookback: cfg.InsightsLinkLookback, SessionGap: cfg.InsightsAPISessionGap}
}

func ProvideInsightsLinkJob(svc *insightlink.Service, log zerolog.Logger) *jobs.InsightsLinkJob {
	return jobs.NewInsightsLinkJob(svc, log)
}

func ProvideUsagePartitionJob(db *gorm.DB, cfg *config.Config, log zerolog.Logger) *jobs.UsagePartitionJob {
	return jobs.NewUsagePartitionJob(db, cfg.DBSchema, cfg.UsageRetentionDays, log)
}

type Infrastructure struct {
	DB     *gorm.DB
	Logger zerolog.Logger
}

func NewInfrastructure(
	db *gorm.DB,
	logger zerolog.Logger,
) *Infrastructure {
	return &Infrastructure{
		DB:     db,
		Logger: logger,
	}
}

var InfrastructureProvider = wire.NewSet(
	ProvideConfig,

	ProvideDatabase,
	ProvideTransactionDatabase,

	repository.RepositoryProvider,

	ProvidePricingDBSource,
	wire.Bind(new(pricing.CatalogSource), new(*pricing.DBSource)),

	CatalogAdminProvider,
	CatalogSyncProvider,

	ProvideAccessReader,
	middlewares.NewRBACMiddlewares,

	ProvideAuthSyncRecorder,
	ProvideOutboxSyncAdapter,
	wire.Bind(new(team.RBACMirror), new(*auth.OutboxSyncAdapter)),
	auth.NewProviderAPIKeyClient,
	wire.Bind(new(model.ProviderAPIKeyManager), new(*auth.ProviderAPIKeyClient)),
	auth.NewSignInSettingsClient,
	wire.Bind(new(signinsettings.Client), new(*auth.SignInSettingsClient)),
	ProvideRBACMirrorWiring,
	ProvideAuthSyncDispatcher,
	ProvideMemberFactSync,
	ProvideAuthSyncDispatcherJob,

	ProvideOrgProvisioningClient,
	ProvideOrgProvisioningDriver,
	ProvideOrgProvisioningDriverJob,
	ProvideOrgProvisioningBootstrap,
	ProvideUsageBillingStatusWiring,

	inference.NewInferenceProviderWithPool,
	ProvideTrafficLimit,

	ProvideMediaConfig,
	ProvideMediaFetcher,
	ProvideMediaStorage,

	ProvideLogger,

	ProvideJWTIssuer,
	ProvideAPIKeyValidator,
	wire.Bind(new(apikey.Validator), new(*auth.APIKeyValidator)),

	crontab.NewCrontab,

	NewInfrastructure,

	ProvideAdminAuditLogger,

	ProvideResponseRouteReaperJob,
	budgetalertrepo.NewRepository,
	wire.Bind(new(budgetalerts.Repository), new(*budgetalertrepo.Repository)),
	ProvideBudgetAlertService,
	ProvideBudgetAlertJob,
	ProvideInsightsSummaryGenerator,
	ProvideInsightsSummaryJob,
	ProvideAutoSetup,
	ProvideModelRouterCatalog,
	ProvideModelRouterClassifier,
	ProvideModelRouter,
	insightsummaryrepo.NewRepository,
	insightlinkrepo.NewRepository,
	ProvideInsightsLinkConfig,
	ProvideInsightsLinkJob,
	ProvideClaudePoolConfig,
	ProvideClaudePoolCipher,
	ProvideClaudePoolValidator,
	ProvideClaudePoolRekeyJob,
	ProvideBYOKMaintenanceJob,
	ProvideServicePrincipalNamesJob,
	ProvideOrgCredentialService,
	ProvideUsagePartitionJob,
	ProvideCaptureService,
	ProvideRequestPromptService,
	ProvideCaptureUploader,
	ProvideCaptureRetention,
	ProvideCaptureManifester,
	ProvideCaptureExporter,
	ProvideCaptureImporter,
	ProvideLangfuseSyncer,
	guardrailrepo.NewRepository,
	ProvideGuardrailService,
	ProvideOrgDomainService,
	ProvideSSOClient,
	ProvideWebSearchService,
	ProvideWebFetchHostGuard,
	ProvideOrgDomainRecheckJob,
	usagereportrepo.NewRepository,
	ProvideUsageReportService,
	ProvideWeeklySummaryService,
	ProvideSpendAlertService,
	ProvideUsageReportJob,
)

func ProvideRBACMirrorWiring(
	syncAdapter *auth.OutboxSyncAdapter,
	rbacAdminClient *auth.RBACAdminClient,
	orgSvc *organization.Service,
	teamSvc *team.Service,
	userSvc *user.Service,
	materializer *userbootstrap.Service,
	memberSync *auth.MemberFactSync,
	uow *billing.UnitOfWork,
) RBACMirrorWired {
	if syncAdapter == nil {
		return RBACMirrorWired{}
	}
	if orgSvc != nil && memberSync != nil && uow != nil {
		orgSvc.SetMemberSync(memberSync, uow)
	}
	if userSvc != nil && rbacAdminClient != nil {
		userSvc.SetPrincipalRegistrar(rbacAdminClient)
	}
	if orgSvc != nil {
		orgSvc.SetRBACMirror(syncAdapter)
		orgSvc.SetOrgSync(syncAdapter)
		orgSvc.SetOrgLifecycle(syncAdapter)
		if rbacAdminClient != nil {
			orgSvc.SetOwnershipTransferrer(auth.OrgOwnershipTransferrer{Admin: rbacAdminClient})
		}
	}
	if orgSvc != nil && teamSvc != nil {
		orgSvc.SetTeamMembershipPurger(teamSvc)
		teamSvc.SetOrgMembershipReader(orgSvc)
	}
	if teamSvc != nil && rbacAdminClient != nil {
		teamSvc.SetOwnershipTransferrer(auth.TeamOwnershipTransferrer{Admin: rbacAdminClient})
	}
	if userSvc != nil && materializer != nil {
		userSvc.AddPostUpsertHook(func(ctx context.Context, u *user.User) error {
			if u == nil {
				return nil
			}
			var email, username string
			if u.Email != nil {
				email = *u.Email
			}
			if u.Username != nil {
				username = *u.Username
			}
			_, err := materializer.Materialize(ctx, userbootstrap.Input{
				UserID:   u.ID,
				Email:    email,
				Username: username,
			})
			return err
		})
	}
	return RBACMirrorWired{}
}

func ProvidePricingDBSource(svc *model.ProviderModelService) *pricing.DBSource {
	if svc == nil {
		return pricing.NewDBSource(nil, 0)
	}
	return pricing.NewDBSource(svc, 0)
}

func ProvideOrgCredentialService(cfg *config.Config, db *gorm.DB, orgs *organization.Service, models *model.ProviderModelService, providers *model.ProviderService) *orgcredential.Service {
	var cipher orgcredential.Cipher
	if cfg.ClaudePoolTokenEncryptionKey != "" {
		c, err := claudepoolinfra.NewCipher(claudepoolinfra.KeyConfig{
			Current:    cfg.ClaudePoolTokenEncryptionKey,
			CurrentID:  cfg.ClaudePoolTokenEncryptionKeyID,
			Previous:   cfg.ClaudePoolTokenEncryptionKeyPrevious,
			PreviousID: cfg.ClaudePoolTokenEncryptionKeyIDPrevious,
		})
		if err != nil {
			log.Error().Err(err).Msg("[byok] provider-key cipher is misconfigured; provider keys cannot be stored or used")
		} else {
			cipher = c
		}
	}
	endpoints := orgcredential.EndpointConfig{
		AllowOverride: cfg.BYOKAllowEndpointOverride,
		Overrides:     orgcredential.ParseEndpointOverrides(cfg.BYOKEndpointOverrides),
	}
	if endpoints.AllowOverride && len(endpoints.Overrides) > 0 {
		log.Warn().Interface("overrides", endpoints.Overrides).
			Msg("[byok] endpoint overrides are ON: organization keys go to these URLs instead of the providers' own APIs (dev/test only)")
	}
	svc := orgcredential.NewService(listPricesRepository(orgcredentialrepo.NewPostgresRepository(db), models, providers), cipher, orgcredentialinfra.NewProber(),
		orgs, orgcredential.Config{Endpoints: endpoints})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := svc.RefreshStrict(ctx); err != nil {
		log.Warn().Err(err).Msg("[byok] cannot read the organizations whose keys must not fall back; the request path will retry")
	}
	return svc
}

func ProvideClaudePoolConfig(cfg *config.Config) claudepool.Config {
	out := claudepool.Config{
		PlatformEnabled:    cfg.ClaudePoolEnabled,
		UtilizationCeiling: cfg.ClaudePoolUtilizationCeiling,
		AffinityTTL:        cfg.ClaudePoolAffinityTTL,
		AllowedHosts:       cfg.ClaudePoolAllowedHosts,
		MaxRetries:         cfg.ClaudePoolMaxRetries,
	}
	if store := claudePoolAffinityStore(cfg); store != nil {
		out.AffinityStore = store
	}
	return out
}

var (
	claudePoolAffinityOnce  sync.Once
	claudePoolAffinityRedis *claudepoolinfra.RedisAffinityStore
)

func claudePoolAffinityStore(cfg *config.Config) *claudepoolinfra.RedisAffinityStore {
	if cfg == nil || !cfg.ClaudePoolEnabled || strings.TrimSpace(cfg.RedisURL) == "" {
		return nil
	}
	claudePoolAffinityOnce.Do(func() {
		client, err := redisinfra.NewUniversalClient(cfg)
		if err != nil {
			log.Warn().Err(err).Msg("[claudepool] redis unavailable; credential affinity stays per replica")
			return
		}
		claudePoolAffinityRedis = claudepoolinfra.NewRedisAffinityStore(client)
		log.Info().Msg("[claudepool] credential affinity is shared across replicas through redis")
	})
	return claudePoolAffinityRedis
}

func ProvideClaudePoolCipher(cfg *config.Config) (claudepool.Cipher, error) {
	key := cfg.ClaudePoolTokenEncryptionKey
	if key == "" && !cfg.ClaudePoolEnabled {
		key = "claude-pool-disabled-placeholder-key"
	}
	return claudepoolinfra.NewCipher(claudepoolinfra.KeyConfig{
		Current:              key,
		CurrentID:            cfg.ClaudePoolTokenEncryptionKeyID,
		Previous:             cfg.ClaudePoolTokenEncryptionKeyPrevious,
		PreviousID:           cfg.ClaudePoolTokenEncryptionKeyIDPrevious,
		LegacySecret:         cfg.ModelProviderSecret,
		LegacySecretPrevious: cfg.ModelProviderSecretPrevious,
	})
}

func ProvideClaudePoolValidator(cfg *config.Config) (claudepool.TokenValidator, error) {
	hosts := cfg.ClaudePoolAllowedHosts
	if len(hosts) == 0 {
		hosts = []string{"api.anthropic.com"}
	}
	return claudepoolinfra.NewValidator(cfg.ClaudePoolValidationBaseURL, hosts)
}

func ProvideBYOKMaintenanceJob(svc *orgcredential.Service, log zerolog.Logger) *jobs.BYOKMaintenanceJob {
	return jobs.NewBYOKMaintenanceJob(svc, log)
}

func ProvideClaudePoolRekeyJob(svc *claudepool.Service, cfg *config.Config, log zerolog.Logger) *jobs.ClaudePoolRekeyJob {
	return jobs.NewClaudePoolRekeyJob(svc, cfg.ClaudePoolEnabled, log)
}
