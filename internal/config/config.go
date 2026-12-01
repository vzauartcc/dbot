package config

import (
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/caarlos0/env/v11"
)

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

	// Telemetry. Only these are parsed here; the OTel SDK reads the OTLP
	// exporter variables (endpoints, headers, timeout) itself.
	OTELSDKDisabled        bool   `env:"OTEL_SDK_DISABLED"        envDefault:"false"`
	OTELServiceName        string `env:"OTEL_SERVICE_NAME"        envDefault:"zau-dbot"`
	OTELResourceAttributes EnvMap `env:"OTEL_RESOURCE_ATTRIBUTES" envDefault:""`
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
	deploymentEnv := ""

	for _, key := range []string{"deployment.environment", "deployment.environment.name"} {
		resourceKey := strings.TrimSpace(c.OTELResourceAttributes[key])
		if resourceKey == "" {
			continue
		}

		deploymentEnv = resourceKey

		decoded, err := url.PathUnescape(resourceKey)
		if err == nil && decoded != "" {
			deploymentEnv = decoded
		}

		break
	}

	if c.IsDev() {
		return "development"
	}

	if deploymentEnv != "" {
		return deploymentEnv
	}

	return "production"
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
