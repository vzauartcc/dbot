package tasks

import (
	"context"
	"log/slog"
	"time"

	// Import timezone data.
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	cron "github.com/netresearch/go-cron"
	"github.com/vzauartcc/dbot/internal/config"
	"github.com/vzauartcc/dbot/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type Manager struct {
	Session *discordgo.Session
	GuildID string
}

func SetupTasks(ctx context.Context, s *discordgo.Session, cfg *config.Config) *cron.Cron {
	baseCtx := ctx

	ctx, span := telemetry.Tracer().Start(ctx, "tasks.setup")
	defer span.End()

	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		slog.ErrorContext(ctx, "Error loading timezone", "error", err)
	}

	runner := cron.New(cron.WithLocation(loc))

	manager := &Manager{
		Session: s,
		GuildID: cfg.DiscordServerID,
	}

	manager.withSpanContext(baseCtx, "FetchBotConfigs", manager.FetchBotConfigs)

	registerTasks(ctx, runner, baseCtx, manager)

	slog.InfoContext(ctx, "Tasks registered!")

	return runner
}

func registerTasks(ctx context.Context, runner *cron.Cron, baseCtx context.Context, manager *Manager) {
	_, err := runner.AddFunc("5-59/10 * * * *", func() { manager.withSpanContext(baseCtx, "AutoGiveRoles", manager.AutoGiveRoles) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating AutoGiveRoles task", "error", err)
	}

	_, err = runner.AddFunc("1 * * * *", func() { manager.withSpanContext(baseCtx, "UpdateIronMic", manager.UpdateIronMic) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating UpdateIronMic task", "error", err)
	}

	_, err = runner.AddFunc("* * * * *", func() { manager.withSpanContext(baseCtx, "UpdateOnlineControllers", manager.UpdateOnlineControllers) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating UpdateOnlineControllers task", "error", err)
	}

	_, err = runner.AddFunc("12 3 * * *", func() { manager.withSpanContext(baseCtx, "CleanupChannels", manager.CleanupChannels) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating ChannelCleanup task", "error", err)
	}

	_, err = runner.AddFunc("*/14 * * * *", func() { manager.withSpanContext(baseCtx, "FetchBotConfigs", manager.FetchBotConfigs) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating FetchBotConfigs task", "error", err)
	}
}

func (m *Manager) withSpanContext(ctx context.Context, name string, taskFn func(context.Context)) {
	attributes := []attribute.KeyValue{attribute.String("task.name", name)}
	if m.GuildID != "" {
		attributes = append(attributes, attribute.String("guild.id", m.GuildID))
	}

	ctx, span := telemetry.Tracer().Start(ctx, "task."+name, trace.WithAttributes(attributes...))
	defer span.End()

	taskFn(ctx)
}
