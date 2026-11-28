package telemetry

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/vzauartcc/dbot/internal/config"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	otlptrace "go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	otellog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
)

const (
	tracerName = "zau-dbot"
)

// Tracer returns the package-level tracer for consistent span naming.
func Tracer() trace.Tracer {
	return otel.Tracer(tracerName)
}

// Init initializes the OpenTelemetry tracer and logger providers.
// It never blocks startup - exporter failures are logged but don't return errors.
// If OTEL_SDK_DISABLED=true, it returns a no-op shutdown function and nil handler.
func Init(ctx context.Context, serviceName string) (func(context.Context) error, slog.Handler) {
	if os.Getenv("OTEL_SDK_DISABLED") == "true" {
		slog.Info("Telemetry disabled via OTEL_SDK_DISABLED")

		return func(context.Context) error { return nil }, nil
	}

	cfg, err := config.ParseConfig()
	if err != nil {
		slog.Warn("Failed to parse config, using defaults", "error", err)

		cfg = &config.Config{}
	}

	telemetryCfg := cfg.TelemetryConfig()
	if serviceName != "" {
		telemetryCfg.ServiceName = serviceName
	}

	// Build resource with parsed attributes
	resAttrs := []attribute.KeyValue{
		semconv.ServiceName(telemetryCfg.ServiceName),
		attribute.String("deployment.environment", telemetryCfg.DeploymentEnvironment),
	}

	resCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	res, err := resource.New(resCtx, resource.WithAttributes(resAttrs...))
	if err != nil {
		slog.Warn("Failed to create telemetry resource", "error", err)
		// Continue with default resource
		res, _ = resource.New(
			resCtx,
			resource.WithAttributes(semconv.ServiceName(telemetryCfg.ServiceName)),
		)
	}

	// Create trace exporter - don't fail startup if it fails
	var traceExporter *otlptrace.Exporter

	if telemetryCfg.TraceEndpoint != "" {
		opts := []otlptracehttp.Option{
			otlptracehttp.WithEndpointURL(telemetryCfg.TraceEndpoint),
		}
		if len(telemetryCfg.Headers) > 0 {
			opts = append(opts, otlptracehttp.WithHeaders(telemetryCfg.Headers))
		}

		traceExporter, err = otlptracehttp.New(ctx, opts...)
		if err != nil {
			slog.Warn("Failed to create trace exporter, tracing disabled", "error", err)
		}
	}

	// Create log exporter - don't fail startup if it fails
	var logExporter *otlploghttp.Exporter

	if telemetryCfg.LogEndpoint != "" {
		opts := []otlploghttp.Option{
			otlploghttp.WithEndpointURL(telemetryCfg.LogEndpoint),
		}
		if len(telemetryCfg.Headers) > 0 {
			opts = append(opts, otlploghttp.WithHeaders(telemetryCfg.Headers))
		}

		logExporter, err = otlploghttp.New(ctx, opts...)
		if err != nil {
			slog.Warn("Failed to create log exporter, OTLP logging disabled", "error", err)
		}
	}

	// Create tracer provider
	tracerProvider := createTracerProvider(res, traceExporter, telemetryCfg)
	otel.SetTracerProvider(tracerProvider)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	// Create logger provider
	loggerProvider := createLoggerProvider(res, logExporter, telemetryCfg)
	otel.SetLoggerProvider(loggerProvider)

	// Create otelslog handler AFTER logger provider is set
	otelHandler := otelslog.NewHandler(telemetryCfg.ServiceName)

	shutdown := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, telemetryCfg.ShutdownTimeout)
		defer cancel()

		// Ignore flush errors per spec
		_ = tracerProvider.Shutdown(ctx)
		_ = loggerProvider.Shutdown(ctx)

		return nil
	}

	slog.Info(
		"Telemetry initialized",
		"service",
		telemetryCfg.ServiceName,
		"environment",
		telemetryCfg.DeploymentEnvironment,
	)

	return shutdown, otelHandler
}

func createTracerProvider(
	res *resource.Resource,
	exporter *otlptrace.Exporter,
	telemetryCfg *config.TelemetryConfig,
) *sdktrace.TracerProvider {
	if exporter != nil {
		return sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(exporter,
				sdktrace.WithBatchTimeout(telemetryCfg.ExportTimeout),
				sdktrace.WithExportTimeout(telemetryCfg.ExportTimeout),
				sdktrace.WithMaxExportBatchSize(telemetryCfg.MaxExportBatchSize),
				sdktrace.WithMaxQueueSize(telemetryCfg.MaxQueueSize),
			),
			sdktrace.WithResource(res),
		)
	}

	// No-op tracer provider
	return sdktrace.NewTracerProvider(sdktrace.WithResource(res))
}

func createLoggerProvider(
	res *resource.Resource,
	exporter *otlploghttp.Exporter,
	telemetryCfg *config.TelemetryConfig,
) *otellog.LoggerProvider {
	if exporter != nil {
		return otellog.NewLoggerProvider(
			otellog.WithProcessor(otellog.NewBatchProcessor(exporter,
				otellog.WithExportTimeout(telemetryCfg.ExportTimeout),
				otellog.WithExportMaxBatchSize(telemetryCfg.MaxExportBatchSize),
				otellog.WithMaxQueueSize(telemetryCfg.MaxQueueSize),
			)),
			otellog.WithResource(res),
		)
	}

	// No-op logger provider
	return otellog.NewLoggerProvider(otellog.WithResource(res))
}
