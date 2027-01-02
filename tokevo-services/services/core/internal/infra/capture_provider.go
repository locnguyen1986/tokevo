package infrastructure

import (
	"context"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/content/capture"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/infra/capturestore"
	claudepoolinfra "tokevo/core/internal/infra/claudepool"
	"tokevo/core/internal/infra/database"
	"tokevo/core/internal/infra/database/repository/content/capturerepo"
	"tokevo/core/internal/infra/langfuse"
)

func ProvideCaptureService(cfg *config.Config, coreDB *gorm.DB, orgs *organization.Service, log zerolog.Logger) *capture.Service {
	l := log.With().Str("component", "capture").Logger()
	ccfg := capture.Config{
		Enabled: cfg.CaptureEnabled, QueueSize: cfg.CaptureQueueSize, BatchRows: cfg.CaptureBatchRows,
		FlushInterval: cfg.CaptureFlushInterval, MaxResponseBytes: cfg.CaptureMaxResponseBytes,
		MemoryBudgetBytes: cfg.CaptureMemoryBudgetBytes, OutboxMaxBytes: cfg.CaptureOutboxMaxBytes,
		PolicyTTL: cfg.CapturePolicyTTL, UploadWorkers: cfg.CaptureUploadWorkers, UploadInterval: cfg.CaptureUploadInterval,
		MaxAttempts: cfg.CaptureMaxAttempts, PlatformQuotaBytes: cfg.CapturePlatformQuota,
		AllowPrivateEndpoints: cfg.CaptureDestinationAllowPrivateEndpoints,
	}
	if cfg.CaptureDestinationAllowPrivateEndpoints {
		l.Warn().Msg("CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS is on: organization buckets may reach http and private addresses (local development only)")
	}
	if !cfg.CaptureEnabled {
		return capture.NewService(ccfg, nil, orgs, nil, nil, l)
	}
	db := coreDB
	dsn := cfg.CaptureDBDSN
	if dsn == "" {
		dsn = cfg.GetDatabaseWriteDSN()
	}
	if bound, err := dbutil.WithSearchPath(dsn, cfg.DBSchema); err == nil {
		if pool, err := database.Connect(database.Config{DatabaseURL: bound, MaxIdle: 2, MaxOpen: max(cfg.CaptureDBMaxOpen, 1),
			MaxLifetime: 30 * time.Minute, LogLevel: gormlogger.Silent}); err == nil {
			db = pool
		} else {
			l.Warn().Err(err).Msg("capture pool could not be opened; using the core pool")
		}
	}
	repo := capturerepo.New(db)
	platform := capturePlatformStore(cfg, repo, l)
	var cipher capture.Cipher
	if cfg.ClaudePoolTokenEncryptionKey != "" {
		c, err := claudepoolinfra.NewCipher(claudepoolinfra.KeyConfig{
			Current: cfg.ClaudePoolTokenEncryptionKey, CurrentID: cfg.ClaudePoolTokenEncryptionKeyID,
			Previous: cfg.ClaudePoolTokenEncryptionKeyPrevious, PreviousID: cfg.ClaudePoolTokenEncryptionKeyIDPrevious,
		})
		if err != nil {
			l.Error().Err(err).Msg("capture destination cipher is misconfigured; organization buckets cannot be stored")
		} else {
			cipher = c
		}
	}
	return capture.NewService(ccfg, repo, orgs, capturestore.NewFactory(platform, cfg.CaptureDestinationAllowPrivateEndpoints), cipher, l)
}

type platformBackendRecord interface {
	PlatformBackend(ctx context.Context) (string, error)
	ClaimPlatformBackend(ctx context.Context, configured string) (string, error)
}

func capturePlatformStore(cfg *config.Config, rec platformBackendRecord, l zerolog.Logger) capture.ObjectStore {
	if strings.TrimSpace(cfg.ArchiveS3Bucket) != "" {
		s, err := capturestore.New(capturestore.Config{Endpoint: cfg.ArchiveS3Endpoint, Region: cfg.ArchiveS3Region,
			Bucket: cfg.ArchiveS3Bucket, Prefix: cfg.CaptureS3KeyPrefix, AccessKeyID: cfg.ArchiveS3AccessKeyID,
			SecretKey: cfg.ArchiveS3SecretAccessKey, UsePathStyle: cfg.ArchiveS3UsePathStyle})
		if err != nil {
			l.Error().Err(err).Msg("capture platform bucket (ARCHIVE_S3_*) is misconfigured; no platform store, only organization buckets can be used")
			return nil
		}
		if !backendAdmitted(rec, capturestore.BackendS3, l) {
			return nil
		}
		if cfg.CaptureLocalStoragePath != "" {
			l.Warn().Msg("CAPTURE_LOCAL_STORAGE_PATH is ignored: the ARCHIVE_S3_* platform bucket is configured and takes precedence")
		}
		return s
	}
	if cfg.CaptureLocalStoragePath != "" {
		if !backendNotOwnedElsewhere(rec, capturestore.BackendLocal, l) {
			return nil
		}
		s, err := capturestore.NewLocal(cfg.CaptureLocalStoragePath, cfg.CaptureS3KeyPrefix)
		if err != nil {
			l.Error().Err(err).Msg("capture local storage unusable; only organization buckets can be used")
			return nil
		}
		if !backendAdmitted(rec, capturestore.BackendLocal, l) {
			_ = s.Close()
			return nil
		}
		l.Info().Str("path", s.Root()).Msg("capture platform store is local disk (CAPTURE_LOCAL_STORAGE_PATH; single host, no presigned links)")
		return s
	}
	l.Info().Msg("no platform capture store (ARCHIVE_S3_BUCKET and CAPTURE_LOCAL_STORAGE_PATH unset); organizations need their own destination")
	return nil
}

func backendNotOwnedElsewhere(rec platformBackendRecord, configured string, l zerolog.Logger) bool {
	if rec == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	owner, err := rec.PlatformBackend(ctx)
	if err != nil {
		l.Error().Err(err).Msg("capture platform store NOT started: the platform capture backend owner could not be read")
		return false
	}
	if owner != "" && owner != configured {
		logBackendMismatch(l, owner, configured)
		return false
	}
	return true
}

func logBackendMismatch(l zerolog.Logger, owner, configured string) {
	l.Error().Str("recorded_backend", owner).Str("configured_backend", configured).
		Msg("capture platform store NOT started: the platform capture objects belong to the recorded backend, not the configured one; " +
			"starting it would point existing records, sessions, exports and blocks at a store that never held them. " +
			"To keep serving them, restore the previous configuration. To move them, follow the documented procedure " +
			"(tokevo-services/docs/reference/data-capture.md, Storage layout): stop every core instance and let it drain, " +
			"keep all of them stopped, make the final copy of every platform object to the new backend under the same keys, " +
			"verify the copy (keys and sizes or checksums), then record the new owner with this upsert " +
			"(an inferred S3 owner may have no row yet, so a plain UPDATE could change nothing): " +
			capturerepo.RecordOwnerSQL(configured) + " " +
			"Verify it with SELECT backend FROM capture_platform_backend; (one row, '" + configured + "'), " +
			"change the configuration, and only then start core again. The owner is checked when a store starts, " +
			"so it does not fence a core that is still running")
}

func backendAdmitted(rec platformBackendRecord, configured string, l zerolog.Logger) bool {
	if rec == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	owner, err := rec.ClaimPlatformBackend(ctx, configured)
	if err != nil {
		l.Error().Err(err).Msg("capture platform store NOT started: the platform capture backend owner could not be recorded or read")
		return false
	}
	if owner != configured {
		logBackendMismatch(l, owner, configured)
		return false
	}
	return true
}

func ProvideCaptureUploader(svc *capture.Service, log zerolog.Logger) *capture.Uploader {
	return capture.NewUploader(svc, log)
}

func ProvideCaptureRetention(svc *capture.Service, cfg *config.Config, log zerolog.Logger) *capture.Retention {
	return capture.NewRetention(svc, cfg.CaptureRetentionInterval, log)
}

func ProvideCaptureManifester(svc *capture.Service, log zerolog.Logger) *capture.Manifester {
	return capture.NewManifester(svc, 2*time.Minute, log)
}

func ProvideCaptureImporter(svc *capture.Service, cfg *config.Config, log zerolog.Logger) *capture.Importer {
	return capture.NewImporter(svc, langfuse.New(cfg.CaptureDestinationAllowPrivateEndpoints), log)
}

func ProvideLangfuseSyncer(svc *capture.Service, cfg *config.Config, log zerolog.Logger) *capture.Syncer {
	return capture.NewSyncer(svc, langfuse.New(cfg.CaptureDestinationAllowPrivateEndpoints), log)
}

func ProvideCaptureExporter(svc *capture.Service, log zerolog.Logger) *capture.Exporter {
	return capture.NewExporter(svc, 5*time.Second, log)
}
