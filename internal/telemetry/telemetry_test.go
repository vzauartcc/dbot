package telemetry

import (
	"context"

	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type otlpRequest struct {
	path          string
	authorization string
	contentType   string
}

func TestInit_Disabled(t *testing.T) {
	shutdown, handler := Init(context.Background(), Options{SDKDisabled: true})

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

	shutdown, handler := Init(ctx, Options{ServiceName: "test-service"})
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

func TestInit_ExportsToSDKConfiguredEndpoints(t *testing.T) {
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

	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", server.URL+"/v1/traces")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", server.URL+"/v1/logs")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "Authorization=Basic test-token")

	shutdown, handler := Init(context.Background(), Options{
		ServiceName:           "test-service",
		DeploymentEnvironment: "test",
		ResourceAttributes:    map[string]string{"deployment.environment": "test"},
	})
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

func TestInit_GenericEndpointFromEnv(t *testing.T) {
	paths := make(chan string, 10)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.Copy(io.Discard, request.Body)

		paths <- request.URL.Path

		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL)

	shutdown, handler := Init(context.Background(), Options{ServiceName: "test-service"})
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

	close(paths)

	seen := make(map[string]bool)
	for path := range paths {
		seen[path] = true
	}

	if !seen["/v1/traces"] {
		t.Error("expected an OTLP trace export at /v1/traces")
	}

	if !seen["/v1/logs"] {
		t.Error("expected an OTLP log export at /v1/logs")
	}
}
