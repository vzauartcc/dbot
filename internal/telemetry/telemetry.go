package telemetry

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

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

// Config holds telemetry configuration.
type Config struct {
	ServiceName           string
	DeploymentEnvironment string
	TraceEndpoint         string
	LogEndpoint           string
	Headers               map[string]string
	ExportTimeout         time.Duration
	MaxExportBatchSize    int
	MaxQueueSize          int
	MaxRetries            int
	ShutdownTimeout       time.Duration
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() *Config {
	return &Config{
		ServiceName:           "zau-dbot",
		DeploymentEnvironment: "production",
		ExportTimeout:         10 * time.Second,
		MaxExportBatchSize:    512,
		MaxQueueSize:          2048,
		MaxRetries:            3,
		ShutdownTimeout:       5 * time.Second,
	}
}

// ParseConfig parses telemetry configuration from environment variables.
func ParseConfig() *Config {
	cfg := DefaultConfig()

	if v := os.Getenv("OTEL_SERVICE_NAME"); v != "" {
		cfg.ServiceName = v
	}

	if v := os.Getenv("OTEL_RESOURCE_ATTRIBUTES"); v != "" {
		cfg.DeploymentEnvironment = parseDeploymentEnvironment(v)
	}

	if v := os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"); v != "" {
		cfg.TraceEndpoint = v
	}

	if v := os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"); v != "" {
		cfg.LogEndpoint = v
	}

	if v := os.Getenv("OTEL_EXPORTER_OTLP_HEADERS"); v != "" {
		cfg.Headers = parseHeaders(v)
	}

	if v := os.Getenv("OTEL_EXPORTER_OTLP_TIMEOUT"); v != "" {
		d, parseErr := time.ParseDuration(v)
		if parseErr == nil {
			cfg.ExportTimeout = d
		}
	}

	if v := os.Getenv("OTEL_BSP_MAX_EXPORT_BATCH_SIZE"); v != "" {
		n, parseErr := strconv.Atoi(v)
		if parseErr == nil {
			cfg.MaxExportBatchSize = n
		}
	}

	if v := os.Getenv("OTEL_BSP_MAX_QUEUE_SIZE"); v != "" {
		n, parseErr := strconv.Atoi(v)
		if parseErr == nil {
			cfg.MaxQueueSize = n
		}
	}

	if v := os.Getenv("OTEL_BSP_MAX_RETRIES"); v != "" {
		n, parseErr := strconv.Atoi(v)
		if parseErr == nil {
			cfg.MaxRetries = n
		}
	}

	return cfg
}

func parseDeploymentEnvironment(attrs string) string {
	for pair := range strings.SplitSeq(attrs, ",") {
		kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
		if len(kv) == 2 && kv[0] == "deployment.environment" {
			return kv[1]
		}
	}

	return "production"
}

func parseHeaders(headers string) map[string]string {
	result := make(map[string]string)

	for h := range strings.SplitSeq(headers, ",") {
		kv := strings.SplitN(strings.TrimSpace(h), "=", 2)
		if len(kv) == 2 {
			result[kv[0]] = kv[1]
		}
	}

	return result
}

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

	cfg := ParseConfig()

	if serviceName != "" {
		cfg.ServiceName = serviceName
	}

	// Build resource with parsed attributes
	resAttrs := []attribute.KeyValue{
		semconv.ServiceName(cfg.ServiceName),
		attribute.String("deployment.environment", cfg.DeploymentEnvironment),
	}

	resCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	res, err := resource.New(resCtx, resource.WithAttributes(resAttrs...))
	if err != nil {
		slog.Warn("Failed to create telemetry resource", "error", err)
		// Continue with default resource
		res, _ = resource.New(resCtx, resource.WithAttributes(semconv.ServiceName(cfg.ServiceName)))
	}

	// Create trace exporter - don't fail startup if it fails
	var traceExporter *otlptrace.Exporter

	if cfg.TraceEndpoint != "" {
		opts := []otlptracehttp.Option{
			otlptracehttp.WithEndpointURL(cfg.TraceEndpoint),
		}
		if len(cfg.Headers) > 0 {
			opts = append(opts, otlptracehttp.WithHeaders(cfg.Headers))
		}

		traceExporter, err = otlptracehttp.New(ctx, opts...)
		if err != nil {
			slog.Warn("Failed to create trace exporter, tracing disabled", "error", err)
		}
	}

	// Create log exporter - don't fail startup if it fails
	var logExporter *otlploghttp.Exporter

	if cfg.LogEndpoint != "" {
		opts := []otlploghttp.Option{
			otlploghttp.WithEndpointURL(cfg.LogEndpoint),
		}
		if len(cfg.Headers) > 0 {
			opts = append(opts, otlploghttp.WithHeaders(cfg.Headers))
		}

		logExporter, err = otlploghttp.New(ctx, opts...)
		if err != nil {
			slog.Warn("Failed to create log exporter, OTLP logging disabled", "error", err)
		}
	}

	// Create tracer provider
	tracerProvider := createTracerProvider(res, traceExporter, cfg)
	otel.SetTracerProvider(tracerProvider)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	// Create logger provider
	loggerProvider := createLoggerProvider(res, logExporter, cfg)
	otel.SetLoggerProvider(loggerProvider)

	// Create otelslog handler AFTER logger provider is set
	otelHandler := otelslog.NewHandler(cfg.ServiceName)

	shutdown := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, cfg.ShutdownTimeout)
		defer cancel()

		// Ignore flush errors per spec
		_ = tracerProvider.Shutdown(ctx)
		_ = loggerProvider.Shutdown(ctx)

		return nil
	}

	slog.Info(
		"Telemetry initialized",
		"service",
		cfg.ServiceName,
		"environment",
		cfg.DeploymentEnvironment,
	)

	return shutdown, otelHandler
}

func createTracerProvider(res *resource.Resource, exporter *otlptrace.Exporter, cfg *Config) *sdktrace.TracerProvider {
	if exporter != nil {
		return sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(exporter,
				sdktrace.WithBatchTimeout(cfg.ExportTimeout),
				sdktrace.WithExportTimeout(cfg.ExportTimeout),
				sdktrace.WithMaxExportBatchSize(cfg.MaxExportBatchSize),
				sdktrace.WithMaxQueueSize(cfg.MaxQueueSize),
			),
			sdktrace.WithResource(res),
		)
	}
	// No-op tracer provider
	return sdktrace.NewTracerProvider(sdktrace.WithResource(res))
}

func createLoggerProvider(res *resource.Resource, exporter *otlploghttp.Exporter, cfg *Config) *otellog.LoggerProvider {
	if exporter != nil {
		return otellog.NewLoggerProvider(
			otellog.WithProcessor(otellog.NewBatchProcessor(exporter,
				otellog.WithExportTimeout(cfg.ExportTimeout),
				otellog.WithExportMaxBatchSize(cfg.MaxExportBatchSize),
				otellog.WithMaxQueueSize(cfg.MaxQueueSize),
			)),
			otellog.WithResource(res),
		)
	}
	// No-op logger provider
	return otellog.NewLoggerProvider(otellog.WithResource(res))
}
