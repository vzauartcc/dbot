package telemetry

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vzauartcc/dbot/internal/config"
)

type otlpRequest struct {
	path          string
	authorization string
	contentType   string
}

func TestInit_Disabled(t *testing.T) {
	shutdown, handler := Init(context.Background(), &config.Config{OTELSDKDisabled: true})

	if shutdown == nil {
		t.Fatal("shutdown func is nil")
	}

	if handler != nil {
		t.Fatal("expected nil OTLP handler when telemetry is disabled")
	}

	// Should not block or error.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	shutdownErr := shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.Errorf("shutdown returned error: %v", shutdownErr)
	}
}

func TestInit_Enabled_NoExporter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shutdown, handler := Init(ctx, &config.Config{OTELServiceName: "test-service"})
	if shutdown == nil {
		t.Fatal("shutdown func is nil")
	}

	if handler == nil {
		t.Fatal("expected an OTLP slog handler when SDK is enabled")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	shutdownErr := shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.Errorf("shutdown returned error: %v", shutdownErr)
	}
}

func TestInit_UnsupportedProtocol(t *testing.T) {
	shutdown, handler := Init(context.Background(), &config.Config{
		OTELExportProtocol: "grpc",
	})

	if shutdown == nil {
		t.Fatal("shutdown func is nil")
	}

	if handler != nil {
		t.Fatal("expected nil OTLP handler for unsupported protocol")
	}
}

func TestInit_ExportsToConfiguredEndpoints(t *testing.T) {
	requests := make(chan otlpRequest, 10)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(io.Discard, request.Body)

		requests <- otlpRequest{
			path:          request.URL.Path,
			authorization: request.Header.Get("Authorization"),
			contentType:   request.Header.Get("Content-Type"),
		}

		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	cfg := &config.Config{
		OTELServiceName:          "test-service",
		OTELExportTracesEndpoint: server.URL + "/v1/traces",
		OTELExportLogsEndpoint:   server.URL + "/v1/logs",
		OTELHeaders:              config.EnvMap{"Authorization": "Basic test-token"},
		OTELTracesSampler:        "always_on",
		OTELResourceAttributes:   config.EnvMap{"deployment.environment": "test"},
	}

	shutdown, handler := Init(context.Background(), cfg)
	if handler == nil {
		t.Fatal("expected an OTLP slog handler")
	}

	ctx, span := Tracer().Start(context.Background(), "test-span")
	slog.New(handler).InfoContext(ctx, "test log")
	span.End()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shutdownErr := shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.Fatalf("shutdown returned error: %v", shutdownErr)
	}

	close(requests)

	seen := make(map[string]bool)

	for request := range requests {
		seen[request.path] = true

		if request.authorization != "Basic test-token" {
			t.Errorf("unexpected Authorization header on %s: %q", request.path, request.authorization)
		}

		if request.contentType != "application/x-protobuf" {
			t.Errorf("unexpected Content-Type on %s: %q", request.path, request.contentType)
		}
	}

	if !seen["/v1/traces"] {
		t.Error("expected an OTLP trace export")
	}

	if !seen["/v1/logs"] {
		t.Error("expected an OTLP log export")
	}
}

func TestSignalEndpoint_GenericBaseURL(t *testing.T) {
	endpoint := signalEndpoint(
		"https://otlp.grafana.net:443/otlp/",
		"",
		"v1/traces",
	)

	const want = "https://otlp.grafana.net:443/otlp/v1/traces"

	if endpoint != want {
		t.Errorf("signalEndpoint() = %q, want %q", endpoint, want)
	}
}

func TestSamplerFromConfig(t *testing.T) {
	cfg := &config.TelemetryConfig{
		Sampler:    "parentbased_traceidratio",
		SamplerArg: 0.25,
	}

	if samplerFromConfig(cfg).Description() == "" {
		t.Error("expected a configured sampler")
	}
}

func TestMultiHandler_Enabled(t *testing.T) {
	handlerOne := &mockHandler{enabled: true}
	handlerTwo := &mockHandler{enabled: false}

	mh := NewMultiHandler(handlerOne, handlerTwo)

	ctx := context.Background()
	if !mh.Enabled(ctx, slog.LevelInfo) {
		t.Error("MultiHandler.Enabled should return true if any handler is enabled")
	}
}

func TestMultiHandler_Handle(t *testing.T) {
	handlerOne := &mockHandler{enabled: true}
	handlerTwo := &mockHandler{enabled: true}

	mh := NewMultiHandler(handlerOne, handlerTwo)

	ctx := context.Background()
	r := slog.NewRecord(time.Now(), slog.LevelInfo, "test", 0)

	handleErr := mh.Handle(ctx, r)
	if handleErr != nil {
		t.Errorf("MultiHandler.Handle returned error: %v", handleErr)
	}

	if !handlerOne.handled {
		t.Error("first handler not called")
	}

	if !handlerTwo.handled {
		t.Error("second handler not called")
	}
}

func TestMultiHandler_WithAttrs(t *testing.T) {
	handlerOne := &mockHandler{enabled: true}
	handlerTwo := &mockHandler{enabled: true}

	mh := NewMultiHandler(handlerOne, handlerTwo)

	newHandler := mh.WithAttrs([]slog.Attr{{Key: "key", Value: slog.StringValue("value")}})

	// Should return a new MultiHandler
	if _, ok := newHandler.(*MultiHandler); !ok {
		t.Error("WithAttrs should return a MultiHandler")
	}
}

func TestMultiHandler_WithGroup(t *testing.T) {
	handlerOne := &mockHandler{enabled: true}
	handlerTwo := &mockHandler{enabled: true}

	mh := NewMultiHandler(handlerOne, handlerTwo)

	newHandler := mh.WithGroup("group")

	if _, ok := newHandler.(*MultiHandler); !ok {
		t.Error("WithGroup should return a MultiHandler")
	}
}

type mockHandler struct {
	enabled bool
	handled bool
}

func (m *mockHandler) Enabled(_ context.Context, _ slog.Level) bool {
	return m.enabled
}

func (m *mockHandler) Handle(_ context.Context, _ slog.Record) error {
	m.handled = true

	return nil
}

func (m *mockHandler) WithAttrs(_ []slog.Attr) slog.Handler {
	return m
}

func (m *mockHandler) WithGroup(_ string) slog.Handler {
	return m
}
