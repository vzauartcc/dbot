package tasks

import (
	"context"
	"log/slog"
	"time"

	// Import timezone data.
	_ "time/tzdata"

	"github.com/bwmarrin/discordgo"
	"github.com/robfig/cron/v3"
	"github.com/vzauartcc/dbot/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type Manager struct {
	Session *discordgo.Session
}

func SetupTasks(ctx context.Context, s *discordgo.Session) *cron.Cron {
	ctx, span := telemetry.Tracer().Start(ctx, "tasks.setup")
	defer span.End()

	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		slog.ErrorContext(ctx, "Error loading timezone", "error", err)
	}

	runner := cron.New(cron.WithLocation(loc))

	manager := &Manager{
		Session: s,
	}

	manager.withSpanContext(ctx, "FetchBotConfigs", manager.FetchBotConfigs)

	_, err = runner.AddFunc("*/10 * * * *", func() { manager.withSpanContext(ctx, "AutoGiveRoles", manager.AutoGiveRoles) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating AutoGiveRoles task", "error", err)
	}

	_, err = runner.AddFunc("1 * * * *", func() { manager.withSpanContext(ctx, "UpdateIronMic", manager.UpdateIronMic) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating UpdateIronMic task", "error", err)
	}

	_, err = runner.AddFunc("* * * * *", func() { manager.withSpanContext(ctx, "UpdateOnlineControllers", manager.UpdateOnlineControllers) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating UpdateOnlineControllers task", "error", err)
	}

	_, err = runner.AddFunc("12 3 * * *", func() { manager.withSpanContext(ctx, "CleanupChannels", manager.CleanupChannels) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating ChannelCleanup task", "error", err)
	}

	_, err = runner.AddFunc("*/14 * * * *", func() { manager.withSpanContext(ctx, "FetchBotConfigs", manager.FetchBotConfigs) })
	if err != nil {
		slog.ErrorContext(ctx, "Error creating FetchBotConfigs task", "error", err)
	}

	slog.InfoContext(ctx, "Tasks registered!")

	return runner
}

func (m *Manager) withSpanContext(ctx context.Context, name string, taskFn func(context.Context)) {
	ctx, span := telemetry.Tracer().Start(ctx, "task."+name,
		trace.WithAttributes(attribute.String("task.name", name)),
	)
	defer span.End()

	taskFn(ctx)
}
