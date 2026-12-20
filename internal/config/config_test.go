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

func TestParseConfig_StampsNodeName(t *testing.T) {
	t.Setenv("BOT_TOKEN", "test-token")
	t.Setenv("ZAU_API_KEY", "test-key")
	t.Setenv("K8S_NODE_NAME", " node-a ")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "service.namespace=zau")

	cfg, err := ParseConfig()
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}

	if got := cfg.OTELResourceAttributes["k8s.node.name"]; got != "node-a" {
		t.Errorf("k8s.node.name = %q, want %q", got, "node-a")
	}
}

func TestParseConfig_StampsNodeNameOnEmptyAttributes(t *testing.T) {
	t.Setenv("BOT_TOKEN", "test-token")
	t.Setenv("ZAU_API_KEY", "test-key")
	t.Setenv("K8S_NODE_NAME", "node-a")

	cfg, err := ParseConfig()
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}

	if got := cfg.OTELResourceAttributes["k8s.node.name"]; got != "node-a" {
		t.Errorf("k8s.node.name = %q, want %q", got, "node-a")
	}
}

func TestParseConfig_KeepsExplicitNodeName(t *testing.T) {
	t.Setenv("BOT_TOKEN", "test-token")
	t.Setenv("ZAU_API_KEY", "test-key")
	t.Setenv("K8S_NODE_NAME", "node-a")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "k8s.node.name=pinned")

	cfg, err := ParseConfig()
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}

	if got := cfg.OTELResourceAttributes["k8s.node.name"]; got != "pinned" {
		t.Errorf("k8s.node.name = %q, want %q", got, "pinned")
	}
}

func TestEnvMapUnmarshalText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  map[string]string
	}{
		{name: "empty", input: "", want: map[string]string{}},
		{name: "simple", input: "a=b,c=d", want: map[string]string{"a": "b", "c": "d"}},
		{name: "equals in value", input: "token=a=b", want: map[string]string{"token": "a=b"}},
		{name: "trims whitespace", input: " a = b ", want: map[string]string{"a": "b"}},
		{name: "duplicate keys last wins", input: "a=1,a=2", want: map[string]string{"a": "2"}},
		{name: "skips malformed", input: "broken,a=b,=b,c=", want: map[string]string{"a": "b"}},
		{name: "does not decode values", input: "a=%2Cb", want: map[string]string{"a": "%2Cb"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var env EnvMap

			err := env.UnmarshalText([]byte(test.input))
			if err != nil {
				t.Fatalf("UnmarshalText() error = %v", err)
			}

			if len(env) != len(test.want) {
				t.Fatalf("UnmarshalText() = %v, want %v", env, test.want)
			}

			for key, want := range test.want {
				if got := env[key]; got != want {
					t.Errorf("env[%q] = %q, want %q", key, got, want)
				}
			}
		})
	}
}

func TestIsDevEnvironmentMatchesConfigBoolParsing(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "TRUE")

	if !IsDevEnvironment() {
		t.Error("IsDevEnvironment() = false, want true for TRUE")
	}

	t.Setenv("LOCAL_DEV_ENVIRONMENT", "not-a-bool")

	if IsDevEnvironment() {
		t.Error("IsDevEnvironment() = true for an invalid value")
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
