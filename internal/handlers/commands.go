package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/commands"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func handleApplicationCommands(
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
) {
	commandName := i.ApplicationCommandData().Name

	options := i.ApplicationCommandData().Options

	optionNames := make([]string, len(options))
	for index, option := range options {
		optionNames[index] = option.Name
	}

	ctx, span := telemetry.Tracer().Start(context.Background(), "command."+commandName,
		trace.WithAttributes(
			attribute.String("command.name", commandName),
			attribute.String("command.guild_id", i.GuildID),
			attribute.String("command.channel_id", i.ChannelID),
			attribute.String("command.user_id", interactionUserID(i)),
			attribute.String("interaction.id", i.ID),
			attribute.String("interaction.type", interactionTypeString(i.Type)),
			attribute.Int("command.option_count", len(options)),
			attribute.String("command.option_names", strings.Join(optionNames, ",")),
		),
	)
	defer span.End()

	handler, ok := commands.CommandHandlers[commandName]
	if !ok {
		slog.WarnContext(ctx, "Received interaction for a command not registered",
			"command", commandName,
			"member", helpers.GetMemberName(i.Member),
		)

		span.SetStatus(codes.Error, "unregistered command")

		return
	}

	logCommand(ctx, i)

	handler(ctx, s, i)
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

func interactionUserID(i *discordgo.InteractionCreate) string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}

	if i.User != nil {
		return i.User.ID
	}

	return ""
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
