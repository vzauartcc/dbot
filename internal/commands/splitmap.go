package commands

import (
	"context"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/cache"
	"github.com/vzauartcc/dbot/internal/splitpost"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

var SplitMap = &discordgo.ApplicationCommand{
	Name:        "splitmap",
	Description: "Post the current high/low altitude sector split maps",
}

func SplitMapHandler(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !helpers.SendThinking(ctx, s, i, "splitmap", true) {
		return
	}

	if i.ChannelID != splitpost.ChannelID {
		sendFollowUpMessage(
			ctx,
			s,
			i.Interaction,
			"splitmap",
			"This command may not be used in this channel.",
		)

		return
	}

	err := splitpost.Post(ctx, s, splitpost.ChannelID, cache.SplitMapMessages{}, false)
	if err != nil {
		slog.ErrorContext(ctx, "Error posting split maps for /splitmap",
			"member", helpers.GetMemberName(i.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "post split maps failed")

		sendFollowUpMessage(
			ctx,
			s,
			i.Interaction,
			"splitmap",
			"An error occurred rendering the sector split maps.",
		)

		return
	}

	_, err = helpers.FollowupMessageCreate(s, i.Interaction, true, &discordgo.WebhookParams{
		Content: "Split maps posted.",
		Flags:   discordgo.MessageFlagsEphemeral,
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error sending confirmation for /splitmap",
			"member", helpers.GetMemberName(i.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "send split maps confirmation failed")
	}
}
