package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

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

	memberRolesJSON, err := json.Marshal(event.Roles)
	if err != nil {
		memberRolesJSON = []byte("[]")
	}

	ctx, span := tracer.Start(context.Background(), "guild.member_add",
		trace.WithAttributes(
			attribute.String("guild.id", event.GuildID),
			attribute.String("user.id", event.User.ID),
			attribute.String("user.username", event.User.Username),
			attribute.String("member.nick", event.Nick),
			attribute.String("member.roles", string(memberRolesJSON)),
			attribute.Bool("member.pending", event.Pending),
			attribute.Bool("user.bot", event.User.Bot),
			attribute.String("member.joined_at", event.JoinedAt.Format(time.RFC3339)),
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

	errs := helpers.ExchangeRoles(ctx, s, event.Member, cfg, rolesToAdd, "GuildMemberAdd Event")
	for _, err := range errs {
		slog.ErrorContext(ctx, "[GuildMemberAdd] Error syncing role",
			"member", helpers.GetMemberName(event.Member),
			"error", err,
		)
	}

	err = helpers.SetNickname(ctx, s, event.Member, user)
	if err != nil {
		slog.ErrorContext(ctx, "[GuildMemberAdd] Error setting nickname",
			"member", helpers.GetMemberName(event.Member),
			"error", err,
		)
	}
}
