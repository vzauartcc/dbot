package models

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
)

type Config struct {
	GuildID           string            `json:"id"`
	RepostChannels    map[string]string `json:"repostChannels"`
	CleanupChannels   map[string]string `json:"cleanupChannels"`
	IronMicConfig     UpdateableMessage `json:"ironMic"`
	OnlineControllers UpdateableMessage `json:"onlineControllers"`
	ManagedRoles      []ManagedRole     `json:"managedRoles"`
	ReminderChannels  map[string]string `json:"reminderChannels"`
}

type UpdateableMessage struct {
	ChannelID string `json:"channelId"`
	MessageID string `json:"messageId"`
}

type ManagedRole struct {
	LookupKey string `json:"key"`
	RoleID    string `json:"roleId"`
}

// ConfigUpdater is an interface to allow API interaction,
// its functions should match the API.
type ConfigUpdater interface {
	UpdateConfig(ctx context.Context, guildID string, config *Config) (*Config, error)
}

type ConfigUpdate struct {
	IronMicMessageID           string `json:"ironMic"`
	OnlineControllersMessageID string `json:"onlineControllers"`
}

var configs map[string]*Config
var mutex sync.RWMutex

func GetConfig(guildID string) (*Config, bool) {
	mutex.RLock()
	defer mutex.RUnlock()

	if cfg, ok := configs[guildID]; ok {
		return cfg, true
	}

	return nil, false
}

func GetConfigs() []*Config {
	mutex.RLock()
	defer mutex.RUnlock()

	return slices.Collect(maps.Values(configs))
}

func CacheConfig(config Config) {
	mutex.Lock()
	defer mutex.Unlock()

	if configs == nil {
		configs = make(map[string]*Config)
	}

	configs[config.GuildID] = &config
}

func (c *Config) GetGuildID() string {
	return c.GuildID
}

func (c *Config) GetCleanupChannels() map[string]string {
	return c.CleanupChannels
}

func (c *Config) GetRepostChannels() map[string]string {
	return c.RepostChannels
}

func (c *Config) GetReminderChannels() map[string]string {
	return c.ReminderChannels
}

func (c *Config) GetIronMicChannel() string {
	return c.IronMicConfig.ChannelID
}

func (c *Config) GetIronMicMessage() string {
	return c.IronMicConfig.MessageID
}

func (c *Config) SetIronMicMessage(ctx context.Context, messageID string, api ConfigUpdater) {
	mutex.Lock()
	defer mutex.Unlock()

	old := c.IronMicConfig.MessageID
	c.IronMicConfig.MessageID = messageID

	c.updateConfig(ctx, api)

	slog.InfoContext(ctx, "Updated Iron Mic message", "old", old, "new", messageID)
}

func (c *Config) GetManagedRoles() []ManagedRole {
	return c.ManagedRoles
}

func (c *Config) GetOnlineChannel() string {
	return c.OnlineControllers.ChannelID
}

func (c *Config) GetOnlineMessage() string {
	return c.OnlineControllers.MessageID
}

func (c *Config) SetOnlineMessage(ctx context.Context, messageID string, api ConfigUpdater) {
	mutex.Lock()
	defer mutex.Unlock()

	old := c.OnlineControllers.MessageID
	c.OnlineControllers.MessageID = messageID

	c.updateConfig(ctx, api)

	slog.InfoContext(ctx, "Updated Online Controllers message", "old", old, "new", messageID)
}

func (c *Config) updateConfig(ctx context.Context, service ConfigUpdater) {
	_, err := service.UpdateConfig(ctx, c.GuildID, c)
	if err != nil {
		slog.ErrorContext(ctx, "Error updating config", "error", err)

		return
	}

	slog.InfoContext(ctx, "Successfully updated config!")
}
