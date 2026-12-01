package tasks

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/bwmarrin/discordgo"
	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/cache"
	"github.com/vzauartcc/dbot/internal/config"
	helpers "github.com/vzauartcc/dbot/internal/utilities"
)

func (m *Manager) AutoGiveRoles(ctx context.Context) {
	if !cache.IsSessionReady() {
		slog.InfoContext(ctx, "[AutoRoles] Skipping AutoGiveRoles: session not ready")

		return
	}

	guildID, err := config.GetGuildID()
	if err != nil {
		slog.ErrorContext(ctx, "[AutoRoles] Failed to get guild ID", "error", err)

		return
	}

	cfg, ok := models.GetConfig(guildID)
	if !ok {
		slog.InfoContext(ctx, "[AutoRoles] Skipping AutoGiveRoles due to no config")

		return
	}

	var syncRole string

	for _, role := range cfg.ManagedRoles {
		if role.LookupKey == "sync" {
			syncRole = role.RoleID

			break
		}
	}

	users, err := zauapi.GetClient().GetUsers(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "[AutoRoles] Error getting linked accounts for AutoGiveRoles task", "error", err)

		return
	}

	userIDs := make([]string, len(users))
	for i, user := range users {
		userIDs[i] = user.DiscordID
	}

	members := m.FetchGuildMembers(ctx, guildID)

	membersByID := make(map[string]*discordgo.Member)
	toRemove := make([]*discordgo.Member, 0)

	for _, member := range members {
		membersByID[member.User.ID] = member

		if syncRole != "" && !slices.Contains(userIDs, member.User.ID) &&
			slices.Contains(member.Roles, syncRole) {
			toRemove = append(toRemove, member)
		}
	}

	for _, user := range users {
		member, ok := membersByID[user.DiscordID]
		if !ok {
			continue
		}

		rolesToAdd := helpers.RolesToAdd(cfg, user)

		errs := helpers.ExchangeRoles(ctx, m.Session, member, cfg, rolesToAdd, "Scheduled Role Sync")
		for _, err := range errs {
			if !errors.Is(err, helpers.ErrNoChanges) {
				slog.ErrorContext(ctx, "[AutoRoles] Error syncing roles",
					"member", helpers.GetMemberName(member),
					"error", err,
				)
			}
		}

		err = helpers.SetNickname(ctx, m.Session, member, user)
		if err != nil && !strings.Contains(err.Error(), "HTTP 403 Forbidden") {
			slog.ErrorContext(ctx, "[AutoRoles] Error setting nickname",
				"member", helpers.GetMemberName(member),
				"error", err,
			)
		}
	}

	for _, toRemove := range toRemove {
		err := helpers.GuildMemberRoleRemove(
			m.Session,
			toRemove.GuildID,
			toRemove.User.ID,
			syncRole,
		)
		if err != nil {
			slog.ErrorContext(ctx, "[AutoRoles] Error removing sync role",
				"member", helpers.GetMemberName(toRemove),
				"error", err,
			)
		}
	}
}

func (m *Manager) FetchGuildMembers(ctx context.Context, guildID string) []*discordgo.Member {
	var members []*discordgo.Member

	stop := make(chan struct{})
	nonce := "fetch-members-" + guildID

	removeHandler := m.Session.AddHandler(
		func(_ *discordgo.Session, chunk *discordgo.GuildMembersChunk) {
			if chunk.Nonce != nonce {
				return
			}

			members = append(members, chunk.Members...)

			if chunk.ChunkIndex+1 == chunk.ChunkCount {
				close(stop)
			}
		},
	)

	defer removeHandler()

	err := helpers.RequestGuildMembers(m.Session, guildID, "", 0, nonce, false)
	if err != nil {
		slog.ErrorContext(ctx, "[AutoRoles] Error fetching members", "error", err)

		return nil
	}

	<-stop

	return members
}
