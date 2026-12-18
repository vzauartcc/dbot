package config

import (
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/caarlos0/env/v11"
)

// Config holds all application configuration.
type Config struct {
	AppVersion string `env:"APP_VERSION" envDefault:"dev"`

	BotToken            string `env:"BOT_TOKEN,required"    envDefault:""`
	DiscordServerID     string `env:"DISCORD_SERVER_ID"     envDefault:""`
	LocalDevEnvironment bool   `env:"LOCAL_DEV_ENVIRONMENT" envDefault:"false"`

	APIURL string `env:"ZAU_API_URL"          envDefault:""`
	APIKey string `env:"ZAU_API_KEY,required" envDefault:""`

	RedisURI string `env:"REDIS_URI" envDefault:"redis://localhost:6379"`

	// Telemetry. Only these are parsed here; the SDK and telemetry package read
	// the standard OTEL_* variables themselves.
	OTELSDKDisabled        bool   `env:"OTEL_SDK_DISABLED"        envDefault:"false"`
	OTELServiceName        string `env:"OTEL_SERVICE_NAME"`
	OTELResourceAttributes EnvMap `env:"OTEL_RESOURCE_ATTRIBUTES" envDefault:""`
}

const nodeNameEnvKey = "K8S_NODE_NAME"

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
		pairParts := strings.SplitN(strings.TrimSpace(pair), "=", 2)
		if len(pairParts) != 2 {
			continue
		}

		key := strings.TrimSpace(pairParts[0])
		value := strings.TrimSpace(pairParts[1])

		if key == "" || value == "" {
			continue
		}

		result[key] = value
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

	cfg.stampNodeName()

	return cfg, nil
}

// IsDev returns true if running in local development mode.
func (c *Config) IsDev() bool {
	return c.LocalDevEnvironment
}

// IsDevEnvironment reports whether LOCAL_DEV_ENVIRONMENT is enabled without
// requiring the rest of the application config to be valid. This is used by
// the Discord API helpers, which run in tests and local tooling too. It uses
// the same bool parsing as the config loader so both paths agree.
func IsDevEnvironment() bool {
	enabled, err := strconv.ParseBool(strings.TrimSpace(os.Getenv("LOCAL_DEV_ENVIRONMENT")))

	return err == nil && enabled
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

func (c *Config) stampNodeName() {
	if _, exists := c.OTELResourceAttributes["k8s.node.name"]; exists {
		return
	}

	node := strings.TrimSpace(os.Getenv(nodeNameEnvKey))
	if node == "" {
		return
	}

	if c.OTELResourceAttributes == nil {
		c.OTELResourceAttributes = EnvMap{}
	}

	c.OTELResourceAttributes["k8s.node.name"] = node
}
