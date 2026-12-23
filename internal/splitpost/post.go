package splitpost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"sort"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/splitmap"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

var errNoSplitMapsRendered = errors.New("no split map levels rendered")

const ChannelID = "756591476569276544"

type Store interface {
	Previous(ctx context.Context, channelID string) (string, error)
	Save(ctx context.Context, channelID, messageID string) error
	Fingerprint(ctx context.Context, channelID string) (string, error)
	SaveFingerprint(ctx context.Context, channelID, fingerprint string) error
}

func Post(ctx context.Context, s *discordgo.Session, channelID string, store Store, skipUnchanged bool) error {
	geojson, ownership, err := fetch(ctx)
	if err != nil {
		return err
	}

	fingerprint := fingerprintOf(ownership)

	if skipUnchanged {
		previous, err := store.Fingerprint(ctx, channelID)
		if err != nil {
			slog.WarnContext(ctx, "Error reading previous split fingerprint",
				"channel_id", channelID,
				"error", err,
			)
		} else if previous == fingerprint {
			slog.InfoContext(ctx, "Split data unchanged, skipping post",
				"channel_id", channelID,
				"fingerprint", fingerprint,
			)

			return nil
		}
	}

	files, embeds, err := attachments(geojson, ownership)
	if err != nil {
		return err
	}

	previousID, err := store.Previous(ctx, channelID)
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
		Content: "Current Split",
		Files:   files,
		Embeds:  embeds,
	})
	if err != nil {
		return err
	}

	err = store.Save(ctx, channelID, msg.ID)
	if err != nil {
		slog.WarnContext(ctx, "Error storing split map message id",
			"channel_id", channelID,
			"message_id", msg.ID,
			"error", err,
		)
	}

	err = store.SaveFingerprint(ctx, channelID, fingerprint)
	if err != nil {
		slog.WarnContext(ctx, "Error storing split fingerprint",
			"channel_id", channelID,
			"error", err,
		)
	}

	return nil
}

func fetch(ctx context.Context) (splitmap.GeojsonResponse, splitmap.OwnershipResponse, error) {
	client := zauapi.GetClient()

	geojson, err := client.GetSplitGeojson(ctx)
	if err != nil {
		return splitmap.GeojsonResponse{}, splitmap.OwnershipResponse{}, err
	}

	ownership, err := client.GetSplitOwnership(ctx)
	if err != nil {
		return splitmap.GeojsonResponse{}, splitmap.OwnershipResponse{}, err
	}

	return geojson, ownership, nil
}

func attachments(
	geojson splitmap.GeojsonResponse,
	ownership splitmap.OwnershipResponse,
) ([]*discordgo.File, []*discordgo.MessageEmbed, error) {
	styler := splitmap.NewStyler(geojson, ownership)
	opts := splitmap.DefaultOptions()

	levels := []string{splitmap.LevelHigh, splitmap.LevelLow}
	files := make([]*discordgo.File, 0, len(levels))
	embeds := make([]*discordgo.MessageEmbed, 0, len(levels))

	for _, level := range levels {
		data, err := splitmap.RenderBytes(styler.Build(level), opts)
		if err != nil {
			return nil, nil, err
		}

		name := "sectors-" + level + ".png"
		files = append(files, &discordgo.File{
			Name:        name,
			ContentType: "image/png",
			Reader:      bytes.NewReader(data),
		})
		embeds = append(embeds, &discordgo.MessageEmbed{
			Image: &discordgo.MessageEmbedImage{URL: "attachment://" + name},
		})
	}

	if len(files) == 0 {
		return nil, nil, errNoSplitMapsRendered
	}

	return files, embeds, nil
}

// fingerprintOf hashes the ownership payload. The geojson is static, so the
// ownership maps are what actually change.
func fingerprintOf(ownership splitmap.OwnershipResponse) string {
	sum := sha256.New()

	write := func(value map[string]string) {
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}

		sort.Strings(keys)

		for _, key := range keys {
			sum.Write([]byte(key))
			sum.Write([]byte{0})
			sum.Write([]byte(value[key]))
			sum.Write([]byte{0})
		}
	}

	write(ownership.Ownership.ZAU.High)
	write(ownership.Ownership.ZAU.Low)

	for _, center := range []string{"zmp", "zob", "zid", "zkc"} {
		write(ownership.Ownership.Center(center))
	}

	return hex.EncodeToString(sum.Sum(nil))
}
