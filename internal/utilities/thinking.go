package helpers

import (
	"context"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/telemetry"
)

func SendThinking(
	ctx context.Context,
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
	cmd string,
	ephemeral bool,
) bool {
	var flags discordgo.MessageFlags
	if ephemeral {
		flags = discordgo.MessageFlagsEphemeral
	}

	err := InteractionRespond(s, i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Flags: flags,
		},
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error sending thinking response",
			"command", cmd,
			"member", GetMemberName(i.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "send thinking response failed")

		return false
	}

	return true
}
