// Package config loads the shared TOML configuration for the bot and monitor.
package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the top-level configuration, read from a TOML file (default
// config.toml, override with the -config flag or DATALIX_CONFIG env var).
type Config struct {
	Log     LogConfig     `toml:"log"`
	Bot     BotConfig     `toml:"bot"`
	Monitor MonitorConfig `toml:"monitor"`
}

// LogConfig controls logging for both programs.
type LogConfig struct {
	Level string `toml:"level"` // debug | info | warn | error (default info)
	File  string `toml:"file"`  // optional log file; "" = stderr
}

// BotConfig configures the Discord control bot. The bot discovers the services
// it can control live from the API using APIToken (a Datalix account token) —
// no manual service list.
type BotConfig struct {
	Token    string `toml:"token"`     // Discord bot token
	OwnerID  string `toml:"owner_id"`  // user allowed to run actions
	GuildID  string `toml:"guild_id"`  // guild for slash commands ("" = global)
	APIToken string `toml:"api_token"` // Datalix account token (lists & controls all its services)
}

// MonitorConfig configures the status/DDoS monitoring daemon. The monitor
// discovers the services to watch live from the API using Bot.APIToken (same as
// the bot) and posts to the channels below via the bot identity (Bot.Token).
type MonitorConfig struct {
	PollIntervalSeconds int    `toml:"poll_interval_seconds"`
	StateFile           string `toml:"state_file"`             // persisted last-state (default monitor-state.json)
	Channel             string `toml:"channel"`                // channel ID for status changes (all services)
	AlertsChannel       string `toml:"alerts_channel"`         // channel ID for DDoS/threshold alerts ("" = reuse channel)
	AlertDaysLeft       int    `toml:"alert_days_left"`        // warn when days left <= N (0 = off)
	AlertOnTrafficLimit bool   `toml:"alert_on_traffic_limit"` // warn when traffic limit reached
	AlertOnLocked       bool   `toml:"alert_on_locked"`        // warn when service locked
	StableThreshold     int    `toml:"stable_threshold"`       // F13 debounce: consecutive equal polls before announcing (default 1)

	// One-shot status alerts. Pointers so an omitted key defaults to on (these
	// were added later; absence shouldn't silently disable them). Set = false to mute.
	AlertOnRescue      *bool `toml:"alert_on_rescue"`      // warn when a service enters rescue (default on)
	AlertOnPortBlock   *bool `toml:"alert_on_portblock"`   // warn when a service's ports get blocked (default on)
	AlertOnMaintenance *bool `toml:"alert_on_maintenance"` // warn when maintenance is planned (default on)
}

// RescueAlert / PortBlockAlert / MaintenanceAlert report whether each one-shot
// alert is enabled (an omitted config key defaults to on).
func (m MonitorConfig) RescueAlert() bool    { return m.AlertOnRescue == nil || *m.AlertOnRescue }
func (m MonitorConfig) PortBlockAlert() bool { return m.AlertOnPortBlock == nil || *m.AlertOnPortBlock }
func (m MonitorConfig) MaintenanceAlert() bool {
	return m.AlertOnMaintenance == nil || *m.AlertOnMaintenance
}

// Load reads and validates the configuration file at path.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config %q: %w", path, err)
	}
	var c Config
	md, err := toml.Decode(string(b), &c)
	if err != nil {
		return nil, fmt.Errorf("parsing config %q: %w", path, err)
	}
	// Reject unknown keys to catch typos (mirrors the old strict JSON loader).
	if undec := md.Undecoded(); len(undec) > 0 {
		keys := make([]string, len(undec))
		for i, k := range undec {
			keys[i] = k.String()
		}
		return nil, fmt.Errorf("config %q: unknown keys: %s", path, strings.Join(keys, ", "))
	}

	if c.Monitor.PollIntervalSeconds <= 0 {
		c.Monitor.PollIntervalSeconds = 24
	}
	if c.Monitor.StateFile == "" {
		c.Monitor.StateFile = "monitor-state.json"
	}
	if c.Monitor.StableThreshold <= 0 {
		c.Monitor.StableThreshold = 1
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	return &c, nil
}

// AlertChannelID returns the alert channel, falling back to the status one.
func (m MonitorConfig) AlertChannelID() string {
	if m.AlertsChannel != "" {
		return m.AlertsChannel
	}
	return m.Channel
}
