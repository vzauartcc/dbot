package commands

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

var CID = &discordgo.ApplicationCommand{
	Name:                     "cid",
	Description:              "Get a user's CID (if linked)",
	DefaultMemberPermissions: int64Ptr(discordgo.PermissionModerateMembers),
	Options: []*discordgo.ApplicationCommandOption{
		{
			Type:        discordgo.ApplicationCommandOptionUser,
			Name:        "user",
			Description: "The user to attempt to retrieve their CID",
			Required:    true,
		},
	},
}

func CidHandler(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !helpers.SendThinking(ctx, s, i, "cid", true) {
		return
	}

	userOption := i.ApplicationCommandData().Options[0]
	targetUser := userOption.UserValue(s)

	user, err := zauapi.GetClient().GetUserByID(ctx, targetUser.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Error retrieving user for /cid",
			"user_id", targetUser.ID,
			"error", err,
		)
		telemetry.RecordError(ctx, err, "get user failed")

		sendFollowUpMessage(
			ctx,
			s,
			i.Interaction,
			"cid",
			"Unable to retrieve user. Their Discord account may not be linked.",
		)

		return
	}

	_, err = helpers.FollowupMessageCreate(s, i.Interaction, true, &discordgo.WebhookParams{
		Content: fmt.Sprintf(
			"%s's CID is **%d**. [Link to profile](https://zauartcc.org/controllers/%d)",
			targetUser.Mention(),
			user.CID,
			user.CID,
		),
		Flags: discordgo.MessageFlagsEphemeral,
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error sending success response of /cid",
			"user_id", i.User.ID,
			"error", err,
		)
		telemetry.RecordError(ctx, err, "send cid response failed")
	}
}
