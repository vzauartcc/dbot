package commands

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

var ErrUserNotFound = errors.New("user not found")

var GetRoles = &discordgo.ApplicationCommand{
	Name:        "getroles",
	Description: "Get roles",
}

var GiveRoles = &discordgo.ApplicationCommand{
	Name:        "giveroles",
	Description: "Get roles",
}

func GetRolesHandler(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !helpers.SendThinking(ctx, s, i, "getroles", false) {
		return
	}

	cfg, ok := models.GetConfig(i.GuildID)
	if !ok {
		slog.InfoContext(ctx, "User used /getroles in unsupported guild",
			"member", helpers.GetMemberName(i.Member),
			"guild_id", i.GuildID,
		)

		sendFollowUpMessage(
			ctx,
			s,
			i.Interaction,
			"getroles",
			"This server is not configured for automated role management.",
		)

		return
	}

	user, err := zauapi.GetClient().GetUserByID(ctx, i.Member.User.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Error verifying user for /getroles",
			"user_id", i.Member.User.ID,
			"error", err,
		)
		telemetry.RecordError(ctx, err, "get user failed")

		sendFollowUpMessage(
			ctx,
			s,
			i.Interaction,
			"getroles",
			"Error verifying your account. Please ensure your account is linked at [zauartcc.org](https://zauartcc.org/dash).",
		)

		return
	}

	rolesToGive := helpers.RolesToAdd(cfg, user)

	errs := helpers.ExchangeRoles(ctx, s, i.Member, cfg, rolesToGive, "/getroles Command", false)
	if len(errs) != 0 {
		slog.ErrorContext(ctx, "Error processing /getroles",
			"user_id", i.Member.User.ID,
			"errors", errs,
		)

		if !slices.Contains(errs, helpers.ErrNoChanges) {
			telemetry.RecordError(ctx, errors.Join(errs...), "role sync failed")
		}

		if slices.Contains(errs, helpers.ErrNoChanges) {
			sendFollowUpMessage(ctx, s, i.Interaction, "getroles", "Roles synced! (No changes)")
		} else {
			sendFollowUpMessage(
				ctx,
				s,
				i.Interaction,
				"getroles",
				"An error occurred updating your roles.",
			)
		}
	} else {
		_, err := helpers.FollowupMessageCreate(s, i.Interaction, true, &discordgo.WebhookParams{
			Content: "Roles updated!",
			Flags:   discordgo.MessageFlagsEphemeral,
		})
		if err != nil {
			slog.ErrorContext(ctx, "Error sending success of /getroles",
				"member", helpers.GetMemberName(i.Member),
				"error", err,
			)
			telemetry.RecordError(ctx, err, "send getroles response failed")
		}

		err = helpers.SetNickname(ctx, s, i.Member, user)
		if err != nil {
			slog.ErrorContext(ctx, "Error updating nickname",
				"member", helpers.GetMemberName(i.Member),
				"error", err,
			)
			telemetry.RecordError(ctx, err, "set nickname failed")
		}
	}
}
