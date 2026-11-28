package config

import (
	"errors"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// Config holds all application configuration.
type Config struct {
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
	OTELServiceName          string        `env:"OTEL_SERVICE_NAME"                  envDefault:"zau-dbot"`
	OTELResourceAttributes   string        `env:"OTEL_RESOURCE_ATTRIBUTES"           envDefault:""`
	OTELExportTracesEndpoint string        `env:"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT" envDefault:""`
	OTELExportLogsEndpoint   string        `env:"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"   envDefault:""`
	OTELHeaders              envMap        `env:"OTEL_EXPORTER_OTLP_HEADERS"         envDefault:""`
	OTELExportTimeout        time.Duration `env:"OTEL_EXPORTER_OTLP_TIMEOUT"         envDefault:"10s"`
	OTELMaxExportBatchSize   int           `env:"OTEL_BSP_MAX_EXPORT_BATCH_SIZE"     envDefault:"512"`
	OTELMaxQueueSize         int           `env:"OTEL_BSP_MAX_QUEUE_SIZE"            envDefault:"2048"`
	OTELMaxRetries           int           `env:"OTEL_BSP_MAX_RETRIES"               envDefault:"3"`
	OTELShutdownTimeout      time.Duration `env:"OTEL_SHUTDOWN_TIMEOUT"              envDefault:"5s"`
}

// envMap is a custom type for parsing map[string]string from env.
type envMap map[string]string

func (e *envMap) UnmarshalText(text []byte) error {
	s := strings.TrimSpace(string(text))
	if s == "" {
		*e = make(map[string]string)

		return nil
	}

	result := make(map[string]string)

	for pair := range strings.SplitSeq(s, ",") {
		kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
		if len(kv) == 2 {
			result[kv[0]] = kv[1]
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

// OTELDeploymentEnvironment extracts deployment.environment from OTEL_RESOURCE_ATTRIBUTES.
func (c *Config) OTELDeploymentEnvironment() string {
	if c.OTELResourceAttributes == "" {
		return "production"
	}

	for pair := range strings.SplitSeq(c.OTELResourceAttributes, ",") {
		kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
		if len(kv) == 2 && kv[0] == "deployment.environment" {
			return kv[1]
		}
	}

	return "production"
}

// TelemetryConfig returns a telemetry-specific config view.
func (c *Config) TelemetryConfig() *TelemetryConfig {
	return &TelemetryConfig{
		ServiceName:           c.OTELServiceName,
		DeploymentEnvironment: c.OTELDeploymentEnvironment(),
		TraceEndpoint:         c.OTELExportTracesEndpoint,
		LogEndpoint:           c.OTELExportLogsEndpoint,
		Headers:               c.OTELHeaders,
		ExportTimeout:         c.OTELExportTimeout,
		MaxExportBatchSize:    c.OTELMaxExportBatchSize,
		MaxQueueSize:          c.OTELMaxQueueSize,
		MaxRetries:            c.OTELMaxRetries,
		ShutdownTimeout:       c.OTELShutdownTimeout,
	}
}

// TelemetryConfig holds telemetry-specific configuration.
type TelemetryConfig struct {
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
