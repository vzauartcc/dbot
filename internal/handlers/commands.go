package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/commands"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func handleApplicationCommands(
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
) {
	commandName := i.ApplicationCommandData().Name
	if handler, ok := commands.CommandHandlers[commandName]; ok {
		// Start root span for this command
		tracer := telemetry.Tracer()

		optionsJSON, err := json.Marshal(i.ApplicationCommandData().Options)
		if err != nil {
			optionsJSON = []byte("{}")
		}

		ctx, span := tracer.Start(context.Background(), "command."+commandName,
			trace.WithAttributes(
				attribute.String("command.name", commandName),
				attribute.String("command.guild_id", i.GuildID),
				attribute.String("command.channel_id", i.ChannelID),
				attribute.String("command.user_id", i.Member.User.ID),
				attribute.String("interaction.id", i.ID),
				attribute.String("interaction.type", interactionTypeString(i.Type)),
				attribute.String("command.options", string(optionsJSON)),
			),
		)
		defer span.End()

		logCommand(ctx, i)

		// Run handler with span in context
		handler(ctx, s, i)
	} else {
		slog.WarnContext(context.Background(), "Received interaction for a command not registered",
			"command", commandName,
			"member", helpers.GetMemberName(i.Member),
		)
	}
}

func logCommand(ctx context.Context, i *discordgo.InteractionCreate) {
	name := i.ApplicationCommandData().Name

	options := i.ApplicationCommandData().Options

	args := make([]string, len(options))
	for i := range options {
		opt := options[i]
		args[i] = fmt.Sprintf("%s: %v", opt.Name, opt.Value)
	}

	optionsString := strings.Join(args, ", ")
	if optionsString == "" {
		optionsString = "none"
	}

	slog.InfoContext(ctx, "Command executed",
		"member", helpers.GetMemberName(i.Member),
		"command", name,
		"options", optionsString,
	)
}

func interactionTypeString(interactionType discordgo.InteractionType) string {
	switch interactionType {
	case discordgo.InteractionPing:
		return "PING"
	case discordgo.InteractionApplicationCommand:
		return "APPLICATION_COMMAND"
	case discordgo.InteractionMessageComponent:
		return "MESSAGE_COMPONENT"
	case discordgo.InteractionApplicationCommandAutocomplete:
		return "APPLICATION_COMMAND_AUTOCOMPLETE"
	case discordgo.InteractionModalSubmit:
		return "MODAL_SUBMIT"
	default:
		return fmt.Sprintf("UNKNOWN(%d)", interactionType)
	}
}
