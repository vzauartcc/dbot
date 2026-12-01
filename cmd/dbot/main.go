package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/bot"
	"github.com/vzauartcc/dbot/internal/cache"
	"github.com/vzauartcc/dbot/internal/config"
	"github.com/vzauartcc/dbot/internal/tasks"
	"github.com/vzauartcc/dbot/internal/telemetry"
)

var (
	retryCount int
	maxRetries = 5
	retryMutex sync.Mutex
)

func main() {
	// Ensure early startup logs (including telemetry setup) go to stdout even
	// before the OTLP fan-out handler is installed.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Parse config early for validation
	cfg, err := config.ParseConfig()
	if err != nil {
		slog.Error("Failed to parse config", "error", err)

		return
	}

	// Initialize telemetry first, then set up slog with the returned OTel handler
	shutdown, otelHandler := telemetry.Init(ctx, telemetry.Options{
		ServiceName:           cfg.OTELServiceName,
		SDKDisabled:           cfg.OTELSDKDisabled,
		DeploymentEnvironment: cfg.OTELDeploymentEnvironment(),
		ResourceAttributes:    cfg.OTELResourceAttributes,
		AppVersion:            cfg.AppVersion,
	})
	if shutdown != nil {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			_ = shutdown(shutdownCtx) // Ignore flush errors per spec
		}()
	}

	// Set up slog with fan-out to stdout and OTLP (after telemetry.Init so OTel handler captures correct provider)
	slog.SetDefault(slog.New(telemetry.NewOTelMultiHandler(otelHandler)))

	if otelHandler == nil {
		slog.Info("Telemetry disabled", "service", cfg.OTELServiceName, "version", cfg.AppVersion)
	} else {
		slog.Info("Telemetry initialized", "service", cfg.OTELServiceName, "version", cfg.AppVersion)
	}

	zauapi.Init(ctx)

	s, err := discordgo.New("Bot " + cfg.BotToken)
	if err != nil {
		slog.ErrorContext(ctx, "Invalid bot parameters", "error", err)

		return
	}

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

		go cache.StartRedisQueue(s)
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

	// Special registration for the Disconnect event to handle retry logic..
	disconnectHandler := s.AddHandler(func(_ *discordgo.Session, _ *discordgo.Disconnect) {
		ctx, span := telemetry.Tracer().Start(context.Background(), "discord.disconnect")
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

	err = cache.ConnectRedis(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error connecting to Redis", "error", err)
	}

	err = s.Open()
	if err != nil {
		slog.ErrorContext(ctx, "Error opening bot connection", "error", err)

		return
	}
	defer s.Close()

	bot.RegisterCommands(ctx, s)

	runner := tasks.SetupTasks(ctx, s)

	runner.Start()

	slog.InfoContext(ctx, "Tasks running", "count", len(runner.Entries()))

	<-ctx.Done()

	shutdownCtx, shutdownSpan := telemetry.Tracer().Start(context.Background(), "app.shutdown")
	defer shutdownSpan.End()

	disconnectHandler()

	stopCtx := runner.Stop()

	<-stopCtx.Done()

	slog.InfoContext(shutdownCtx, "Shutting down...")

	cache.DisconnectRedis()

	err = bot.UnregisterCommands(shutdownCtx, s)
	if err != nil {
		slog.ErrorContext(shutdownCtx, "Error deleting application commands", "error", err)
	}

	slog.InfoContext(shutdownCtx, "Application commands deleted!")
}
