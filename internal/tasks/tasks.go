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

func SetupTasks(s *discordgo.Session) *cron.Cron {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		slog.Error("Error loading timezone", "error", err)
	}

	runner := cron.New(cron.WithLocation(loc))

	manager := &Manager{
		Session: s,
	}

	manager.FetchBotConfigs(context.Background())

	_, err = runner.AddFunc("*/10 * * * *", func() { manager.withSpan("AutoGiveRoles", manager.AutoGiveRoles) })
	if err != nil {
		slog.Error("Error creating AutoGiveRoles task", "error", err)
	}

	_, err = runner.AddFunc("1 * * * *", func() { manager.withSpan("UpdateIronMic", manager.UpdateIronMic) })
	if err != nil {
		slog.Error("Error creating UpdateIronMic task", "error", err)
	}

	_, err = runner.AddFunc("* * * * *", func() { manager.withSpan("UpdateOnlineControllers", manager.UpdateOnlineControllers) })
	if err != nil {
		slog.Error("Error creating UpdateOnlineControllers task", "error", err)
	}

	_, err = runner.AddFunc("12 3 * * *", func() { manager.withSpan("CleanupChannels", manager.CleanupChannels) })
	if err != nil {
		slog.Error("Error creating ChannelCleanup task", "error", err)
	}

	_, err = runner.AddFunc("*/14 * * * *", func() { manager.withSpan("FetchBotConfigs", manager.FetchBotConfigs) })
	if err != nil {
		slog.Error("Error creating FetchBotConfigs task", "error", err)
	}

	slog.Info("Tasks registered!")

	return runner
}

func (m *Manager) withSpan(name string, taskFn func(context.Context)) {
	tracer := telemetry.Tracer()

	ctx, span := tracer.Start(context.Background(), "task."+name,
		trace.WithAttributes(attribute.String("task.name", name)),
	)
	defer span.End()

	taskFn(ctx)
}
