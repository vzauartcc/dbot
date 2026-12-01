package config

import (
	"errors"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// DefaultServiceName is the fallback OTEL service name for the bot.
const DefaultServiceName = "zau-dbot"

// Config holds all application configuration.
type Config struct {
	// Application
	AppVersion string `env:"APP_VERSION" envDefault:"dev"`

	// Discord
	BotToken            string `env:"BOT_TOKEN,required"    envDefault:""`
	DiscordServerID     string `env:"DISCORD_SERVER_ID"     envDefault:""`
	LocalDevEnvironment bool   `env:"LOCAL_DEV_ENVIRONMENT" envDefault:"false"`

	// API
	APIURL string `env:"ZAU_API_URL"          envDefault:""`
	APIKey string `env:"ZAU_API_KEY,required" envDefault:""`

	// Redis
	RedisURI string `env:"REDIS_URI" envDefault:"redis://localhost:6379"`

	// Telemetry
	OTELSDKDisabled          bool          `env:"OTEL_SDK_DISABLED"                  envDefault:"false"`
	OTELServiceName          string        `env:"OTEL_SERVICE_NAME"                  envDefault:"zau-dbot"`
	OTELResourceAttributes   EnvMap        `env:"OTEL_RESOURCE_ATTRIBUTES"           envDefault:""`
	OTELExporterOTLPEndpoint string        `env:"OTEL_EXPORTER_OTLP_ENDPOINT"        envDefault:""`
	OTELExportTracesEndpoint string        `env:"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT" envDefault:""`
	OTELExportLogsEndpoint   string        `env:"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"   envDefault:""`
	OTELExportProtocol       string        `env:"OTEL_EXPORTER_OTLP_PROTOCOL"        envDefault:"http/protobuf"`
	OTELHeaders              EnvMap        `env:"OTEL_EXPORTER_OTLP_HEADERS"         envDefault:""`
	OTELExportTimeout        time.Duration `env:"OTEL_EXPORTER_OTLP_TIMEOUT"         envDefault:"10s"`
	OTELMaxExportBatchSize   int           `env:"OTEL_BSP_MAX_EXPORT_BATCH_SIZE"     envDefault:"512"`
	OTELMaxQueueSize         int           `env:"OTEL_BSP_MAX_QUEUE_SIZE"            envDefault:"2048"`
	OTELTracesSampler        string        `env:"OTEL_TRACES_SAMPLER"                envDefault:"parentbased_always_on"`
	OTELTracesSamplerArg     float64       `env:"OTEL_TRACES_SAMPLER_ARG"            envDefault:"1.0"`
	OTELShutdownTimeout      time.Duration `env:"OTEL_SHUTDOWN_TIMEOUT"              envDefault:"5s"`
}

// EnvMap parses comma-separated key=value pairs from environment variables.
type EnvMap map[string]string

func (e *EnvMap) UnmarshalText(text []byte) error {
	s := strings.TrimSpace(string(text))
	if s == "" {
		*e = make(map[string]string)

		return nil
	}

	result := make(map[string]string)

	for pair := range strings.SplitSeq(s, ",") {
		kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
		if len(kv) == 2 {
			result[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}

	*e = result

	return nil
}

// ParseConfig parses all configuration from environment variables.
func ParseConfig() (*Config, error) {
	cfg := &Config{}

	err := env.Parse(cfg)
	if err != nil {
		return nil, err
	}

	return cfg, nil
}

// IsDev returns true if running in local development mode.
func (c *Config) IsDev() bool {
	return c.LocalDevEnvironment
}

// IsDevEnvironment reports whether LOCAL_DEV_ENVIRONMENT is enabled without
// requiring the rest of the application config to be valid. This is used by
// the Discord API helpers, which run in tests and local tooling too.
func IsDevEnvironment() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("LOCAL_DEV_ENVIRONMENT")), "true")
}

// OTELDeploymentEnvironment extracts deployment.environment from the parsed
// OTEL_RESOURCE_ATTRIBUTES value.
func (c *Config) OTELDeploymentEnvironment() string {
	if value := strings.TrimSpace(c.OTELResourceAttributes["deployment.environment"]); value != "" {
		return value
	}

	if c.IsDev() {
		return "development"
	}

	return "production"
}

// TelemetryConfig returns the parsed telemetry configuration. No OpenTelemetry
// environment variables are read by the telemetry package.
func (c *Config) TelemetryConfig() *TelemetryConfig {
	resourceAttributes := make(map[string]string, len(c.OTELResourceAttributes))
	maps.Copy(resourceAttributes, c.OTELResourceAttributes)

	return &TelemetryConfig{
		Disabled:              c.OTELSDKDisabled,
		ServiceName:           c.OTELServiceName,
		Version:               c.AppVersion,
		DeploymentEnvironment: c.OTELDeploymentEnvironment(),
		ResourceAttributes:    resourceAttributes,
		GenericEndpoint:       c.OTELExporterOTLPEndpoint,
		TraceEndpoint:         c.OTELExportTracesEndpoint,
		LogEndpoint:           c.OTELExportLogsEndpoint,
		Protocol:              c.OTELExportProtocol,
		Headers:               c.OTELHeaders,
		ExportTimeout:         c.OTELExportTimeout,
		MaxExportBatchSize:    c.OTELMaxExportBatchSize,
		MaxQueueSize:          c.OTELMaxQueueSize,
		Sampler:               c.OTELTracesSampler,
		SamplerArg:            c.OTELTracesSamplerArg,
		ShutdownTimeout:       c.OTELShutdownTimeout,
	}
}

// TelemetryConfig holds telemetry-specific configuration.
type TelemetryConfig struct {
	Disabled              bool
	ServiceName           string
	Version               string
	DeploymentEnvironment string
	ResourceAttributes    map[string]string
	GenericEndpoint       string
	TraceEndpoint         string
	LogEndpoint           string
	Protocol              string
	Headers               map[string]string
	ExportTimeout         time.Duration
	MaxExportBatchSize    int
	MaxQueueSize          int
	Sampler               string
	SamplerArg            float64
	ShutdownTimeout       time.Duration
}

var errNoDiscordServerID = errors.New("DISCORD_SERVER_ID not set")

func GetGuildID() (string, error) {
	cfg, err := ParseConfig()
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(cfg.DiscordServerID) == "" {
		return "", errNoDiscordServerID
	}

	return cfg.DiscordServerID, nil
}
