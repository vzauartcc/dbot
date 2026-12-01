package tasks

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/cache"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

func (m *Manager) UpdateIronMic(ctx context.Context) {
	if !cache.IsSessionReady() {
		slog.InfoContext(ctx, "[IronMic] Skipping UpdateIronMic: session not ready")

		return
	}

	slog.InfoContext(ctx, "Running Iron Mic task...")

	data, err := zauapi.GetClient().GetIronMic(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error update Iron Mic message", "error", err)

		return
	}

	embed := buildIronMicMessage(data)

	for _, guild := range m.Session.State.Guilds {
		cfg, ok := models.GetConfig(guild.ID)
		if !ok {
			continue
		}

		edit := &discordgo.MessageEdit{
			ID:      cfg.GetIronMicMessage(),
			Channel: cfg.GetIronMicChannel(),
			Embeds:  &[]*discordgo.MessageEmbed{embed},
		}

		err := helpers.TryMessageEdit(ctx, m.Session, edit, "Iron Mic")
		if err == nil {
			return
		}

		slog.InfoContext(ctx, "Could not edit Iron Mic message, sending new message...")

		sentMsg, err := helpers.ChannelMessageSendEmbed(m.Session, cfg.GetIronMicChannel(), embed)
		if err != nil {
			slog.ErrorContext(ctx, "Error sending new IronMic message", "error", err)
		} else {
			cfg.SetIronMicMessage(ctx, sentMsg.ID, zauapi.GetClient())
		}
	}
}

func buildIronMicMessage(data models.IronMicResponse) *discordgo.MessageEmbed {
	var descriptionBuilder strings.Builder
	descriptionBuilder.WriteString("**C1+:**\n")

	for _, controller := range data.Results.Center {
		fmt.Fprintf(&descriptionBuilder,
			"- %s %s - %s\n",
			controller.FirstName,
			controller.LastName,
			secToTime(controller.TotalSeconds),
		)
	}

	descriptionBuilder.WriteString("\n**S3:**\n")

	for _, controller := range data.Results.Approach {
		fmt.Fprintf(&descriptionBuilder,
			"- %s %s - %s\n",
			controller.FirstName,
			controller.LastName,
			secToTime(controller.TotalSeconds),
		)
	}

	descriptionBuilder.WriteString("\n**S2:**\n")

	for _, controller := range data.Results.Tower {
		fmt.Fprintf(&descriptionBuilder,
			"- %s %s - %s\n",
			controller.FirstName,
			controller.LastName,
			secToTime(controller.TotalSeconds),
		)
	}

	descriptionBuilder.WriteString("\n**S1:**\n")

	for _, controller := range data.Results.Ground {
		fmt.Fprintf(&descriptionBuilder,
			"- %s %s - %s\n",
			controller.FirstName,
			controller.LastName,
			secToTime(controller.TotalSeconds),
		)
	}

	return &discordgo.MessageEmbed{
		Title:     "Top 3 Quarter Totals for All Ratings",
		Timestamp: time.Now().Format(time.RFC3339),
		Color:     0x0099ff,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf(
				"%s %d - Updated Hourly.",
				helpers.CapitalizeFirst(data.Period.Unit),
				data.Period.CurrentPeriod,
			),
		},
		Description: descriptionBuilder.String(),
	}
}

func secToTime(seconds int) string {
	dur := time.Duration(seconds) * time.Second
	h := int(dur.Hours())
	m := int(dur.Minutes()) % 60
	s := int(dur.Seconds()) % 60

	return fmt.Sprintf("%dh %dm %ds", h, m, s)
}
