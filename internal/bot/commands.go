package bot

import (
	"log/slog"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/commands"
	"github.com/vzauartcc/dbot/internal/config"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

func RegisterCommands(s *discordgo.Session) {
	cfg, err := config.ParseConfig()
	if err != nil {
		slog.Error("Failed to parse config for command registration", "error", err)

		return
	}

	guildID := cfg.DiscordServerID
	if strings.TrimSpace(guildID) == "" {
		slog.Info("Skipping command registration due to missing DISCORD_SERVER_ID")

		return
	}

	slog.Info("Registering commands...")

	for _, cmd := range commands.AllCommands {
		_, err := helpers.ApplicationCommandCreate(s, guildID, cmd)
		if err != nil {
			slog.Error("Error registering command", "command", cmd.Name, "error", err)
		}

		slog.Info("Registered command", "command", cmd.Name)
	}
}

func UnregisterCommands(s *discordgo.Session) error {
	commands, err := helpers.ApplicationCommands(s, "")
	if err != nil {
		return err
	}

	for _, v := range commands {
		_ = helpers.ApplicationCommandDelete(s, "", v.ID)
	}

	for _, guild := range s.State.Guilds {
		cmds, err := helpers.ApplicationCommands(s, guild.ID)
		if err != nil {
			continue
		}

		for _, v := range cmds {
			_ = helpers.ApplicationCommandDelete(s, guild.ID, v.ID)
		}
	}

	return nil
}
