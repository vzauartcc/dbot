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

func (m *Manager) UpdateOnlineControllers(ctx context.Context) {
	if !cache.IsSessionReady() {
		slog.InfoContext(ctx, "[OnlineControllers] Skipping UpdateOnlineControllers: session not ready")

		return
	}

	online, err := zauapi.GetClient().GetOnlineATC(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting online data", "error", err)

		return
	}

	var builder strings.Builder

	for _, controller := range online.Controllers {
		fmt.Fprintf(
			&builder,
			"- %s - %s - %s\n",
			controller.Name,
			controller.Position,
			secToTime(int(time.Since(controller.LogonTime).Seconds())),
		)
	}

	description := builder.String()
	if strings.TrimSpace(description) == "" {
		description = "No controllers online"
	}

	embed := &discordgo.MessageEmbed{
		Title:       "Online Controllers",
		Description: description,
		Timestamp:   time.Now().Format(time.RFC3339),
		Color:       0x57F287,
	}

	for _, guild := range m.Session.State.Guilds {
		cfg, ok := models.GetConfig(guild.ID)
		if !ok {
			continue
		}

		edit := &discordgo.MessageEdit{
			ID:      cfg.GetOnlineMessage(),
			Channel: cfg.GetOnlineChannel(),
			Embeds:  &[]*discordgo.MessageEmbed{embed},
		}

		err := helpers.TryMessageEdit(ctx, m.Session, edit, "Online Controllers")
		if err == nil {
			return
		}

		slog.InfoContext(ctx, "Could not edit Online Controllers message, sending new message...")

		sentMsg, err := helpers.ChannelMessageSendEmbed(m.Session, cfg.GetOnlineChannel(), embed)
		if err != nil {
			slog.ErrorContext(ctx, "Error sending new Online Controllers message", "error", err)
		} else {
			cfg.SetOnlineMessage(ctx, sentMsg.ID, zauapi.GetClient())
		}
	}
}
