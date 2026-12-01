package telemetry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/propagation"
)

var errExportFailed = errors.New("export failed")

func TestUnreachableEndpointDoesNotBlockStartupOrShutdown(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	endpoint := server.URL

	server.Close()

	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", endpoint+"/v1/traces")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", endpoint+"/v1/logs")

	shutdown, handler := Init(context.Background(), Options{ServiceName: testServiceName})
	if handler == nil {
		t.Fatal("expected an OTLP slog handler")
	}

	ctx, span := Tracer().Start(context.Background(), "test-span")
	slog.New(handler).InfoContext(ctx, "still running")
	span.End()

	start := time.Now()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	shutdownErr := shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.Errorf("shutdown returned error: %v", shutdownErr)
	}

	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("shutdown took %s, want <= 3s", elapsed)
	}
}

func TestShutdownIsBoundedWhenCollectorHangs(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		select {
		case <-release:
		case <-req.Context().Done():
		}
	}))

	defer func() {
		close(release)
		server.Close()
	}()

	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", server.URL+"/v1/traces")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", server.URL+"/v1/logs")

	shutdown, handler := Init(context.Background(), Options{ServiceName: testServiceName})
	if handler == nil {
		t.Fatal("expected an OTLP slog handler")
	}

	ctx, span := Tracer().Start(context.Background(), "test-span")
	slog.New(handler).InfoContext(ctx, "still running")
	span.End()

	start := time.Now()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	shutdownErr := shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.Errorf("shutdown returned error: %v", shutdownErr)
	}

	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("shutdown took %s, want <= 3s", elapsed)
	}
}

func TestExportErrorHandlerDoesNotFanOut(t *testing.T) {
	readPipe, writePipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v", err)
	}

	previousStdout := os.Stdout

	os.Stdout = writePipe

	t.Cleanup(func() {
		os.Stdout = previousStdout
	})

	_, _ = Init(context.Background(), Options{ServiceName: testServiceName})

	var captured bytes.Buffer

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&captured, nil)))

	t.Cleanup(func() {
		slog.SetDefault(previous)
	})

	otel.GetErrorHandler().Handle(errExportFailed)

	os.Stdout = previousStdout

	closeErr := writePipe.Close()
	if closeErr != nil {
		t.Fatalf("closing stdout pipe: %v", closeErr)
	}

	diagnostics, readErr := io.ReadAll(readPipe)
	if readErr != nil {
		t.Fatalf("reading diagnostics: %v", readErr)
	}

	_ = readPipe.Close()

	if captured.Len() != 0 {
		t.Errorf("export error reached the global slog handler: %q", captured.String())
	}

	if !strings.Contains(string(diagnostics), "telemetry export error") {
		t.Errorf("stdout diagnostics %q missing export error", diagnostics)
	}
}

func TestPropagatorCarriesTraceContextAndBaggage(t *testing.T) {
	if _, handler := Init(context.Background(), Options{ServiceName: testServiceName}); handler == nil {
		t.Fatal("expected an OTLP slog handler")
	}

	ctx, span := Tracer().Start(context.Background(), "test-span")
	defer span.End()

	member, err := baggage.NewMember("tenant", "zau")
	if err != nil {
		t.Fatalf("baggage.NewMember() error = %v", err)
	}

	bag, err := baggage.New(member)
	if err != nil {
		t.Fatalf("baggage.New() error = %v", err)
	}

	carrier := propagation.MapCarrier{}

	otel.GetTextMapPropagator().Inject(baggage.ContextWithBaggage(ctx, bag), carrier)

	if carrier.Get("traceparent") == "" {
		t.Error("propagated carrier is missing traceparent")
	}

	if carrier.Get("baggage") != "tenant=zau" {
		t.Errorf("propagated baggage = %q, want %q", carrier.Get("baggage"), "tenant=zau")
	}
}

func TestTracerUsesConfiguredServiceName(t *testing.T) {
	previous := currentTracerName()

	t.Cleanup(func() {
		tracerName.Store(previous)
	})

	const customServiceName = "custom-service"

	if _, handler := Init(context.Background(), Options{ServiceName: customServiceName}); handler == nil {
		t.Fatal("expected an OTLP slog handler")
	}

	if got := currentTracerName(); got != customServiceName {
		t.Errorf("currentTracerName() = %q, want %q", got, customServiceName)
	}
}

func TestSamplerIsParentBasedAlwaysOn(t *testing.T) {
	got := sampler().Description()
	want := `ParentBased{root:AlwaysOnSampler,remoteParentSampled:AlwaysOnSampler,remoteParentNotSampled:AlwaysOffSampler,localParentSampled:AlwaysOnSampler,localParentNotSampled:AlwaysOffSampler}`

	if got != want {
		t.Errorf("sampler() = %q, want %q", got, want)
	}
}
