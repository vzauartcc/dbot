package config

import (
	"testing"
)

func TestParseConfig_TelemetryEnv(t *testing.T) {
	t.Setenv("BOT_TOKEN", "test-token")
	t.Setenv("ZAU_API_KEY", "test-key")
	t.Setenv("APP_VERSION", "abc123")
	t.Setenv("OTEL_SDK_DISABLED", "true")
	t.Setenv("OTEL_SERVICE_NAME", "zau-dbot-staging")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment=staging,service.namespace=zau")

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
}

func TestOTELDeploymentEnvironment(t *testing.T) {
	tests := []struct {
		name       string
		attributes EnvMap
		localDev   bool
		want       string
	}{
		{
			name:       "legacy key",
			attributes: EnvMap{"deployment.environment": "staging"},
			want:       "staging",
		},
		{
			name:       "semconv key",
			attributes: EnvMap{"deployment.environment.name": "staging"},
			want:       "staging",
		},
		{
			name:       "legacy key wins",
			attributes: EnvMap{"deployment.environment": "production", "deployment.environment.name": "staging"},
			want:       "production",
		},
		{
			name:       "url encoded",
			attributes: EnvMap{"deployment.environment": "prod%2Fus"},
			want:       "prod/us",
		},
		{
			name: "defaults to production",
			want: "production",
		},
		{
			name:       "local dev overrides attributes",
			attributes: EnvMap{"deployment.environment": "production"},
			localDev:   true,
			want:       "development",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := &Config{
				OTELResourceAttributes: test.attributes,
				LocalDevEnvironment:    test.localDev,
			}

			if got := cfg.OTELDeploymentEnvironment(); got != test.want {
				t.Errorf("OTELDeploymentEnvironment() = %q, want %q", got, test.want)
			}
		})
	}
}
