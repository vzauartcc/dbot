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

		ctx, span := tracer.Start(context.Background(), "command."+commandName,
			trace.WithAttributes(
				attribute.String("command.name", commandName),
				attribute.String("command.guild_id", i.GuildID),
				attribute.String("command.channel_id", i.ChannelID),
				attribute.String("command.user_id", i.Member.User.ID),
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
