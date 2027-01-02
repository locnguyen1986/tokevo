package runtime

import (
	"gorm.io/gorm"

	"tokevo/core/internal/bootstrap/httpserver"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingoutbox"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/domain/usage/usagereport"

	"tokevo/core/internal/domain/content/capture"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/infra/crontab"
	"tokevo/core/internal/infra/jobs"
)

type Mode string

const (
	ModeCore Mode = "core"
)

type Application struct {
	OutcomeService           *outcome.Service
	HTTPServer               *httpserver.HTTPServer
	Crontab                  *crontab.Crontab
	ResponseRouteReaperJob   *jobs.ResponseRouteReaperJob
	BudgetAlertJob           *jobs.BudgetAlertJob
	CaptureService           *capture.Service
	CaptureUploader          *capture.Uploader
	CaptureRetention         *capture.Retention
	CaptureManifester        *capture.Manifester
	CaptureExporter          *capture.Exporter
	CaptureImporter          *capture.Importer
	LangfuseSyncer           *capture.Syncer
	UsageReportJob           *usagereport.Job
	GuardrailService         *guardrail.Service
	InsightsSummaryJob       *jobs.InsightsSummaryJob
	InsightsLinkJob          *jobs.InsightsLinkJob
	AuthSyncDispatcherJob    *jobs.AuthSyncDispatcherJob
	OrgProvisioningDriverJob *jobs.OrgProvisioningDriverJob
	OrgDomainRecheckJob      *jobs.OrgDomainRecheckJob

	BillingAdmissionReaperJob     *jobs.BillingAdmissionReaperJob
	BillingLifecycleDispatcherJob *jobs.BillingLifecycleDispatcherJob

	BillingCoordinator *billingadmission.Coordinator
	BillingOutbox      *billingoutbox.Service

	BillingChargeDispatcherJob     *jobs.BillingChargeDispatcherJob
	BillingSettlementFinalizerJob  *jobs.BillingSettlementFinalizerJob
	BillingSettlementReconcilerJob *jobs.BillingSettlementReconcilerJob

	BillingSettlementOps *billingsettle.Ops

	UsageTrackingService     *usagetracking.Service
	UsageJournalDB           *gorm.DB
	UsagePartitionJob        *jobs.UsagePartitionJob
	ClaudePoolRekeyJob       *jobs.ClaudePoolRekeyJob
	BYOKMaintenanceJob       *jobs.BYOKMaintenanceJob
	ServicePrincipalNamesJob *jobs.ServicePrincipalNamesJob
}
