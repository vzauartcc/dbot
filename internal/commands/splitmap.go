package commands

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

const SplitMapChannelID = "756591476569276544"

var RegisterSplitMapQueueHandler = func() {
	cache.RegisterQueueHandler("dbot:update_split", handleSplitMapUpdate)
}

func handleSplitMapUpdate(ctx context.Context, s *discordgo.Session) {
	err := PostSplitMaps(ctx, s, SplitMapChannelID)
	if err != nil {
		slog.ErrorContext(ctx, "Error posting split maps", "error", err)
		telemetry.RecordError(ctx, err, "post split maps failed")
	}
}

var SplitMap = &discordgo.ApplicationCommand{
	Name:        "splitmap",
	Description: "Post the current high/low altitude sector split maps",
}

func SplitMapHandler(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !helpers.SendThinking(ctx, s, i, "splitmap", true) {
		return
	}

	if i.ChannelID != SplitMapChannelID {
		sendFollowUpMessage(
			ctx,
			s,
			i.Interaction,
			"splitmap",
			"This command may not be used in this channel.",
		)

		return
	}

	err := PostSplitMaps(ctx, s, SplitMapChannelID)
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

func PostSplitMaps(ctx context.Context, s *discordgo.Session, channelID string) error {
	files, err := buildSplitMapFiles(ctx)
	if err != nil {
		return err
	}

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

	msg, err := helpers.ChannelMessageSendComplex(s, channelID, &discordgo.MessageSend{
		Files: files,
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

func buildSplitMapFiles(ctx context.Context) ([]*discordgo.File, error) {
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
	files := make([]*discordgo.File, 0, len(levels))

	for _, level := range levels {
		data, err := splitmap.RenderBytes(styler.Build(level), opts)
		if err != nil {
			return nil, err
		}

		files = append(files, &discordgo.File{
			Name:        "sectors-" + level + ".png",
			ContentType: "image/png",
			Reader:      bytes.NewReader(data),
		})
	}

	if len(files) == 0 {
		return nil, errNoSplitMapsRendered
	}

	return files, nil
}
