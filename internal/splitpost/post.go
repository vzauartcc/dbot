package splitpost

import (
	"bytes"
	"context"
	"errors"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/cache"
	"github.com/vzauartcc/dbot/internal/splitmap"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

var errNoSplitMapsRendered = errors.New("no split map levels rendered")

const ChannelID = "756591476569276544"

func RegisterQueueHandler() {
	cache.RegisterQueueHandler("dbot:update_split", handleUpdateSplit)
}

func handleUpdateSplit(ctx context.Context, s *discordgo.Session) {
	err := Post(ctx, s, ChannelID)
	if err != nil {
		slog.ErrorContext(ctx, "Error posting split maps", "error", err)
		telemetry.RecordError(ctx, err, "post split maps failed")
	}
}

func Post(ctx context.Context, s *discordgo.Session, channelID string) error {
	previousID, err := cache.GetSplitMapMessage(ctx, channelID)
	if err != nil {
		slog.WarnContext(ctx, "Error reading previous split map message id",
			"channel_id", channelID,
			"error", err,
		)
	}

	if previousID != "" {
		err = helpers.ChannelMessageDelete(s, channelID, previousID)
		if err != nil {
			slog.WarnContext(ctx, "Error deleting previous split map message",
				"channel_id", channelID,
				"message_id", previousID,
				"error", err,
			)
		}
	}

	attachments, err := attachments(ctx)
	if err != nil {
		return err
	}

	msg, err := helpers.ChannelMessageSendComplex(s, channelID, &discordgo.MessageSend{
		Files: attachments,
	})
	if err != nil {
		return err
	}

	err = cache.SetSplitMapMessage(ctx, channelID, msg.ID)
	if err != nil {
		slog.WarnContext(ctx, "Error storing split map message id",
			"channel_id", channelID,
			"message_id", msg.ID,
			"error", err,
		)
	}

	return nil
}

func attachments(ctx context.Context) ([]*discordgo.File, error) {
	client := zauapi.GetClient()

	geojson, err := client.GetSplitGeojson(ctx)
	if err != nil {
		return nil, err
	}

	ownership, err := client.GetSplitOwnership(ctx)
	if err != nil {
		return nil, err
	}

	styler := splitmap.NewStyler(geojson, ownership)
	opts := splitmap.DefaultOptions()

	levels := []string{splitmap.LevelHigh, splitmap.LevelLow}
	out := make([]*discordgo.File, 0, len(levels))

	for _, level := range levels {
		data, err := splitmap.RenderBytes(styler.Build(level), opts)
		if err != nil {
			return nil, err
		}

		out = append(out, &discordgo.File{
			Name:        "sectors-" + level + ".png",
			ContentType: "image/png",
			Reader:      bytes.NewReader(data),
		})
	}

	if len(out) == 0 {
		return nil, errNoSplitMapsRendered
	}

	return out, nil
}
