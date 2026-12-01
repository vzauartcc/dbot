package telemetry

import (
	"context"
	"log/slog"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vzauartcc/dbot/internal/config"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
	"go.opentelemetry.io/otel/trace"
)

const (
	defaultMaxQueueSize       = 2048
	defaultMaxExportBatchSize = 512
	defaultBatchTimeout       = 5 * time.Second
	defaultExportTimeout      = 10 * time.Second
	maxShutdownTimeout        = 5 * time.Second
)

// Init initializes OpenTelemetry tracing and structured log export from the
// already-parsed application config. No OTEL_* environment variables are read
// here; config.ParseConfig is the single source of truth.
func Init(ctx context.Context, cfg *config.Config) (func(context.Context) error, slog.Handler) {
	noopShutdown := func(context.Context) error { return nil }

	if cfg == nil {
		slog.Warn("Telemetry config missing; telemetry disabled")

		return noopShutdown, nil
	}

	telemetryCfg := cfg.TelemetryConfig()

	if telemetryCfg.Disabled {
		slog.Info("Telemetry disabled via OTEL_SDK_DISABLED")

		return noopShutdown, nil
	}

	if !protocolSupported(telemetryCfg.Protocol) {
		slog.Warn("Unsupported OTLP protocol; expected http/protobuf, telemetry disabled",
			"protocol", telemetryCfg.Protocol)

		return noopShutdown, nil
	}

	serviceName := serviceName(telemetryCfg)

	res, resourceErr := buildResource(ctx, telemetryCfg)
	if resourceErr != nil {
		slog.Warn("Failed to build telemetry resource; continuing with defaults", "error", resourceErr)

		if res == nil {
			res = resource.Default()
		}
	}

	traceExporter := newTraceExporter(ctx, telemetryCfg)
	logExporter := newLogExporter(ctx, telemetryCfg)

	if traceExporter == nil && logExporter == nil {
		slog.Info("OTLP endpoints not configured, OTLP export disabled")
	}

	tracerProviderOpts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(samplerFromConfig(telemetryCfg)),
	}

	if traceExporter != nil {
		tracerProviderOpts = append(tracerProviderOpts,
			sdktrace.WithBatcher(traceExporter, batchSpanOptions(telemetryCfg)...),
		)
	}

	tracerProvider := sdktrace.NewTracerProvider(tracerProviderOpts...)

	loggerProviderOpts := []log.LoggerProviderOption{
		log.WithResource(res),
	}

	if logExporter != nil {
		loggerProviderOpts = append(loggerProviderOpts,
			log.WithProcessor(log.NewBatchProcessor(logExporter, batchLogOptions(telemetryCfg)...)),
		)
	}

	loggerProvider := log.NewLoggerProvider(loggerProviderOpts...)

	otel.SetTracerProvider(tracerProvider)
	otel.SetLoggerProvider(loggerProvider)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	otelHandler := otelslog.NewHandler(serviceName, otelslog.WithLoggerProvider(loggerProvider))

	shutdownTimeout := telemetryCfg.ShutdownTimeout
	if shutdownTimeout <= 0 || shutdownTimeout > maxShutdownTimeout {
		shutdownTimeout = maxShutdownTimeout
	}

	shutdown := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, shutdownTimeout)
		defer cancel()

		// Flush traces and logs concurrently so one stalled export cannot
		// consume the budget of the other. Errors are ignored per the
		// migration spec: telemetry is best-effort and must not delay
		// shutdown beyond the grace period.
		var waitGroup sync.WaitGroup

		waitGroup.Add(2)

		go func() {
			defer waitGroup.Done()

			_ = tracerProvider.Shutdown(ctx)
		}()

		go func() {
			defer waitGroup.Done()

			_ = loggerProvider.Shutdown(ctx)
		}()

		waitGroup.Wait()

		return nil
	}

	return shutdown, otelHandler
}

// Tracer returns a tracer from the current global OTel provider.
// Resolving it on each call avoids retaining a tracer bound to an earlier
// provider if Init is called more than once.
func Tracer() trace.Tracer {
	return otel.GetTracerProvider().Tracer("zau-dbot")
}

// RecordError marks the active span as failed and attaches the error.
func RecordError(ctx context.Context, err error, message string) {
	span := trace.SpanFromContext(ctx)

	span.RecordError(err)
	span.SetStatus(codes.Error, message)
}

func protocolSupported(protocol string) bool {
	protocol = strings.ToLower(strings.TrimSpace(protocol))

	return protocol == "" || protocol == "http/protobuf"
}

func serviceName(cfg *config.TelemetryConfig) string {
	if name := strings.TrimSpace(cfg.ServiceName); name != "" {
		return name
	}

	return config.DefaultServiceName
}

func buildResource(ctx context.Context, cfg *config.TelemetryConfig) (*resource.Resource, error) {
	attributes := []attribute.KeyValue{
		semconv.ServiceName(serviceName(cfg)),
		attribute.String("deployment.environment", cfg.DeploymentEnvironment),
	}

	if version := strings.TrimSpace(cfg.Version); version != "" {
		attributes = append(attributes, semconv.ServiceVersion(version))
	}

	attributeKeys := make([]string, 0, len(cfg.ResourceAttributes))
	for key := range cfg.ResourceAttributes {
		attributeKeys = append(attributeKeys, key)
	}

	sort.Strings(attributeKeys)

	for _, key := range attributeKeys {
		if key == "service.name" || key == "service.version" || key == "deployment.environment" {
			continue
		}

		attributes = append(attributes, attribute.String(key, cfg.ResourceAttributes[key]))
	}

	return resource.New(ctx, resource.WithTelemetrySDK(), resource.WithAttributes(attributes...))
}

func newTraceExporter(ctx context.Context, cfg *config.TelemetryConfig) *otlptrace.Exporter {
	endpoint := signalEndpoint(cfg.GenericEndpoint, cfg.TraceEndpoint, "v1/traces")
	if endpoint == "" {
		slog.Info("OTLP traces endpoint not configured, tracing disabled")

		return nil
	}

	opts := []otlptracehttp.Option{
		otlptracehttp.WithEndpointURL(endpoint),
		otlptracehttp.WithRetry(otlptracehttp.RetryConfig{
			Enabled:         true,
			InitialInterval: time.Second,
			MaxInterval:     5 * time.Second,
			MaxElapsedTime:  exportTimeout(cfg.ExportTimeout),
		}),
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlptracehttp.WithHeaders(cfg.Headers))
	}

	if cfg.ExportTimeout > 0 {
		opts = append(opts, otlptracehttp.WithTimeout(cfg.ExportTimeout))
	}

	exporter, err := otlptracehttp.New(ctx, opts...)
	if err != nil {
		slog.Error("Failed to create OTLP trace exporter", "error", err)

		return nil
	}

	return exporter
}

func newLogExporter(ctx context.Context, cfg *config.TelemetryConfig) *otlploghttp.Exporter {
	endpoint := signalEndpoint(cfg.GenericEndpoint, cfg.LogEndpoint, "v1/logs")
	if endpoint == "" {
		slog.Info("OTLP logs endpoint not configured, OTLP logging disabled")

		return nil
	}

	opts := []otlploghttp.Option{
		otlploghttp.WithEndpointURL(endpoint),
		otlploghttp.WithRetry(otlploghttp.RetryConfig{
			Enabled:         true,
			InitialInterval: time.Second,
			MaxInterval:     5 * time.Second,
			MaxElapsedTime:  exportTimeout(cfg.ExportTimeout),
		}),
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlploghttp.WithHeaders(cfg.Headers))
	}

	if cfg.ExportTimeout > 0 {
		opts = append(opts, otlploghttp.WithTimeout(cfg.ExportTimeout))
	}

	exporter, err := otlploghttp.New(ctx, opts...)
	if err != nil {
		slog.Error("Failed to create OTLP log exporter", "error", err)

		return nil
	}

	return exporter
}

// signalEndpoint resolves the signal-specific endpoint from parsed config.
// A signal-specific OTEL_EXPORTER_OTLP_{TRACES,LOGS}_ENDPOINT is used as-is;
// the generic OTEL_EXPORTER_OTLP_ENDPOINT is a base URL with the signal path
// appended, per the OTel spec.
func signalEndpoint(generic, specific, signalPath string) string {
	if specific = strings.TrimSpace(specific); specific != "" {
		return specific
	}

	generic = strings.TrimSpace(generic)
	if generic == "" {
		return ""
	}

	parsedURL, err := url.Parse(generic)
	if err != nil {
		slog.Warn("Invalid OTLP endpoint from config", "endpoint", generic, "error", err)

		return ""
	}

	parsedURL.Path = path.Join(parsedURL.Path, signalPath)

	return parsedURL.String()
}

func exportTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return defaultExportTimeout
	}

	return timeout
}

func batchSpanOptions(cfg *config.TelemetryConfig) []sdktrace.BatchSpanProcessorOption {
	queueSize := cfg.MaxQueueSize
	if queueSize <= 0 {
		queueSize = defaultMaxQueueSize
	}

	batchSize := cfg.MaxExportBatchSize
	if batchSize <= 0 {
		batchSize = defaultMaxExportBatchSize
	}

	if batchSize > queueSize {
		batchSize = queueSize
	}

	return []sdktrace.BatchSpanProcessorOption{
		sdktrace.WithMaxQueueSize(queueSize),
		sdktrace.WithMaxExportBatchSize(batchSize),
		sdktrace.WithBatchTimeout(defaultBatchTimeout),
		sdktrace.WithExportTimeout(exportTimeout(cfg.ExportTimeout)),
	}
}

func batchLogOptions(cfg *config.TelemetryConfig) []log.BatchProcessorOption {
	queueSize := cfg.MaxQueueSize
	if queueSize <= 0 {
		queueSize = defaultMaxQueueSize
	}

	batchSize := cfg.MaxExportBatchSize
	if batchSize <= 0 {
		batchSize = defaultMaxExportBatchSize
	}

	if batchSize > queueSize {
		batchSize = queueSize
	}

	return []log.BatchProcessorOption{
		log.WithMaxQueueSize(queueSize),
		log.WithExportMaxBatchSize(batchSize),
		log.WithExportInterval(defaultBatchTimeout),
		log.WithExportTimeout(exportTimeout(cfg.ExportTimeout)),
	}
}

func samplerFromConfig(cfg *config.TelemetryConfig) sdktrace.Sampler {
	samplerName := strings.ToLower(strings.TrimSpace(cfg.Sampler))
	if samplerName == "" {
		samplerName = "parentbased_always_on"
	}

	ratio := cfg.SamplerArg
	if ratio < 0 || ratio > 1 {
		ratio = 1
	}

	var rootSampler sdktrace.Sampler

	switch samplerName {
	case "always_off":
		rootSampler = sdktrace.NeverSample()
	case "traceidratio":
		rootSampler = sdktrace.TraceIDRatioBased(ratio)
	case "parentbased_always_on":
		rootSampler = sdktrace.ParentBased(sdktrace.AlwaysSample())
	case "parentbased_always_off":
		rootSampler = sdktrace.ParentBased(sdktrace.NeverSample())
	case "parentbased_traceidratio":
		rootSampler = sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))
	case "always_on":
		rootSampler = sdktrace.AlwaysSample()
	default:
		slog.Warn("Unknown OTEL_TRACES_SAMPLER, using parentbased_always_on", "sampler", samplerName)

		rootSampler = sdktrace.ParentBased(sdktrace.AlwaysSample())
	}

	return rootSampler
}
