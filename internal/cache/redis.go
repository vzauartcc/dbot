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

func ConnectRedis(ctx context.Context) error {
	cfg, err := config.ParseConfig()
	if err != nil {
		return err
	}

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

func StartRedisQueue(s *discordgo.Session) {
	ctx := context.Background()
	if instance != nil && instance.ctx != nil {
		ctx = instance.ctx
	}

	cfg, err := config.ParseConfig()
	if err != nil {
		slog.ErrorContext(ctx, "Failed to parse config for Redis queue", "error", err)

		return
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
			time.Sleep(5 * time.Second)

			continue
		}

		result, err := instance.client.BRPop(ctx, 0, "dbot:new_discord_user", "dbot:remove_discord_user", "dbot:update_user", "dbot:config_update", "dbot:student_assignment").
			Result()
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				slog.InfoContext(ctx, "Redis queue stopped, context closed")

				return
			}

			slog.ErrorContext(ctx, "Error during Redis queue", "error", err)

			continue
		}

		queueName := result[0]

		// Start a span for each queue message
		ctx, span := telemetry.Tracer().Start(context.Background(), "redis.queue."+queueName,
			trace.WithAttributes(
				attribute.String("queue.name", queueName),
				attribute.String("queue.payload", result[1]),
			),
		)

		if queueName == "dbot:config_update" {
			handleConfigUpdate(ctx)
			span.End()

			continue
		}

		cfg, ok := models.GetConfig(guildID)
		if !ok {
			slog.InfoContext(ctx, "Skipping due to missing config", "queue", queueName)
			span.End()

			continue
		}

		switch queueName {
		case "dbot:student_assignment":
			handleStudentAssignment(ctx, s, result[1], cfg)
		case "dbot:update_user":
			handleUserUpdate(ctx, s, guildID, result[1], cfg)
		case "dbot:new_discord_user":
			handleUserAdd(ctx, s, guildID, result[1], cfg)
		case "dbot:remove_discord_user":
			handleUserRemove(ctx, s, guildID, result[1], cfg)
		default:
			slog.WarnContext(ctx, "Unknown queue event", "queue", queueName)
		}

		span.End()
	}
}

func handleConfigUpdate(ctx context.Context) {
	slog.InfoContext(ctx, "Received config update event, reloading...")

	cfgs, err := zauapi.GetClient().GetConfigs(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting bot configurations", "error", err)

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

		return
	}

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

		return
	}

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

		return
	}

	rolesToGive := helpers.RolesToAdd(cfg, user)

	errs := helpers.ExchangeRoles(ctx, s, member, cfg, rolesToGive, "Redis Role Sync")
	if len(errs) != 0 {
		slog.ErrorContext(ctx, "Error processing Redis Role Sync",
			"discord_id", user.DiscordID,
			"errors", errs,
		)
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

		return
	}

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

		return
	}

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
