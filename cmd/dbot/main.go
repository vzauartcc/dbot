package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/bot"
	"github.com/vzauartcc/dbot/internal/cache"
	"github.com/vzauartcc/dbot/internal/config"
	"github.com/vzauartcc/dbot/internal/tasks"
	"github.com/vzauartcc/dbot/internal/telemetry"
)

const (
	maxRetries         = 5
	shutdownGrace      = 15 * time.Second
	shutdownDeadline   = 20 * time.Second
	telemetryFlushTime = 5 * time.Second
)

var (
	retryCount int
	retryMutex sync.Mutex
)

func main() {
	err := run()
	if err != nil {
		slog.Error("Fatal error", "error", err)

		os.Exit(1)
	}
}

func run() error {
	// Ensure early startup logs (including telemetry setup) go to stdout even
	// before the OTLP fan-out handler is installed.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.ParseConfig()
	if err != nil {
		return fmt.Errorf("parse config: %w", err)
	}

	// Initialize telemetry first, then set up slog with the returned OTel handler.
	shutdown, otelHandler, exportStatus := telemetry.Init(ctx, telemetry.Options{
		ServiceName:           cfg.OTELServiceName,
		SDKDisabled:           cfg.OTELSDKDisabled,
		DeploymentEnvironment: cfg.OTELDeploymentEnvironment(),
		ResourceAttributes:    cfg.OTELResourceAttributes,
		AppVersion:            cfg.AppVersion,
	})

	var flushOnce sync.Once

	flush := func() {
		flushOnce.Do(func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), telemetryFlushTime)
			defer cancel()

			_ = shutdown(shutdownCtx) // Ignore flush errors per spec.
		})
	}

	defer flush()

	// Set up slog with fan-out to stdout and OTLP (after telemetry.Init so OTel handler captures correct provider).
	slog.SetDefault(slog.New(telemetry.NewOTelMultiHandler(otelHandler)))

	logTelemetryStatus(exportStatus, cfg)

	err = zauapi.Init(ctx, cfg)
	if err != nil {
		return fmt.Errorf("initialize api client: %w", err)
	}

	s, err := discordgo.New("Bot " + cfg.BotToken)
	if err != nil {
		return fmt.Errorf("create discord session: %w", err)
	}

	instrumentDiscordClient(s)

	bot.RegisterHandlers(s)

	// Special registration for the Ready event to handle retry logic.
	s.AddHandler(func(s *discordgo.Session, _ *discordgo.Ready) {
		ctx, span := telemetry.Tracer().Start(context.Background(), "discord.ready")
		defer span.End()

		retryMutex.Lock()
		defer retryMutex.Unlock()

		retryCount = 0

		slog.InfoContext(ctx, "Bot is ready!")

		cache.SetSessionReady(true)

		go cache.StartRedisQueue(s, cfg)
	})

	// Special registration for the Resumed event to handle retry logic.
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Resumed) {
		ctx, span := telemetry.Tracer().Start(context.Background(), "discord.resumed")
		defer span.End()

		retryMutex.Lock()
		defer retryMutex.Unlock()

		retryCount = 0

		slog.InfoContext(ctx, "Bot reconnected!")

		cache.SetSessionReady(true)
	})

	disconnect := func(ctx context.Context) {
		ctx, span := telemetry.Tracer().Start(ctx, "discord.disconnect")
		defer span.End()

		slog.InfoContext(ctx, "Discord connection lost, waiting for reconnect...")

		cache.SetSessionReady(false)

		retryMutex.Lock()
		defer retryMutex.Unlock()

		retryCount++
		if retryCount > maxRetries {
			slog.InfoContext(ctx, "Max retries reached, exiting...")
			stop()
		}
	}

	// Special registration for the Disconnect event to handle retry logic.
	s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Disconnect) {
		disconnect(context.Background())
	})

	s.Identify.Intents = discordgo.IntentGuilds |
		discordgo.IntentGuildMembers | discordgo.IntentGuildMessages |
		discordgo.IntentMessageContent | discordgo.IntentGuildMessageReactions |
		discordgo.IntentDirectMessages | discordgo.IntentDirectMessageReactions

	if cfg.IsDev() {
		s.LogLevel = discordgo.LogInformational
	} else {
		s.LogLevel = discordgo.LogWarning
	}

	err = cache.ConnectRedis(ctx, cfg)
	if err != nil {
		slog.ErrorContext(ctx, "Error connecting to Redis", "error", err)
	}

	err = s.Open()
	if err != nil {
		return fmt.Errorf("open discord connection: %w", err)
	}
	defer s.Close()

	bot.RegisterCommands(ctx, s, cfg)

	runner := tasks.SetupTasks(ctx, s, cfg)

	runner.Start()

	slog.InfoContext(ctx, "Tasks running", "count", len(runner.Entries()))

	<-ctx.Done()

	shutdownCtx, shutdownSpan := telemetry.Tracer().Start(context.WithoutCancel(ctx), "app.shutdown")
	defer shutdownSpan.End()

	shutdownCtx, cancelShutdown := context.WithTimeout(shutdownCtx, shutdownDeadline)
	defer cancelShutdown()

	disconnect(shutdownCtx)

	stopCtx := runner.Stop()

	select {
	case <-stopCtx.Done():
	case <-time.After(shutdownGrace):
		slog.WarnContext(shutdownCtx, "Task drain timed out", "grace", shutdownGrace)
	}

	slog.InfoContext(shutdownCtx, "Shutting down...")

	cache.DisconnectRedis()

	err = bot.UnregisterCommands(shutdownCtx, s)
	if err != nil {
		slog.ErrorContext(shutdownCtx, "Error deleting application commands", "error", err)
	}

	slog.InfoContext(shutdownCtx, "Application commands deleted!")

	shutdownSpan.End()
	flush()

	return nil
}

func logTelemetryStatus(status telemetry.ExportStatus, cfg *config.Config) {
	if cfg.OTELSDKDisabled {
		slog.Info("Telemetry disabled via OTEL_SDK_DISABLED",
			"service", cfg.OTELServiceName,
			"version", cfg.AppVersion,
		)

		return
	}

	switch {
	case !status.Traces && !status.Logs:
		slog.Warn("Telemetry exporters unavailable; stdout logging only",
			"service", cfg.OTELServiceName,
			"version", cfg.AppVersion,
		)
	case !status.Traces:
		slog.Warn("OTLP trace export unavailable; logs enabled",
			"service", cfg.OTELServiceName,
			"version", cfg.AppVersion,
		)
	case !status.Logs:
		slog.Warn("OTLP log export unavailable; stdout logging only",
			"service", cfg.OTELServiceName,
			"version", cfg.AppVersion,
		)
	default:
		slog.Info("Telemetry initialized",
			"service", cfg.OTELServiceName,
			"version", cfg.AppVersion,
		)
	}
}

func instrumentDiscordClient(s *discordgo.Session) {
	if s.Client == nil {
		return
	}

	transport := s.Client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}

	s.Client.Transport = otelhttp.NewTransport(transport)
}
