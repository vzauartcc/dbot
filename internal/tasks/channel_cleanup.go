package tasks

import (
	"context"
	"log/slog"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/cache"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

func (m *Manager) CleanupChannels(ctx context.Context) {
	if !cache.IsSessionReady() {
		slog.InfoContext(ctx, "[ChannelCleanup] Skipping CleanupChannels: session not ready")

		return
	}

	slog.InfoContext(ctx, "Starting channel cleanup task")

	for _, cfg := range models.GetConfigs() {
		for channelID, keepMsgID := range cfg.GetCleanupChannels() {
			messages := fetchAllMessages(m.Session, channelID)
			count, errored, total := 0, 0, 0

			for _, msg := range messages {
				if msg.ID != keepMsgID {
					total++

					err := helpers.ChannelMessageDelete(m.Session, channelID, msg.ID)
					if err != nil {
						slog.ErrorContext(ctx, "Error deleting message",
							"message_id", msg.ID,
							"channel_id", channelID,
							"error", err,
						)

						errored++
					} else {
						count++
					}
				}
			}

			slog.InfoContext(ctx, "Channel cleanup completed",
				"deleted", count,
				"total", total,
				"failed", errored,
				"channel_id", channelID,
			)

			time.Sleep(65 * time.Second)
		}
	}
}

func fetchAllMessages(s *discordgo.Session, channelID string) []*discordgo.Message {
	var retval []*discordgo.Message

	beforeID := ""

	for {
		messages, err := helpers.ChannelMessages(s, channelID, 100, beforeID, "", "")
		if err != nil {
			break
		}

		retval = append(retval, messages...)

		if len(messages) < 100 {
			break
		}

		beforeID = messages[len(messages)-1].ID
	}

	return retval
}
