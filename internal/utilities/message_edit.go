package helpers

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

var waitTimes = []time.Duration{0, 1 * time.Second, 5 * time.Second, 10 * time.Second}

func TryMessageEdit(
	ctx context.Context,
	s *discordgo.Session,
	edit *discordgo.MessageEdit,
	msg string,
) error {
	var err error

	for _, delay := range waitTimes {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}

		_, err = ChannelMessageEditComplex(s, edit)
		if err == nil {
			return nil
		}

		// If message is deleted (404), immediately go to send.
		if strings.Contains(err.Error(), "404") {
			break
		}

		slog.WarnContext(ctx, "Retrying message edit due to error",
			"message", msg,
			"error", err,
		)
	}

	return err
}
