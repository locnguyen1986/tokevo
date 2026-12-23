package runtime

import (
	"testing"
	"time"

	"tokevo/core/internal/domain/billing/billingcharge"
)

func gaugeValue(t *testing.T, name string) float64 {
	t.Helper()
	families, err := promRegistry.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, fam := range families {
		if fam.GetName() != name {
			continue
		}
		metrics := fam.GetMetric()
		if len(metrics) != 1 {
			t.Fatalf("%s has %d children, want 1 unlabelled series", name, len(metrics))
		}
		return metrics[0].GetGauge().GetValue()
	}
	t.Fatalf("%s is not registered; a gauge nothing exposes is not an alert", name)
	return 0
}

func TestTheOutboxGaugesStartUnknown(t *testing.T) {
	var sink billingSettlementMetrics
	sink.ChargeOutboxLag(4, time.Second, 1)
	sink.ReconcileState(2, 3)
	sink.UncertainBacklog(5)
	sink.BreakerWorkPending(6)

	markBillingGaugesUnknown()
	for _, name := range []string{
		"tokevo_billing_charge_outbox_pending",
		"tokevo_billing_charge_outbox_oldest_seconds",
		"tokevo_billing_charge_outbox_dead_lettered",
		"tokevo_billing_reconcile_inconsistent",
		"tokevo_billing_reconcile_undelivered",
		"tokevo_billing_attempts_uncertain",
		"tokevo_billing_breaker_work_pending",
	} {
		if got := gaugeValue(t, name); got != -1 {
			t.Errorf("%s = %v before the first pass, want -1. A zero here is a positive "+
				"claim that no money is outstanding, made by a process that has not looked",
				name, got)
		}
	}
}

func TestTheFinalizerSentinelsReachTheGaugeUnclamped(t *testing.T) {
	var sink billingSettlementMetrics

	sink.UncertainBacklog(billingcharge.UnknownCount)
	if got := gaugeValue(t, "tokevo_billing_attempts_uncertain"); got != -1 {
		t.Errorf("attempts_uncertain = %v, want the -1 sentinel", got)
	}
	sink.BreakerWorkPending(billingcharge.UnknownCount)
	if got := gaugeValue(t, "tokevo_billing_breaker_work_pending"); got != -1 {
		t.Errorf("breaker_work_pending = %v, want the -1 sentinel", got)
	}
}

func TestTheSentinelReachesTheGaugeUnclamped(t *testing.T) {
	var sink billingSettlementMetrics

	sink.ChargeOutboxLag(41, 7*time.Second, 2)
	if got := gaugeValue(t, "tokevo_billing_charge_outbox_pending"); got != 41 {
		t.Fatalf("pending = %v, want 41", got)
	}

	sink.ChargeOutboxLag(billingcharge.UnknownCount, billingcharge.UnknownAge,
		billingcharge.UnknownCount)
	if got := gaugeValue(t, "tokevo_billing_charge_outbox_pending"); got != -1 {
		t.Errorf("pending = %v, want the -1 sentinel", got)
	}
	if got := gaugeValue(t, "tokevo_billing_charge_outbox_oldest_seconds"); got != -1 {
		t.Errorf("oldest_seconds = %v, want the -1 sentinel — the duration sentinel has to "+
			"survive the conversion to seconds", got)
	}
	if got := gaugeValue(t, "tokevo_billing_charge_outbox_dead_lettered"); got != -1 {
		t.Errorf("dead_lettered = %v, want the -1 sentinel", got)
	}
}

func TestOnlyTheDispatcherWritesTheDeadLetterGauge(t *testing.T) {
	var sink billingSettlementMetrics

	sink.ChargeOutboxLag(0, 0, 9)
	if got := gaugeValue(t, "tokevo_billing_charge_outbox_dead_lettered"); got != 9 {
		t.Fatalf("dead_lettered = %v, want 9 from the dispatcher", got)
	}

	sink.ReconcileState(0, 3)
	if got := gaugeValue(t, "tokevo_billing_charge_outbox_dead_lettered"); got != 9 {
		t.Errorf("dead_lettered = %v after a reconciler pass, want the dispatcher's 9 "+
			"untouched — one loop owns the series", got)
	}
	if got := gaugeValue(t, "tokevo_billing_reconcile_undelivered"); got != 3 {
		t.Errorf("reconcile_undelivered = %v, want 3", got)
	}
}

func TestTheJobPanicCounterIsRegisteredPerLoop(t *testing.T) {
	var sink billingSettlementMetrics
	sink.CyclePanic("billing_charge_dispatcher")
	sink.CyclePanic("billing_settlement_reconciler")
	sink.CyclePanic("billing_charge_dispatcher")

	families, err := promRegistry.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	got := map[string]float64{}
	for _, fam := range families {
		if fam.GetName() != "tokevo_billing_settlement_job_panics_total" {
			continue
		}
		for _, m := range fam.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "loop" {
					got[l.GetValue()] = m.GetCounter().GetValue()
				}
			}
		}
	}
	if got["billing_charge_dispatcher"] != 2 || got["billing_settlement_reconciler"] != 1 {
		t.Errorf("panics by loop = %v, want {charge_dispatcher: 2, reconciler: 1}", got)
	}
}

func TestTheSettlementOutcomeCollectorsAreRegistered(t *testing.T) {
	families, err := promRegistry.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	seen := map[string]bool{}
	for _, fam := range families {
		seen[fam.GetName()] = true
	}
	if !seen["tokevo_billing_settled_charge_usd_total"] {
		t.Error("tokevo_billing_settled_charge_usd_total is not on the registry; the " +
			"settlement collectors were never registered")
	}
	for _, metric := range []string{"tokevo_billing_negative_margin_total", "tokevo_billing_negative_margin_usd_total"} {
		if !seen[metric] {
			t.Errorf("%s is not on the registry", metric)
		}
	}
}
