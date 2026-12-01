package handlers

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/cache"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var reminderMessages sync.Map

func HandleMessage(s *discordgo.Session, message *discordgo.MessageCreate) {
	if message.Author == nil {
		return
	}

	isATCSCCChannel := message.ChannelID == "544667260980297737" || message.ChannelID == "756596099103457301"
	isSelf := s.State != nil && s.State.User != nil && message.Author.ID == s.State.User.ID

	// ATCSCC ingestion intentionally processes bot messages; drop other bot
	// traffic before creating a span so we do not pay for noise.
	if (isSelf || message.Author.Bot) && !isATCSCCChannel {
		return
	}

	tracer := telemetry.Tracer()

	referencedMsgID := ""
	if message.ReferencedMessage != nil {
		referencedMsgID = message.ReferencedMessage.ID
	}

	ctx, span := tracer.Start(context.Background(), "message.handle",
		trace.WithAttributes(
			attribute.String("message.id", message.ID),
			attribute.String("message.guild_id", message.GuildID),
			attribute.String("message.channel_id", message.ChannelID),
			attribute.String("message.author_id", message.Author.ID),
			attribute.String("message.author_username", message.Author.Username),
			attribute.Bool("message.is_bot", message.Author.Bot),
			attribute.Int("message.type", int(message.Type)),
			attribute.Int("message.content_length", len(message.Content)),
			attribute.Bool("message.has_embeds", len(message.Embeds) > 0),
			attribute.Bool("message.has_attachments", len(message.Attachments) > 0),
			attribute.String("message.referenced_message_id", referencedMsgID),
		),
	)
	defer span.End()

	if isATCSCCChannel {
		handleAtcsccChannels(ctx, s, message)

		return
	}

	cfg, ok := models.GetConfig(message.GuildID)
	if !ok {
		return
	}

	if _, ok := cfg.GetRepostChannels()[message.ChannelID]; ok {
		handleRepostChannel(ctx, s, message, cfg.GetRepostChannels()[message.ChannelID])

		return
	}

	if _, ok := cfg.GetReminderChannels()[message.ChannelID]; ok {
		handleReminderChannel(ctx, s, message, cfg.GetReminderChannels()[message.ChannelID])

		return
	}
}

func handleRepostChannel(
	ctx context.Context,
	s *discordgo.Session,
	message *discordgo.MessageCreate,
	title string,
) {
	if strings.TrimSpace(message.Content) == "" {
		return
	}

	avatarURL := message.Author.AvatarURL("")
	if message.Member != nil && message.Member.Avatar != "" && message.Member.User != nil {
		avatarURL = message.Member.AvatarURL("")
	}

	username := message.Author.Username
	if message.Member != nil {
		username = message.Member.Nick
	}

	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: message.Content,
		Color:       0x0099ff,
		Footer: &discordgo.MessageEmbedFooter{
			Text:    username,
			IconURL: avatarURL,
		},
		Timestamp: time.Now().Format(time.RFC3339),
	}

	_, err := helpers.ChannelMessageSendComplex(s, message.ChannelID, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
	})
	if err != nil {
		slog.ErrorContext(ctx, "Failed to post embed in repost channel",
			"channel_id", message.ChannelID,
			"error", err,
		)

		return
	}

	err = helpers.ChannelMessageDelete(s, message.ChannelID, message.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Error deleting message in report channel",
			"message_id", message.ID,
			"channel_id", message.ChannelID,
			"error", err,
		)
	}
}

func handleReminderChannel(ctx context.Context, s *discordgo.Session, message *discordgo.MessageCreate, content string) {
	msgID, err := cache.GetReminderMessage(ctx, message.ChannelID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting reminder message from redis",
			"channel_id", message.ChannelID,
			"error", err,
		)

		storedMsgID, ok := reminderMessages.Load(message.ChannelID)
		if !ok || storedMsgID == "" {
			slog.InfoContext(ctx, "No existing reminder message, creating", "channel_id", message.ChannelID)
			sendMessage(ctx, s, message.ChannelID, content)

			return
		}

		msgID, _ = storedMsgID.(string)
	}

	oldReminderMessage, err := helpers.ChannelMessage(s, message.ChannelID, msgID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting existing reminder message, sending new one",
			"channel_id", message.ChannelID,
			"error", err,
		)

		sendMessage(ctx, s, message.ChannelID, content)

		return
	}

	if time.Since(oldReminderMessage.Timestamp) >= 90*time.Second {
		err = helpers.ChannelMessageDelete(s, oldReminderMessage.ChannelID, oldReminderMessage.ID)
		if err != nil {
			slog.ErrorContext(ctx, "Error deleting old reminder message",
				"channel_id", message.ChannelID,
				"error", err,
			)
		}

		sendMessage(ctx, s, message.ChannelID, content)
	} else {
		slog.InfoContext(ctx, "Reminder message is less than 90 seconds old",
			"channel_id", message.ChannelID,
			"age", time.Since(oldReminderMessage.Timestamp),
		)
	}
}

func sendMessage(ctx context.Context, s *discordgo.Session, channelID, content string) {
	msg, err := helpers.ChannelMessageSend(s, channelID, content)
	if err != nil {
		slog.ErrorContext(ctx, "Error sending reminder message",
			"channel_id", channelID,
			"error", err,
		)

		return
	}

	reminderMessages.Store(msg.ChannelID, msg.ID)

	err = cache.SetReminderMessage(ctx, channelID, msg.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Error setting reminder message in redis",
			"channel_id", channelID,
			"error", err,
		)
	}
}

var atcsccFacilities = map[string]struct{}{
	"ZAU": {},
	"C90": {},
	"ORD": {},
	"MDW": {},
	"CID": {},
	"CMI": {},
	"FWA": {},
	"GRR": {},
	"MKE": {},
	"MLI": {},
	"MSN": {},
	"PIA": {},
	"SBN": {},
	// "ARR": {}, // Disabled because it matches "Arrival" abbreviation
	"AZO": {},
	"BMI": {},
	"BTL": {},
	"DBQ": {},
	"DEC": {},
	"DPA": {},
	"EKM": {},
	"ENW": {},
	"GUS": {},
	"GYY": {},
	"JVL": {},
	"LAF": {},
	"LOT": {},
	"MKG": {},
	"MWC": {},
	"OSH": {},
	"PWK": {},
	"RFD": {},
	"UES": {},
	"UGN": {},
	"VOK": {},

	"KORD": {},
	"KMDW": {},
	"KCID": {},
	"KCMI": {},
	"KFWA": {},
	"KGRR": {},
	"KMKE": {},
	"KMLI": {},
	"KMSN": {},
	"KPIA": {},
	"KSBN": {},
	"KARR": {},
	"KAZO": {},
	"KBMI": {},
	"KBTL": {},
	"KDBQ": {},
	"KDEC": {},
	"KDPA": {},
	"KEKM": {},
	"KENW": {},
	"KGUS": {},
	"KGYY": {},
	"KJVL": {},
	"KLAF": {},
	"KLOT": {},
	"KMKG": {},
	"KMWC": {},
	"KOSH": {},
	"KPWK": {},
	"KRFD": {},
	"KUES": {},
	"KUGN": {},
	"KVOK": {},
}

func handleAtcsccChannels(ctx context.Context, s *discordgo.Session, message *discordgo.MessageCreate) {
	slog.InfoContext(ctx, "processing ATCSCC message", "message_id", message.ID)

	parts := strings.FieldsFunc(message.Content, func(r rune) bool {
		return r == ' ' || r == ':' || r == '/'
	})

	for _, word := range parts {
		if _, ok := atcsccFacilities[word]; ok {
			slog.InfoContext(ctx, "matched token", "word", word)

			// For testing, use my test channel
			_, err := helpers.ChannelMessageSend(s, "1423816312299196426", message.Content)
			if err != nil {
				slog.ErrorContext(ctx, "Error reposting ATCSCC message", "error", err)
			}

			return
		}
	}
}
