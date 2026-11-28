package helpers

import (
	"log/slog"

	"github.com/bwmarrin/discordgo"
)

func SendThinking(s *discordgo.Session, i *discordgo.InteractionCreate, cmd string, ephemeral bool) bool {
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
		slog.Error("Error sending thinking response",
			"command", cmd,
			"member", GetMemberName(i.Member),
			"error", err,
		)

		return false
	}

	return true
}
