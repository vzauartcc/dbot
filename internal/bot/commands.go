package bot

import (
	"context"
	"log/slog"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/commands"
	"github.com/vzauartcc/dbot/internal/config"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
	"go.opentelemetry.io/otel/attribute"
)

func RegisterCommands(ctx context.Context, s *discordgo.Session) {
	ctx, span := telemetry.Tracer().Start(ctx, "bot.register_commands")
	defer span.End()

	cfg, err := config.ParseConfig()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to parse config for command registration", "error", err)

		return
	}

	guildID := cfg.DiscordServerID
	if strings.TrimSpace(guildID) == "" {
		slog.InfoContext(ctx, "Skipping command registration due to missing DISCORD_SERVER_ID")

		return
	}

	span.SetAttributes(attribute.String("discord.guild_id", guildID))
	slog.InfoContext(ctx, "Registering commands...", "guild_id", guildID)

	for _, cmd := range commands.AllCommands {
		_, err := helpers.ApplicationCommandCreate(s, guildID, cmd)
		if err != nil {
			slog.ErrorContext(ctx, "Error registering command", "command", cmd.Name, "error", err)
			telemetry.RecordError(ctx, err, "register command failed")

			continue
		}

		slog.InfoContext(ctx, "Registered command", "command", cmd.Name)
	}
}

func UnregisterCommands(ctx context.Context, s *discordgo.Session) error {
	ctx, span := telemetry.Tracer().Start(ctx, "bot.unregister_commands")
	defer span.End()

	commands, err := helpers.ApplicationCommands(s, "")
	if err != nil {
		telemetry.RecordError(ctx, err, "list global commands failed")

		return err
	}

	for _, v := range commands {
		err := helpers.ApplicationCommandDelete(s, "", v.ID)
		if err != nil {
			slog.ErrorContext(ctx, "Error deleting global application command",
				"command_id", v.ID,
				"error", err,
			)
		}
	}

	for _, guild := range s.State.Guilds {
		cmds, err := helpers.ApplicationCommands(s, guild.ID)
		if err != nil {
			slog.ErrorContext(ctx, "Error listing guild application commands",
				"guild_id", guild.ID,
				"error", err,
			)

			continue
		}

		for _, v := range cmds {
			err := helpers.ApplicationCommandDelete(s, guild.ID, v.ID)
			if err != nil {
				slog.ErrorContext(ctx, "Error deleting guild application command",
					"guild_id", guild.ID,
					"command_id", v.ID,
					"error", err,
				)
			}
		}
	}

	return nil
}
