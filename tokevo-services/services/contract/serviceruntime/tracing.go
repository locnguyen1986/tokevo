package serviceruntime

import (
	"context"
	"net/http"
	"strconv"

	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func StartTracing(ctx context.Context, serviceName string) func(context.Context) error {
	noop := func(context.Context) error { return nil }
	if !BoolEnv("OTEL_ENABLED") {
		return noop
	}

	http.DefaultTransport = otelhttp.NewTransport(http.DefaultTransport)

	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		log.Warn().Err(err).Str("service", serviceName).Msg("otel: trace exporter init failed; tracing disabled")
		return noop
	}

	res, err := resource.Merge(
		resource.Default(),
		resource.NewWithAttributes(
			"",
			attribute.String("service.name", serviceName),
			attribute.String("service.version", Env("VERSION_TAG", "dev")),
			attribute.String("deployment.environment", Env("ENVIRONMENT", "development")),
			attribute.String("git_sha", Env("GIT_SHA", Env("VERSION_TAG", "dev"))),
		),
	)
	if err != nil {
		res = resource.NewWithAttributes("", attribute.String("service.name", serviceName))
	}

	ratio := 1.0
	if raw := Env("OTEL_TRACES_SAMPLER_ARG", ""); raw != "" {
		if v, perr := strconv.ParseFloat(raw, 64); perr == nil {
			ratio = v
		}
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))),
	)
	otel.SetTracerProvider(tp)

	log.Info().
		Str("service", serviceName).
		Str("endpoint", Env("OTEL_EXPORTER_OTLP_ENDPOINT", "http://otel-collector:4318")).
		Float64("sampler_ratio", ratio).
		Msg("otel: trace exporter started")

	return tp.Shutdown
}
