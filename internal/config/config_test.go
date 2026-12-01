package config

import (
	"testing"
	"time"
)

func TestParseConfig_TelemetryEnv(t *testing.T) {
	t.Setenv("BOT_TOKEN", "test-token")
	t.Setenv("ZAU_API_KEY", "test-key")
	t.Setenv("APP_VERSION", "abc123")
	t.Setenv("OTEL_SDK_DISABLED", "true")
	t.Setenv("OTEL_SERVICE_NAME", "zau-dbot-staging")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment=staging,service.namespace=zau")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://otlp.example.com:4318")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "https://traces.example.com/v1/traces")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "https://logs.example.com/v1/logs")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "Authorization=Basic test-token")
	t.Setenv("OTEL_EXPORTER_OTLP_TIMEOUT", "7s")
	t.Setenv("OTEL_BSP_MAX_EXPORT_BATCH_SIZE", "256")
	t.Setenv("OTEL_BSP_MAX_QUEUE_SIZE", "1024")
	t.Setenv("OTEL_TRACES_SAMPLER", "traceidratio")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "0.5")
	t.Setenv("OTEL_SHUTDOWN_TIMEOUT", "3s")

	cfg, err := ParseConfig()
	if err != nil {
		t.Fatalf("ParseConfig() error: %v", err)
	}

	if cfg.AppVersion != "abc123" {
		t.Errorf("AppVersion = %q", cfg.AppVersion)
	}

	if !cfg.OTELSDKDisabled {
		t.Error("expected OTEL_SDK_DISABLED to be parsed")
	}

	if cfg.OTELServiceName != "zau-dbot-staging" {
		t.Errorf("OTELServiceName = %q", cfg.OTELServiceName)
	}

	if cfg.OTELDeploymentEnvironment() != "staging" {
		t.Errorf("OTELDeploymentEnvironment() = %q", cfg.OTELDeploymentEnvironment())
	}

	if cfg.OTELResourceAttributes["service.namespace"] != "zau" {
		t.Errorf("OTELResourceAttributes = %v", cfg.OTELResourceAttributes)
	}

	if cfg.OTELExporterOTLPEndpoint != "https://otlp.example.com:4318" {
		t.Errorf("OTELExporterOTLPEndpoint = %q", cfg.OTELExporterOTLPEndpoint)
	}

	if cfg.OTELExportTracesEndpoint != "https://traces.example.com/v1/traces" {
		t.Errorf("OTELExportTracesEndpoint = %q", cfg.OTELExportTracesEndpoint)
	}

	if cfg.OTELExportLogsEndpoint != "https://logs.example.com/v1/logs" {
		t.Errorf("OTELExportLogsEndpoint = %q", cfg.OTELExportLogsEndpoint)
	}

	if cfg.OTELHeaders["Authorization"] != "Basic test-token" {
		t.Errorf("OTELHeaders = %v", cfg.OTELHeaders)
	}

	if cfg.OTELExportTimeout != 7*time.Second {
		t.Errorf("OTELExportTimeout = %v", cfg.OTELExportTimeout)
	}

	if cfg.OTELMaxExportBatchSize != 256 {
		t.Errorf("OTELMaxExportBatchSize = %d", cfg.OTELMaxExportBatchSize)
	}

	if cfg.OTELMaxQueueSize != 1024 {
		t.Errorf("OTELMaxQueueSize = %d", cfg.OTELMaxQueueSize)
	}

	if cfg.OTELTracesSampler != "traceidratio" {
		t.Errorf("OTELTracesSampler = %q", cfg.OTELTracesSampler)
	}

	if cfg.OTELTracesSamplerArg != 0.5 {
		t.Errorf("OTELTracesSamplerArg = %v", cfg.OTELTracesSamplerArg)
	}

	if cfg.OTELShutdownTimeout != 3*time.Second {
		t.Errorf("OTELShutdownTimeout = %v", cfg.OTELShutdownTimeout)
	}

	telemetryCfg := cfg.TelemetryConfig()

	if telemetryCfg.ServiceName != cfg.OTELServiceName {
		t.Errorf("TelemetryConfig().ServiceName = %q", telemetryCfg.ServiceName)
	}

	if telemetryCfg.Version != cfg.AppVersion {
		t.Errorf("TelemetryConfig().Version = %q", telemetryCfg.Version)
	}

	if telemetryCfg.TraceEndpoint != cfg.OTELExportTracesEndpoint {
		t.Errorf("TelemetryConfig().TraceEndpoint = %q", telemetryCfg.TraceEndpoint)
	}

	if telemetryCfg.LogEndpoint != cfg.OTELExportLogsEndpoint {
		t.Errorf("TelemetryConfig().LogEndpoint = %q", telemetryCfg.LogEndpoint)
	}

	if telemetryCfg.ResourceAttributes["service.namespace"] != "zau" {
		t.Errorf("TelemetryConfig().ResourceAttributes = %v", telemetryCfg.ResourceAttributes)
	}
}
