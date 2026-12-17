package commands

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

var Ping = &discordgo.ApplicationCommand{
	Name:        "ping",
	Description: "Check bot latency",
}

func PingHandler(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !helpers.SendThinking(ctx, s, i, "ping", true) {
		return
	}

	latency := helpers.HeartbeatLatency(s)

	_, err := helpers.FollowupMessageCreate(s, i.Interaction, true, &discordgo.WebhookParams{
		Content: fmt.Sprintf(":ping_pong: Pong! My latency is %dms", latency.Milliseconds()),
		Flags:   discordgo.MessageFlagsEphemeral,
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error sending success response for /ping",
			"member", helpers.GetMemberName(i.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "send ping response failed")
	}
}
