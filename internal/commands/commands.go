package commands

import (
	"context"
	"log/slog"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

type HandlerFunc func(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate)

var AllCommands = []*discordgo.ApplicationCommand{
	CID,
	CreateInstructorChannel,
	GetRoles,
	GiveRoles,
	Ping,
	Pirep,
	SplitMap,
	Staff,
}

var CommandHandlers = map[string]HandlerFunc{
	"create-instructor-channel": CreateInstructorChannelHandler,
	"cid":                       CidHandler,
	"getroles":                  GetRolesHandler,
	"giveroles":                 GetRolesHandler,
	"ping":                      PingHandler,
	"pirep":                     PirepHandler,
	"splitmap":                  SplitMapHandler,
	"staff":                     StaffHandler,
}

func int64Ptr(v int64) *int64 {
	p := new(int64)
	*p = v

	return p
}

func sendFollowUpMessage(
	ctx context.Context,
	s *discordgo.Session,
	i *discordgo.Interaction,
	command, content string,
) {
	_, err := helpers.FollowupMessageCreate(s, i, true, &discordgo.WebhookParams{
		Content: content,
		Flags:   discordgo.MessageFlagsEphemeral,
	})
	if err != nil {
		slog.ErrorContext(ctx, "Error sending failure response",
			"command", command,
			"member", helpers.GetMemberName(i.Member),
			"error", err,
		)
		telemetry.RecordError(ctx, err, "send follow-up failed")
	}
}
