package runtime

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog/log"

	"tokevo/contract/serviceruntime"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/insights/mcpactivity"
	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/domain/platform/jobmetrics"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/insights/insightsmcp"
	coreauth "tokevo/core/internal/handlers/platform/auth"
)

var promRegistry = prometheus.NewRegistry()

var (
	runtimeModeGauge = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_runtime_mode",
		Help: "Mode label for this binary; constant 1.",
	}, []string{"mode"})

	jwksLastRefreshGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_gateway_jwks_last_refresh_seconds_ago",
		Help: "Seconds since the JWKS client last fetched a fresh document. -1 if it has never succeeded.",
	})

	peerReachableGauge = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_peer_reachable",
		Help: "1 when the peer service was reachable on the last probe, else 0.",
	}, []string{"peer"})

	peerReachableAgeGauge = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "tokevo_peer_reachable_age_seconds",
		Help: "Seconds since the last peer reachability probe.",
	}, []string{"peer"})
)

func init() {
	promRegistry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewBuildInfoCollector(),
		runtimeModeGauge,
		jwksLastRefreshGauge,
		peerReachableGauge,
		peerReachableAgeGauge,
	)
	promRegistry.MustRegister(usagetracking.PrometheusCollectors()...)
	promRegistry.MustRegister(authsync.PrometheusCollectors()...)
	promRegistry.MustRegister(inferencemetrics.PrometheusCollectors()...)
	promRegistry.MustRegister(jobmetrics.PrometheusCollectors()...)
	promRegistry.MustRegister(insightsmcp.PrometheusCollectors()...)
	promRegistry.MustRegister(mcpactivity.PrometheusCollectors()...)
	promRegistry.MustRegister(model.CatalogPrometheusCollectors()...)
	jwksLastRefreshGauge.Set(-1)
}

type metricsState struct {
	mu        sync.RWMutex
	mode      Mode
	peerLabel string
	jwks      *coreauth.JWKSClient
}

var metrics = &metricsState{}

func setMode(m Mode) {
	metrics.mu.Lock()
	metrics.mode = m
	metrics.peerLabel = "db"
	metrics.mu.Unlock()
	runtimeModeGauge.WithLabelValues(string(m)).Set(1)
}

func setJWKSClient(c *coreauth.JWKSClient) {
	metrics.mu.Lock()
	metrics.jwks = c
	metrics.mu.Unlock()
}

func pollJWKSAge() {
	metrics.mu.RLock()
	jwks := metrics.jwks
	metrics.mu.RUnlock()
	if jwks == nil {
		jwksLastRefreshGauge.Set(-1)
		return
	}
	age := jwks.LastRefreshAge()
	if age < 0 {
		jwksLastRefreshGauge.Set(-1)
		return
	}
	jwksLastRefreshGauge.Set(age.Seconds())
}

func startMetricsListener(ctx context.Context, port int) {
	if port <= 0 {
		log.Warn().Msg("metrics: MetricsPort <= 0; metrics listener disabled")
		return
	}
	mux := http.NewServeMux()
	promHandler := promhttp.HandlerFor(promRegistry, promhttp.HandlerOpts{
		Registry:          promRegistry,
		EnableOpenMetrics: true,
	})
	mux.HandleFunc("/metrics", promHandler.ServeHTTP)
	addr := serviceruntime.ListenAddr(port)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Info().Int("port", port).Msg("metrics: listener starting")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error().Err(err).Int("port", port).Msg("metrics: listener exited")
		}
	}()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				pollJWKSAge()
			}
		}
	}()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
}
