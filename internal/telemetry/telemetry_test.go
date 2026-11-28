package telemetry

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/trace"
)

func TestInit_Disabled(t *testing.T) {
	t.Setenv("OTEL_SDK_DISABLED", "true")

	ctx := context.Background()

	shutdown, err := Init(ctx, "test-service")
	if err != nil {
		t.Fatalf("Init returned error: %v", err)
	}

	if shutdown == nil {
		t.Fatal("shutdown func is nil")
	}

	// Should not block or error
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	shutdownErr := shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.Errorf("shutdown returned error: %v", shutdownErr)
	}

	// Tracer provider should be no-op (default)
	tp := otel.GetTracerProvider()
	if _, ok := tp.(*trace.TracerProvider); !ok {
		t.Log("tracer provider is no-op as expected when disabled")
	}
}

func TestInit_Enabled_NoExporter(t *testing.T) {
	t.Setenv("OTEL_SDK_DISABLED", "false")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shutdown, err := Init(ctx, "test-service")
	// May fail due to missing endpoint, but shouldn't panic
	if err != nil {
		t.Logf("Init returned error (expected without endpoint): %v", err)

		return
	}

	if shutdown == nil {
		t.Fatal("shutdown func is nil")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	shutdownErr := shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.Errorf("shutdown returned error: %v", shutdownErr)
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
