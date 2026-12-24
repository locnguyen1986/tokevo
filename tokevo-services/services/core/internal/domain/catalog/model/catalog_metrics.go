package model

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/rs/zerolog/log"
)

var (
	catalogOfferingPaused = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_catalog_offering_paused_total",
		Help: "Offerings a provider sync paused, by reason (missed_syncs: the provider stopped listing the model).",
	}, []string{"reason"})

	catalogOfferingResumed = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "tokevo_catalog_offering_resumed_total",
		Help: "Offerings a provider sync resumed because the provider listed the model again.",
	})

	catalogLastOfferingGone = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "tokevo_catalog_last_offering_gone_total",
		Help: "Syncs that left an offering running although its provider stopped listing the model, or paused although it is listed again, because routing would otherwise select a missing or unbillable offering for its model key.",
	})

	catalogLastOfferingAtRisk = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_catalog_last_offering_at_risk",
		Help: "Per provider, the offerings its latest miss-counting sync left running although missing for two or more syncs, or left paused although listed again, because routing would otherwise select a missing or unbillable offering for their model key.",
	}, []string{"provider"})

	catalogInboxRows = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_catalog_inbox_rows",
		Help: "Rows in each Discovery inbox view (new, price_changed, gone), refreshed after each inbox-mode sync.",
	}, []string{"view"})
)

func CatalogPrometheusCollectors() []prometheus.Collector {
	return []prometheus.Collector{catalogOfferingPaused, catalogOfferingResumed, catalogLastOfferingGone, catalogLastOfferingAtRisk, catalogInboxRows}
}

func refreshInboxGauge(ctx context.Context, repo DiscoveryRepository) {
	if repo == nil {
		return
	}
	for _, view := range []InboxView{InboxViewNew, InboxViewPriceChanged, InboxViewGone} {
		rows, err := repo.ListView(ctx, view, nil)
		if err != nil {
			log.Warn().Err(err).Str("view", string(view)).Msg("model discovery: could not count the inbox view")
			continue
		}
		catalogInboxRows.WithLabelValues(string(view)).Set(float64(len(rows)))
	}
}
