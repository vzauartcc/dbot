package tasks

import (
	"context"
	"log/slog"

	zauapi "github.com/vzauartcc/dbot/internal/api"
	"github.com/vzauartcc/dbot/internal/api/models"
)

func (m *Manager) FetchBotConfigs(ctx context.Context) {
	slog.InfoContext(ctx, "Fetching all configs...")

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
