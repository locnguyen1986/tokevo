package serviceruntime

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/grafana/pyroscope-go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

func InitOTel(serviceName string) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	if serviceName != "" && strings.TrimSpace(Env("OTEL_SERVICE_NAME", "")) == "" {
		_ = os.Setenv("OTEL_SERVICE_NAME", serviceName)
	}
}

var (
	metricsRegistryOnce sync.Once
	metricsRegistry     *prometheus.Registry
)

func MetricsRegistry() *prometheus.Registry {
	metricsRegistryOnce.Do(func() { metricsRegistry = prometheus.NewRegistry() })
	return metricsRegistry
}

func RegisterMetrics(cs ...prometheus.Collector) {
	reg := MetricsRegistry()
	for _, c := range cs {
		if err := reg.Register(c); err != nil {
			var already prometheus.AlreadyRegisteredError
			if errors.As(err, &already) {
				continue
			}
			log.Warn().Err(err).Msg("metrics collector registration failed")
		}
	}
}

func StartMetricsListener(ctx context.Context, serviceName string, port int) {
	if port <= 0 {
		log.Warn().Str("service", serviceName).Msg("metrics listener disabled")
		return
	}
	registry := MetricsRegistry()
	RegisterMetrics(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewBuildInfoCollector(),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Name:        "tokevo_service_up",
			Help:        "Constant 1 while the service process is alive.",
			ConstLabels: prometheus.Labels{"service": serviceName},
		}, func() float64 { return 1 }),
	)
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{
		Registry:          registry,
		EnableOpenMetrics: true,
	}))
	srv := &http.Server{Addr: ListenAddr(port), Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Info().Str("service", serviceName).Int("port", port).Msg("metrics listener starting")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error().Err(err).Str("service", serviceName).Int("port", port).Msg("metrics listener exited")
		}
	}()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
}

func StartPyroscope(serviceName string) func() {
	if !BoolEnv("PYROSCOPE_ENABLED") {
		return func() {}
	}
	cfg := pyroscope.Config{
		ApplicationName: serviceName,
		ServerAddress:   Env("PYROSCOPE_SERVER_ADDRESS", "http://pyroscope:4040"),
		Tags: map[string]string{
			"service":      serviceName,
			"environment":  Env("ENVIRONMENT", "development"),
			"version":      Env("VERSION_TAG", "dev"),
			"git_sha":      Env("GIT_SHA", Env("VERSION_TAG", "dev")),
			"runtime_mode": serviceName,
		},
		ProfileTypes: []pyroscope.ProfileType{
			pyroscope.ProfileCPU,
			pyroscope.ProfileAllocObjects,
			pyroscope.ProfileAllocSpace,
			pyroscope.ProfileInuseObjects,
			pyroscope.ProfileInuseSpace,
			pyroscope.ProfileGoroutines,
		},
	}
	if user := Env("PYROSCOPE_BASIC_AUTH_USER", ""); user != "" {
		cfg.BasicAuthUser = user
	}
	if pass := Env("PYROSCOPE_BASIC_AUTH_PASSWORD", ""); pass != "" {
		cfg.BasicAuthPassword = pass
	}
	if tenantID := Env("PYROSCOPE_TENANT_ID", ""); tenantID != "" {
		cfg.TenantID = tenantID
	}
	profiler, err := pyroscope.Start(cfg)
	if err != nil {
		log.Warn().Err(err).Str("service", serviceName).Msg("pyroscope profiler disabled")
		return func() {}
	}
	log.Info().Str("service", serviceName).Msg("pyroscope profiler started")
	return func() {
		if err := profiler.Stop(); err != nil {
			log.Warn().Err(err).Str("service", serviceName).Msg("pyroscope profiler stop failed")
		}
	}
}
