package handlers

import (
	"context"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func HandleGuildMemberAdd(s *discordgo.Session, event *discordgo.GuildMemberAdd) {
	tracer := telemetry.Tracer()

	ctx, span := tracer.Start(context.Background(), "guild.member_add",
		trace.WithAttributes(
			attribute.String("guild.id", event.GuildID),
			attribute.String("user.id", event.User.ID),
		),
	)
	defer span.End()

	cfg, ok := models.GetConfig(event.GuildID)
	if !ok {
		return
	}

	user, err := zauapi.GetClient().GetUserByID(ctx, event.User.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Error handling GuildMemberAdd event",
			"member", helpers.GetMemberName(event.Member),
			"error", err,
		)

		return
	}

	rolesToAdd := helpers.RolesToAdd(cfg, user)

	errs := helpers.ExchangeRoles(s, event.Member, cfg, rolesToAdd, "GuildMemberAdd Event")
	for _, err := range errs {
		slog.ErrorContext(ctx, "[GuildMemberAdd] Error syncing role",
			"member", helpers.GetMemberName(event.Member),
			"error", err,
		)
	}

	err = helpers.SetNickname(s, event.Member, user)
	if err != nil {
		slog.ErrorContext(ctx, "[GuildMemberAdd] Error setting nickname",
			"member", helpers.GetMemberName(event.Member),
			"error", err,
		)
	}
}
