// Command monitor discovers all services of a Datalix account and posts status
// changes, new DDoS incidents and threshold alerts to a Discord channel via the
// bot identity. Go rewrite of datalixhtolinerecode.py / datalixhotlinbe.py.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/applog"
	"datalixbot/internal/config"
	"datalixbot/internal/datalix"
	"datalixbot/internal/render"
	"datalixbot/internal/state"
)

// pendingStatus is the in-memory debounce state for one service.
type pendingStatus struct {
	state string
	count int
}

type monitor struct {
	client   *datalix.Client
	discord  *discordgo.Session
	store    *state.Store
	log      *slog.Logger
	cfg      config.MonitorConfig
	apiToken string
	pending  map[string]*pendingStatus // keyed by service id
}

func main() {
	cfgPath := flag.String("config", configPath(), "path to config.toml")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logger, closeLog, err := applog.Setup(cfg.Log)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer closeLog()

	if cfg.Bot.APIToken == "" {
		logger.Error("bot.api_token is empty (the monitor discovers services from the API via it)")
		os.Exit(1)
	}
	if cfg.Bot.Token == "" {
		logger.Error("bot.token is empty (the monitor posts to channels via the bot identity)")
		os.Exit(1)
	}
	if cfg.Monitor.Channel == "" {
		logger.Error("monitor.channel is empty (where status changes should be posted)")
		os.Exit(1)
	}

	// REST-only Discord session — no gateway connection (no Open()).
	discord, err := discordgo.New("Bot " + cfg.Bot.Token)
	if err != nil {
		logger.Error("creating discord session", "err", err)
		os.Exit(1)
	}

	store, err := state.Load(cfg.Monitor.StateFile)
	if err != nil {
		logger.Error("loading state", "file", cfg.Monitor.StateFile, "err", err)
		os.Exit(1)
	}

	client := datalix.New()
	client.Logger = logger

	m := &monitor{
		client:   client,
		discord:  discord,
		store:    store,
		log:      logger,
		cfg:      cfg.Monitor,
		apiToken: cfg.Bot.APIToken,
		pending:  map[string]*pendingStatus{},
	}
	interval := time.Duration(cfg.Monitor.PollIntervalSeconds) * time.Second

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("monitor started", "interval", interval.String(), "channel", cfg.Monitor.Channel, "state_file", cfg.Monitor.StateFile)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		m.runOnce(ctx)
		if err := store.Save(); err != nil && ctx.Err() == nil {
			logger.Warn("saving state", "err", err)
		}
		select {
		case <-ctx.Done():
			logger.Info("monitor shutting down")
			return
		case <-ticker.C:
		}
	}
}

// runOnce discovers the account's services and polls each one.
func (m *monitor) runOnce(ctx context.Context) {
	services, err := m.client.ServiceList(ctx, m.apiToken)
	if err != nil {
		m.log.Warn("service discovery failed", "err", err)
		return
	}
	for _, svc := range services {
		if ctx.Err() != nil {
			return
		}
		m.pollService(ctx, svc)
	}
}

func (m *monitor) pollService(ctx context.Context, svc datalix.ServiceSummary) {
	start := time.Now()
	detail, err := m.client.ServiceDetail(ctx, svc.ID, m.apiToken)
	apiMillis := time.Since(start).Milliseconds()
	if err != nil {
		if apiErr, ok := errors.AsType[*datalix.APIError](err); ok && apiErr.Status == 403 {
			m.handleDeleted(svc)
			return
		}
		m.log.Warn("status fetch failed", "service", svc.Label(), "err", err)
		return
	}

	name := detail.Product.Hostname
	if name == "" {
		name = svc.Label()
	}
	st := m.store.Get(svc.ID)
	m.checkThresholds(svc.ID, name, detail, st)
	m.checkStatus(svc.ID, name, detail, st, apiMillis)
	m.checkIncidents(ctx, svc.ID, name)
}

// checkStatus posts on a (debounced) status change.
func (m *monitor) checkStatus(id, name string, d *datalix.ServiceDetail, st *state.Service, apiMillis int64) {
	status := d.Product.Status
	if status == "uselast" {
		return
	}

	ps := m.pending[id]
	if ps == nil {
		ps = &pendingStatus{}
		m.pending[id] = ps
	}

	// F13: require StableThreshold consecutive identical polls before announcing.
	if status != st.LastState {
		if status == ps.state {
			ps.count++
		} else {
			ps.state, ps.count = status, 1
		}
		if ps.count < m.cfg.StableThreshold {
			m.log.Debug("status pending", "service", name, "status", status, "count", ps.count, "need", m.cfg.StableThreshold)
			return
		}
	}
	ps.state, ps.count = "", 0
	if status == st.LastState {
		return
	}

	recovered := st.LastState == "stopped" || st.LastState == "shutdown"
	st.LastState = status
	resetEpisodeAlerts(st)

	embed := render.Status(name, id, d, nil, apiMillis)
	if recovered && status == "running" {
		embed.Title = "Server wieder online"
	}
	m.post(m.cfg.Channel, embed, "status", name)
	m.log.Info("status changed", "service", name, "status", status)
}

// checkThresholds emits one-shot alerts for days-left/traffic/locked.
func (m *monitor) checkThresholds(id, name string, d *datalix.ServiceDetail, st *state.Service) {
	if m.cfg.AlertDaysLeft > 0 {
		days := d.Service.DaysLeft.Float()
		if days >= 1 && days <= float64(m.cfg.AlertDaysLeft) {
			if !st.AlertedDays {
				st.AlertedDays = true
				m.alert(id, render.ColOrange, name, "Laufzeit endet bald",
					fmt.Sprintf("Nur noch **%.0f Tage** Laufzeit (Schwelle %d).", days, m.cfg.AlertDaysLeft))
			}
		} else {
			st.AlertedDays = false
		}
	}
	if m.cfg.AlertOnTrafficLimit {
		if d.Product.TrafficLimitReached != 0 {
			if !st.AlertedTraffic {
				st.AlertedTraffic = true
				m.alert(id, render.ColRed, name, "Traffic-Limit erreicht", "Das Traffic-Limit des Service wurde erreicht.")
			}
		} else {
			st.AlertedTraffic = false
		}
	}
	if m.cfg.AlertOnLocked {
		if d.Service.Locked != 0 {
			if !st.AlertedLocked {
				st.AlertedLocked = true
				reason := d.Service.LockReason
				if reason == "" {
					reason = "kein Grund angegeben"
				}
				m.alert(id, render.ColRed, name, "Service gesperrt", "Grund: "+reason)
			}
		} else {
			st.AlertedLocked = false
		}
	}
	if m.cfg.RescueAlert() {
		if d.Product.Rescue.Bool() || d.Product.Status == "rescue" {
			if !st.AlertedRescue {
				st.AlertedRescue = true
				m.alert(id, render.ColOrange, name, "Rescue-Modus aktiv", "Der Server läuft im Rescue-Modus (verlassen mit `/iso unmount`).")
			}
		} else {
			st.AlertedRescue = false
		}
	}
	if m.cfg.PortBlockAlert() {
		if d.Product.PortBlock != 0 {
			if !st.AlertedPortBlock {
				st.AlertedPortBlock = true
				body := "Die Ports dieses Servers sind gesperrt."
				if d.Product.PortUnlockReason != "" {
					body = "Ports gesperrt: " + d.Product.PortUnlockReason
				}
				m.alert(id, render.ColOrange, name, "Ports gesperrt", body)
			}
		} else {
			st.AlertedPortBlock = false
		}
	}
	if m.cfg.MaintenanceAlert() {
		if d.Product.PlannedMaintenance != 0 {
			if !st.AlertedMaintenance {
				st.AlertedMaintenance = true
				m.alert(id, render.ColYellow, name, "Wartung geplant", "Für diesen Server ist eine Wartung geplant.")
			}
		} else {
			st.AlertedMaintenance = false
		}
	}
}

func (m *monitor) alert(id string, color int, name, title, body string) {
	embed := render.Brand(&discordgo.MessageEmbed{
		Title:  title,
		URL:    render.ServiceURL(id),
		Color:  color,
		Fields: []*discordgo.MessageEmbedField{{Name: "Service: " + name, Value: body}},
	})
	m.post(m.cfg.AlertChannelID(), embed, "alert", name)
	m.log.Info("threshold alert", "service", name, "title", title)
}

func (m *monitor) handleDeleted(svc datalix.ServiceSummary) {
	st := m.store.Get(svc.ID)
	if st.LastState == "deletedService" {
		return
	}
	st.LastState = "deletedService"
	info := render.States["deletedService"]
	embed := render.Brand(&discordgo.MessageEmbed{
		Title: "Server Status Update",
		URL:   render.ServiceURL(svc.ID),
		Color: info.Color,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Service", Value: svc.Label()},
			{Name: "Status", Value: info.Desc},
		},
	})
	m.post(m.cfg.Channel, embed, "status", svc.Label())
}

// checkIncidents posts an embed when a new DDoS incident appears.
func (m *monitor) checkIncidents(ctx context.Context, id, name string) {
	incidents, err := m.client.Incidents(ctx, id, m.apiToken)
	if err != nil {
		if apiErr, ok := errors.AsType[*datalix.APIError](err); ok && (apiErr.Status == 403 || apiErr.Status == 429) {
			return
		}
		m.log.Warn("incidents fetch failed", "service", name, "err", err)
		return
	}
	if len(incidents) == 0 {
		return
	}
	latest := incidents[0]
	st := m.store.Get(id)
	if latest.CreatedOn == st.LastIncident {
		return
	}
	st.LastIncident = latest.CreatedOn

	details := strings.Join([]string{
		fmt.Sprintf("**IP Address:** %s", latest.IP),
		fmt.Sprintf("**Mbps:** %.2f", latest.Mbps.Float()),
		fmt.Sprintf("**PPS:** %.0f", latest.Pps.Float()),
		fmt.Sprintf("**Mode:** %s", latest.Mode),
		fmt.Sprintf("**Attack Method:** %s", latest.Method),
		fmt.Sprintf("**Most Occurring Attack Method:** %s", mostCommonMethod(incidents)),
		fmt.Sprintf("**Total Attacks:** %d", len(incidents)),
		fmt.Sprintf("**Created On:** %s", latest.CreatedOn),
	}, "\n")

	embed := render.Brand(&discordgo.MessageEmbed{
		Title:  "DDoS Attack alert",
		URL:    render.ServiceURL(id),
		Color:  render.ColDDoS,
		Fields: []*discordgo.MessageEmbedField{{Name: "Service: " + name, Value: details}},
	})
	m.post(m.cfg.AlertChannelID(), embed, "ddos", name)
	m.log.Info("ddos alert", "service", name, "ip", latest.IP, "method", latest.Method)
}

// post sends an embed to a Discord channel via the bot identity.
func (m *monitor) post(channelID string, embed *discordgo.MessageEmbed, kind, service string) {
	if channelID == "" {
		m.log.Warn("no channel configured", "kind", kind, "service", service)
		return
	}
	embed.Timestamp = time.Now().UTC().Format(time.RFC3339)
	if _, err := m.discord.ChannelMessageSendEmbeds(channelID, []*discordgo.MessageEmbed{embed}); err != nil {
		m.log.Warn("channel post failed", "kind", kind, "service", service, "channel", channelID, "err", err)
	}
}

func resetEpisodeAlerts(st *state.Service) {
	st.AlertedDays = false
	st.AlertedTraffic = false
	st.AlertedLocked = false
	st.AlertedRescue = false
	st.AlertedPortBlock = false
	st.AlertedMaintenance = false
}

func mostCommonMethod(incidents []datalix.Incident) string {
	counts := map[string]int{}
	best, bestN := "", 0
	for _, in := range incidents {
		counts[in.Method]++
		if counts[in.Method] > bestN {
			best, bestN = in.Method, counts[in.Method]
		}
	}
	return best
}

func configPath() string {
	if p := os.Getenv("DATALIX_CONFIG"); p != "" {
		return p
	}
	return "config.toml"
}
