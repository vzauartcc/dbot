package tasks

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/cache"
	"github.com/vzauartcc/dbot/internal/telemetry"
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
			messages, err := fetchAllMessages(ctx, m.Session, channelID)
			if err != nil {
				slog.ErrorContext(ctx, "Error fetching channel messages for cleanup",
					"channel_id", channelID,
					"error", err,
				)
				telemetry.RecordError(ctx, err, "fetch channel messages failed")

				if len(messages) == 0 {
					continue
				}
			}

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

			select {
			case <-time.After(65 * time.Second):
			case <-ctx.Done():
				return
			}
		}
	}
}

func fetchAllMessages(ctx context.Context, s *discordgo.Session, channelID string) ([]*discordgo.Message, error) {
	var retval []*discordgo.Message

	beforeID := ""

	for {
		ctxErr := ctx.Err()
		if ctxErr != nil {
			return retval, ctxErr
		}

		messages, err := helpers.ChannelMessages(s, channelID, 100, beforeID, "", "")
		if err != nil {
			return retval, fmt.Errorf("fetch messages for channel %s: %w", channelID, err)
		}

		retval = append(retval, messages...)

		if len(messages) < 100 {
			break
		}

		beforeID = messages[len(messages)-1].ID
	}

	return retval, nil
}
