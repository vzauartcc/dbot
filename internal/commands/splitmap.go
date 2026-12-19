package commands

import (
	"bytes"
	"context"
	"errors"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/splitmap"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

var errNoSplitMapsRendered = errors.New("no split map levels rendered")

// splitMapChannelID is the only channel /splitmap may be used in, matching the
// channel /pirep is restricted to.
const splitMapChannelID = "756591476569276544"

var SplitMap = &discordgo.ApplicationCommand{
	Name:        "splitmap",
	Description: "Post the current high/low altitude sector split maps",
}

func SplitMapHandler(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !helpers.SendThinking(ctx, s, i, "splitmap", true) {
		return
	}

	if i.ChannelID != splitMapChannelID {
		sendFollowUpMessage(
			ctx,
			s,
			i.Interaction,
			"splitmap",
			"This command may not be used in this channel.",
		)

		return
	}

	files, err := buildSplitMapFiles(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error rendering split maps for /splitmap",
			"member", helpers.GetMemberName(i.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "render split maps failed")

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
		Files: files,
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error sending split maps for /splitmap",
			"member", helpers.GetMemberName(i.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "send split maps failed")
	}
}

// buildSplitMapFiles fetches the split payloads and renders both altitude
// levels as PNG attachments.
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
