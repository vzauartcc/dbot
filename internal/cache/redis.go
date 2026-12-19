package cache

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/config"
	"github.com/vzauartcc/dbot/internal/splitpost"
	"github.com/vzauartcc/dbot/internal/telemetry"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type UserData struct {
	ID    string `json:"discord"`
	Token string `json:"token"`
}

var (
	instance        *Instance
	ErrNotConnected = errors.New("redis not connected")
	sessionReady    atomic.Bool
)

type Instance struct {
	client *redis.Client
	ctx    context.Context
}

func ConnectRedis(ctx context.Context, cfg *config.Config) error {
	redisURL := cfg.RedisURI
	if strings.TrimSpace(redisURL) == "" {
		return ErrNotConnected
	}

	redisOpts, err := redis.ParseURL(redisURL)
	if err != nil {
		return err
	}

	redisOpts.ClientName = "dbot"
	redisOpts.MaintNotificationsConfig = &maintnotifications.Config{
		Mode: maintnotifications.ModeDisabled,
	}

	instance = &Instance{
		client: redis.NewClient(redisOpts),
		ctx:    ctx,
	}

	return nil
}

func DisconnectRedis() {
	if instance == nil || instance.client == nil {
		return
	}

	instance.client.Close()
}

func SetSessionReady(ready bool) {
	sessionReady.Store(ready)
}

func IsSessionReady() bool {
	return sessionReady.Load()
}

func GetReminderMessage(ctx context.Context, channelID string) (string, error) {
	if instance == nil || instance.client == nil {
		return "", ErrNotConnected
	}

	key := "dbot:reminder:" + channelID

	result, err := instance.client.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", nil
		}

		return "", err
	}

	return result, nil
}

func SetReminderMessage(ctx context.Context, channelID string, messageID string) error {
	if instance == nil || instance.client == nil {
		return ErrNotConnected
	}

	key := "dbot:reminder:" + channelID

	err := instance.client.Set(ctx, key, messageID, 0).Err()
	if err != nil {
		return err
	}

	return nil
}

func GetSplitMapMessage(ctx context.Context, channelID string) (string, error) {
	if instance == nil || instance.client == nil {
		return "", ErrNotConnected
	}

	result, err := instance.client.Get(ctx, "dbot:splitmap:"+channelID).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", nil
		}

		return "", err
	}

	return result, nil
}

func SetSplitMapMessage(ctx context.Context, channelID, messageID string) error {
	if instance == nil || instance.client == nil {
		return ErrNotConnected
	}

	return instance.client.Set(ctx, "dbot:splitmap:"+channelID, messageID, 0).Err()
}

func GetSplitFingerprint(ctx context.Context, channelID string) (string, error) {
	if instance == nil || instance.client == nil {
		return "", ErrNotConnected
	}

	result, err := instance.client.Get(ctx, "dbot:splitfingerprint:"+channelID).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", nil
		}

		return "", err
	}

	return result, nil
}

func SetSplitFingerprint(ctx context.Context, channelID, fingerprint string) error {
	if instance == nil || instance.client == nil {
		return ErrNotConnected
	}

	return instance.client.Set(ctx, "dbot:splitfingerprint:"+channelID, fingerprint, 0).Err()
}

func StartRedisQueue(s *discordgo.Session, cfg *config.Config) {
	ctx := context.Background()
	if instance != nil && instance.ctx != nil {
		ctx = instance.ctx
	}

	if strings.TrimSpace(cfg.DiscordServerID) == "" {
		slog.InfoContext(ctx, "Redis queue skipped due to no DISCORD_SERVER_ID")

		return
	}

	slog.InfoContext(ctx, "Listening for Discord link events...")

	guildID := cfg.DiscordServerID

	for {
		if instance == nil || instance.client == nil {
			slog.InfoContext(ctx, "Redis queue aborted due to no Redis connection")

			return
		}

		if !sessionReady.Load() {
			slog.InfoContext(ctx, "Session not ready, waiting for reconnect...")

			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return
			}

			continue
		}

		result, err := instance.client.BRPop(ctx, 0, "dbot:new_discord_user", "dbot:remove_discord_user", "dbot:update_user", "dbot:config_update", "dbot:student_assignment", "dbot:update_split").
			Result()
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				slog.InfoContext(ctx, "Redis queue stopped, context closed")

				return
			}

			slog.ErrorContext(ctx, "Error during Redis queue", "error", err)

			continue
		}

		handleQueueMessage(ctx, s, result[0], result[1], guildID)
	}
}

func handleQueueMessage(ctx context.Context, s *discordgo.Session, queueName, data, guildID string) {
	ctx, span := telemetry.Tracer().Start(ctx, "redis.queue."+queueName,
		trace.WithAttributes(queueSpanAttributes(queueName, data)...),
	)
	defer span.End()

	if queueName == "dbot:config_update" {
		handleConfigUpdate(ctx)

		return
	}

	if queueName == "dbot:update_split" {
		handleSplitUpdate(ctx, s)

		return
	}

	cfg, ok := models.GetConfig(guildID)
	if !ok {
		slog.InfoContext(ctx, "Skipping due to missing config", "queue", queueName)

		return
	}

	switch queueName {
	case "dbot:student_assignment":
		handleStudentAssignment(ctx, s, data, cfg)
	case "dbot:update_user":
		handleUserUpdate(ctx, s, guildID, data, cfg)
	case "dbot:new_discord_user":
		handleUserAdd(ctx, s, guildID, data, cfg)
	case "dbot:remove_discord_user":
		handleUserRemove(ctx, s, guildID, data, cfg)
	default:
		slog.WarnContext(ctx, "Unknown queue event", "queue", queueName)
	}
}

func queueSpanAttributes(queueName string, payload string) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("queue.name", queueName),
		attribute.Int("queue.payload_bytes", len(payload)),
	}
}

type SplitMapMessages struct{}

func (SplitMapMessages) Previous(ctx context.Context, channelID string) (string, error) {
	return GetSplitMapMessage(ctx, channelID)
}

func (SplitMapMessages) Save(ctx context.Context, channelID, messageID string) error {
	return SetSplitMapMessage(ctx, channelID, messageID)
}

func (SplitMapMessages) Fingerprint(ctx context.Context, channelID string) (string, error) {
	return GetSplitFingerprint(ctx, channelID)
}

func (SplitMapMessages) SaveFingerprint(ctx context.Context, channelID, fingerprint string) error {
	return SetSplitFingerprint(ctx, channelID, fingerprint)
}

func handleSplitUpdate(ctx context.Context, s *discordgo.Session) {
	err := splitpost.Post(ctx, s, splitpost.ChannelID, SplitMapMessages{}, true)
	if err != nil {
		slog.ErrorContext(ctx, "Error posting split maps", "error", err)
		telemetry.RecordError(ctx, err, "post split maps failed")
	}
}

func handleConfigUpdate(ctx context.Context) {
	slog.InfoContext(ctx, "Received config update event, reloading...")

	cfgs, err := zauapi.GetClient().GetConfigs(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting bot configurations", "error", err)
		telemetry.RecordError(ctx, err, "get bot configs failed")

		return
	}

	for _, cfg := range cfgs {
		slog.InfoContext(ctx, "Caching config for guild", "guild_id", cfg.GuildID)

		models.CacheConfig(cfg)
	}
}

func handleStudentAssignment(
	ctx context.Context,
	s *discordgo.Session,
	data string,
	cfg *models.Config,
) {
	var assignment models.StudentAssignment

	err := json.Unmarshal([]byte(data), &assignment)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"Error unmarshaling JSON data for student_assignment queue",
			"error",
			err,
		)
		telemetry.RecordError(ctx, err, "unmarshal student assignment failed")

		return
	}

	trace.SpanFromContext(ctx).SetAttributes(
		attribute.String("student_id", assignment.StudentID),
		attribute.Int("instructor_cid", assignment.InstructorCID),
	)

	if assignment.StudentID != "" && assignment.InstructorCID != 0 {
		helpers.ProcessStudentAssignment(
			ctx,
			s,
			*cfg,
			assignment.StudentID,
			assignment.InstructorCID,
			assignment.Added,
		)
	}
}

func handleUserUpdate(
	ctx context.Context,
	s *discordgo.Session,
	guildID, data string,
	cfg *models.Config,
) {
	var user models.User

	err := json.Unmarshal([]byte(data), &user)
	if err != nil {
		slog.ErrorContext(ctx, "Error unmarshaling JSON data for queue", "error", err)
		telemetry.RecordError(ctx, err, "unmarshal user update failed")

		return
	}

	trace.SpanFromContext(ctx).SetAttributes(attribute.String("discord_id", user.DiscordID))

	if strings.TrimSpace(user.DiscordID) == "" {
		return
	}

	slog.InfoContext(ctx, "Processing user update",
		"first_name", user.FirstName,
		"last_name", user.LastName,
		"discord_id", user.DiscordID,
	)

	member, err := helpers.GuildMember(s, guildID, user.DiscordID)
	if err != nil {
		slog.ErrorContext(ctx, "[Redis Role Sync] Error getting member",
			"discord_id", user.DiscordID,
			"error", err,
		)
		telemetry.RecordError(ctx, err, "get guild member failed")

		return
	}

	rolesToGive := helpers.RolesToAdd(cfg, user)

	errs := helpers.ExchangeRoles(ctx, s, member, cfg, rolesToGive, "Redis Role Sync", true)
	if len(errs) != 0 {
		slog.ErrorContext(ctx, "Error processing Redis Role Sync",
			"discord_id", user.DiscordID,
			"errors", errs,
		)
		telemetry.RecordError(ctx, errors.Join(errs...), "role sync failed")
	}
}

func handleUserAdd(
	ctx context.Context,
	s *discordgo.Session,
	guildID, data string,
	cfg *models.Config,
) {
	syncRole := findSyncRole(cfg)

	if syncRole == "" {
		slog.InfoContext(ctx, "No sync role found in configuration")

		return
	}

	var user UserData

	err := json.Unmarshal([]byte(data), &user)
	if err != nil {
		slog.ErrorContext(ctx, "Error unmarshaling JSON data for queue", "error", err)
		telemetry.RecordError(ctx, err, "unmarshal new user failed")

		return
	}

	trace.SpanFromContext(ctx).SetAttributes(attribute.String("discord_id", user.ID))

	if strings.TrimSpace(user.ID) == "" {
		slog.InfoContext(ctx, "Skipping new_discord_user due to no Discord ID")

		return
	}

	member, err := helpers.GuildMember(s, guildID, user.ID)

	// User is already a member.
	if err == nil {
		slog.InfoContext(ctx, "Skipping auto-join: already in guild",
			"member", strings.ReplaceAll(helpers.GetMemberName(member), "\n", ""),
		)

		err = helpers.GuildMemberRoleAdd(s, cfg.GuildID, user.ID, syncRole, nil)
		if err != nil {
			slog.ErrorContext(ctx, "Error adding sync role during link event",
				"member", helpers.GetMemberName(member),
			)
			telemetry.RecordError(ctx, err, "add sync role failed")
		}

		return
	}

	err = helpers.GuildMemberAdd(
		s,
		guildID,
		user.ID,
		&discordgo.GuildMemberAddParams{
			AccessToken: user.Token,
			Nick:        "",
			Mute:        false,
			Deaf:        false,
			Roles:       []string{syncRole},
		},
	)
	if err != nil {
		slog.ErrorContext(ctx, "Error auto-joining to guild",
			"user_id", user.ID,
			"error", err,
		)
		telemetry.RecordError(ctx, err, "auto-join failed")

		return
	}

	slog.InfoContext(ctx, "Joined user to the guild", "user_id", user.ID)
}

func handleUserRemove(
	ctx context.Context,
	s *discordgo.Session,
	guildID, data string,
	cfg *models.Config,
) {
	var user UserData

	err := json.Unmarshal([]byte(data), &user)
	if err != nil {
		slog.ErrorContext(ctx, "Error unmarshaling JSON data for queue", "error", err)
		telemetry.RecordError(ctx, err, "unmarshal removed user failed")

		return
	}

	trace.SpanFromContext(ctx).SetAttributes(attribute.String("discord_id", user.ID))

	if strings.TrimSpace(user.ID) == "" {
		slog.InfoContext(ctx, "Skipping remove_discord_user due to no Discord ID")

		return
	}

	member, err := helpers.GuildMember(s, guildID, user.ID)
	if err != nil {
		// User is not in guild.
		slog.InfoContext(ctx, "Skipping remove 'sync' role: Not in guild", "user_id", user.ID)

		return
	}

	syncRole := findSyncRole(cfg)

	if syncRole != "" {
		err = helpers.GuildMemberRoleRemove(
			s,
			guildID,
			user.ID,
			syncRole,
		)
		if err != nil {
			slog.ErrorContext(ctx, "Error removing 'sync' role",
				"member", strings.ReplaceAll(helpers.GetMemberName(member), "\n", ""),
				"error", err,
			)
			telemetry.RecordError(ctx, err, "remove sync role failed")
		}
	}
}

func findSyncRole(cfg *models.Config) string {
	for _, role := range cfg.GetManagedRoles() {
		if role.LookupKey == "sync" {
			return role.RoleID
		}
	}

	return ""
}
