package handlers

import (
	"context"
	"errors"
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
	if event == nil || event.User == nil {
		return
	}

	tracer := telemetry.Tracer()

	attributes := []attribute.KeyValue{
		attribute.String("guild.id", event.GuildID),
		attribute.String("user.id", event.User.ID),
		attribute.String("user.username", event.User.Username),
		attribute.Bool("user.bot", event.User.Bot),
	}

	if event.Member != nil {
		attributes = append(attributes,
			attribute.String("member.nick", event.Nick),
			attribute.Int("member.role_count", len(event.Roles)),
			attribute.Bool("member.pending", event.Pending),
		)
	}

	ctx, span := tracer.Start(context.Background(), "guild.member_add", trace.WithAttributes(attributes...))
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
		telemetry.RecordError(ctx, err, "get user failed")

		return
	}

	rolesToAdd := helpers.RolesToAdd(cfg, user)

	errs := helpers.ExchangeRoles(ctx, s, event.Member, cfg, rolesToAdd, "GuildMemberAdd Event", false)
	for _, err := range errs {
		if errors.Is(err, helpers.ErrNoSync) || errors.Is(err, helpers.ErrNoChanges) {
			continue
		}

		slog.ErrorContext(ctx, "[GuildMemberAdd] Error syncing role",
			"member", helpers.GetMemberName(event.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "guild member role sync failed")
	}

	err = helpers.SetNickname(ctx, s, event.Member, user)
	if err != nil {
		slog.ErrorContext(ctx, "[GuildMemberAdd] Error setting nickname",
			"member", helpers.GetMemberName(event.Member),
			"error", err,
		)
	}
}
