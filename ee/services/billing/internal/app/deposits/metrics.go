package deposits

import (
	"github.com/prometheus/client_golang/prometheus"

	"tokevo/contract/serviceruntime"
)

type Metrics struct {
	DepositsCredited             *prometheus.CounterVec
	InboxProcessed               *prometheus.CounterVec
	VerificationRefused          *prometheus.CounterVec
	StuckInboxEvents             prometheus.Gauge
	NonterminalDeposits          prometheus.Gauge
	OldestNonterminalAgeSeconds  prometheus.Gauge
	ParkedDeposits               prometheus.Gauge
	OldestParkedAgeSeconds       prometheus.Gauge
	ReconcileSweeps              *prometheus.CounterVec
	JobPanics                    *prometheus.CounterVec
	JobLastSuccess               *prometheus.GaugeVec
	TerminalGraceRevisits        prometheus.Counter
	LateSettlements              prometheus.Counter
	MetadataRecoveries           *prometheus.CounterVec
	RedrivesParked               prometheus.Counter
	CandidateSessions            *prometheus.CounterVec
	Disputes                     *prometheus.CounterVec
	ExternalRefunds              *prometheus.CounterVec
	RefundOrdersInFlight         prometheus.Gauge
	RefundReservedAmount         prometheus.Gauge
	RefundOldestInFlight         prometheus.Gauge
	Refunds                      *prometheus.CounterVec
	DisputeLossExposure          prometheus.Counter
	DisputeLoss                  prometheus.Counter
	ExternalRefundLoss           prometheus.Counter
	OpenDisputes                 prometheus.Gauge
	OldestOpenDisputeAgeSeconds  prometheus.Gauge
	FrozenWallets                prometheus.Gauge
	AutotopupRuns                *prometheus.CounterVec
	AutotopupDisabledWallets     prometheus.Gauge
	DisputeDiscoveryTruncated    *prometheus.CounterVec
	DisputeDiscoveryWatermarkAge *prometheus.GaugeVec
	DisputeDiscoveryItems        *prometheus.CounterVec
}

func NewMetrics() *Metrics {
	m := &Metrics{
		DepositsCredited: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_deposits_credited_total",
			Help: "Deposit settlement commands that reached the ledger, by outcome.",
		}, []string{"outcome"}),
		InboxProcessed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_inbox_events_total",
			Help: "Provider inbox events by processing outcome.",
		}, []string{"outcome"}),
		VerificationRefused: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_payment_verification_refused_total",
			Help: "Provider payments refused before crediting, by the field that disagreed.",
		}, []string{"field"}),
		StuckInboxEvents: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_inbox_stuck_events",
			Help: "Inbox events not processed for longer than the stuck threshold.",
		}),
		NonterminalDeposits: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_deposits_nonterminal",
			Help: "Deposits the reconcile sweep is still visiting.",
		}),
		OldestNonterminalAgeSeconds: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_deposits_oldest_nonterminal_age_seconds",
			Help: "Age of the oldest nonterminal deposit, in seconds. From an aggregate over " +
				"every such deposit, never from the sweep's LIMITed page.",
		}),
		ParkedDeposits: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_deposits_parked",
			Help: "Deposits the machine handed to an operator and no sweep will visit again. " +
				"Each one is a payment that cannot move without a human.",
		}),
		OldestParkedAgeSeconds: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_deposits_oldest_parked_age_seconds",
			Help: "Seconds since the oldest still-parked deposit was parked — how long a payment " +
				"has been waiting for a person.",
		}),
		ReconcileSweeps: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_reconcile_sweeps_total",
			Help: "Reconcile sweep runs by kind and outcome. `outcome=skipped_lock` is a tick " +
				"whose lease was held by another replica — normal on N replicas, and a stuck " +
				"lease when it is the ONLY outcome a job records.",
		}, []string{"kind", "outcome"}),
		JobPanics: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_job_panics_total",
			Help: "Background cycles that panicked and were recovered, by job. Never expected: " +
				"any increment is a bug, and the loop skipped a pass to stay alive.",
		}, []string{"job"}),
		JobLastSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "tokevo_billing_job_last_success_timestamp_seconds",
			Help: "Unix time at which each billing background job last completed a clean pass. " +
				"The staleness signal: every other sweep metric is a gauge that holds its last " +
				"healthy value when the job stops running. Alert on " +
				"max by (job) — the lease means one replica does the work.",
		}, []string{"job"}),
		TerminalGraceRevisits: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "tokevo_billing_deposit_grace_revisits_total",
			Help: "Negative-terminal deposits re-read inside the late-settlement grace window.",
		}),
		LateSettlements: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "tokevo_billing_deposit_late_settlements_total",
			Help: "Payments credited after the provider had already refused them.",
		}),
		MetadataRecoveries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_metadata_recoveries_total",
			Help: "Settlements attributable only through provider metadata, by outcome.",
		}, []string{"outcome"}),
		RedrivesParked: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "tokevo_billing_checkout_redrives_parked_total",
			Help: "Crashed checkout creates left for an operator because the provider's " +
				"idempotency retention had lapsed.",
		}),
		CandidateSessions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_candidate_sessions_total",
			Help: "Operator-supplied checkout sessions offered for a parked deposit, by outcome.",
		}, []string{"outcome"}),
		Disputes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_disputes_total",
			Help: "Dispute settlements by outcome.",
		}, []string{"outcome"}),
		ExternalRefunds: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_external_refunds_total",
			Help: "Refunds issued outside our refund flow, by outcome.",
		}, []string{"outcome"}),
		Refunds: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_refunds_total",
			Help: "Our own refund saga's steps, by outcome.",
		}, []string{"outcome"}),
		RefundOrdersInFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_refund_orders_in_flight",
			Help: "Refund orders that still owe an outcome (no LIMIT applied).",
		}),
		RefundReservedAmount: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_refund_reserved_usd",
			Help: "Customer credit currently unspendable because a refund is mid-flight.",
		}),
		RefundOldestInFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_refund_oldest_in_flight_seconds",
			Help: "Age of the oldest in-flight refund order. The paging signal.",
		}),
		DisputeLossExposure: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "tokevo_billing_reversal_platform_loss_exposure_total",
			Help: "Platform loss EXPOSURE from reversals: the fee a chargeback reclaimed plus any " +
				"withdrawal beyond a deposit's remaining reversible exposure. A bound on what is " +
				"lost if the dispute stands, not a realized loss, and never customer debt.",
		}),
		DisputeLoss: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "tokevo_billing_reversal_platform_loss_total",
			Help: "REALIZED platform loss from DISPUTES only: the uncovered part of a withdrawal on " +
				"a dispute that was LOST. A won dispute returns the gross withdrawal, so it books " +
				"nothing here, and an external refund books to " +
				"tokevo_billing_external_refund_platform_loss_total instead.",
		}),
		ExternalRefundLoss: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "tokevo_billing_external_refund_platform_loss_total",
			Help: "REALIZED platform loss from refunds issued OUTSIDE our refund flow: the part " +
				"of such a refund no deposit exposure covered — our fee, or exposure an earlier " +
				"reversal already took. Counted on the partially covered AND the fully " +
				"uncovered ones, the latter anchored on the refund's `external_refund_settlements` " +
				"row rather than on a ledger effect it does not have (LG-7a forbids a " +
				"zero-amount row). AT-MOST-ONCE, not exactly-once: the anchor commits with the " +
				"money, the counter is incremented after, and a crash in between drops that " +
				"refund's loss from this series permanently — a process-local counter cannot be " +
				"committed with a database transaction. Treat it as a monitoring signal; " +
				"`SELECT sum(platform_loss) FROM external_refund_settlements` is the accounting " +
				"answer and is exact. Never customer debt, and never a chargeback loss.",
		}),
		OpenDisputes: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_disputes_open",
			Help: "Disputes and inquiries still holding a wallet's freeze.",
		}),
		OldestOpenDisputeAgeSeconds: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_disputes_oldest_open_age_seconds",
			Help: "Age of the oldest open dispute, in seconds.",
		}),
		FrozenWallets: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_wallets_frozen_by_dispute",
			Help: "Wallets frozen while a dispute is open — the customer-visible consequence.",
		}),
		AutotopupRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_autotopup_runs_total",
			Help: "Auto top-up attempts by outcome.",
		}, []string{"outcome"}),
		AutotopupDisabledWallets: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_autotopup_disabled_wallets",
			Help: "Wallets whose auto top-up the job switched off after repeated declines.",
		}),
		DisputeDiscoveryTruncated: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_dispute_discovery_truncated_total",
			Help: "Dispute discovery passes that did not advance their watermark, by provider and reason.",
		}, []string{"provider", "reason"}),
		DisputeDiscoveryWatermarkAge: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "tokevo_billing_dispute_discovery_watermark_age_seconds",
			Help: "How far the dispute discovery watermark lags the pass clock, by provider.",
		}, []string{"provider"}),
		DisputeDiscoveryItems: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_dispute_discovery_items_total",
			Help: "Disputes the discovery pass listed, by provider and outcome.",
		}, []string{"provider", "outcome"}),
	}
	serviceruntime.RegisterMetrics(
		m.DepositsCredited, m.InboxProcessed, m.VerificationRefused,
		m.StuckInboxEvents, m.NonterminalDeposits, m.OldestNonterminalAgeSeconds,
		m.ParkedDeposits, m.OldestParkedAgeSeconds,
		m.JobPanics, m.JobLastSuccess,
		m.ReconcileSweeps, m.TerminalGraceRevisits, m.LateSettlements,
		m.MetadataRecoveries, m.RedrivesParked, m.CandidateSessions,
		m.Disputes, m.ExternalRefunds, m.Refunds, m.RefundOrdersInFlight,
		m.RefundReservedAmount, m.RefundOldestInFlight,
		m.DisputeLoss, m.DisputeLossExposure, m.ExternalRefundLoss,
		m.OpenDisputes, m.OldestOpenDisputeAgeSeconds, m.FrozenWallets,
		m.AutotopupRuns, m.AutotopupDisabledWallets,
		m.DisputeDiscoveryTruncated, m.DisputeDiscoveryWatermarkAge, m.DisputeDiscoveryItems,
	)
	return m
}

func (s *Service) markJobSuccess(job string) {
	if s == nil || s.metrics == nil || s.metrics.JobLastSuccess == nil {
		return
	}
	s.metrics.JobLastSuccess.WithLabelValues(job).Set(float64(s.now().Unix()))
}

func (s *Service) countJobPanic(job string) {
	if s == nil || s.metrics == nil || s.metrics.JobPanics == nil {
		return
	}
	s.metrics.JobPanics.WithLabelValues(job).Inc()
}

func (s *Service) countSweep(kind, outcome string) {
	if s == nil || s.metrics == nil || s.metrics.ReconcileSweeps == nil {
		return
	}
	s.metrics.ReconcileSweeps.WithLabelValues(kind, outcome).Inc()
}
