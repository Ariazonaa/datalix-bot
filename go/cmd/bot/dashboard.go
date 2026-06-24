package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/render"
)

const (
	dashboardFile     = "bot-dashboard.json"
	dashboardInterval = 60 * time.Second
)

// dashState is the persisted reference to the live dashboard message.
type dashState struct {
	ChannelID string `json:"channel_id"`
	MessageID string `json:"message_id"`
}

func (a *app) loadDashboard() {
	b, err := os.ReadFile(dashboardFile)
	if err != nil {
		return
	}
	var d dashState
	if json.Unmarshal(b, &d) == nil {
		a.dashMu.Lock()
		a.dashChannel, a.dashMessage = d.ChannelID, d.MessageID
		a.dashMu.Unlock()
	}
}

func (a *app) setDashboard(channelID, messageID string) {
	a.dashMu.Lock()
	a.dashChannel, a.dashMessage = channelID, messageID
	a.dashMu.Unlock()
	if b, err := json.MarshalIndent(dashState{channelID, messageID}, "", "  "); err == nil {
		_ = os.WriteFile(dashboardFile, b, 0o600)
	}
}

func (a *app) getDashboard() (channelID, messageID string) {
	a.dashMu.Lock()
	defer a.dashMu.Unlock()
	return a.dashChannel, a.dashMessage
}

// cmdDashboard posts (or re-posts) the live status board in the current channel.
func (a *app) cmdDashboard(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	deferReply(s, i)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	embed := a.dashboardEmbed(ctx)
	msg, err := s.ChannelMessageSendEmbeds(i.ChannelID, []*discordgo.MessageEmbed{embed})
	if err != nil {
		editEmbed(s, i, errEmbed("Dashboard konnte nicht gepostet werden: "+err.Error()))
		return
	}
	a.setDashboard(i.ChannelID, msg.ID)
	editEmbed(s, i, okEmbed(fmt.Sprintf("📊 Dashboard erstellt — aktualisiert sich alle %d Sekunden.", int(dashboardInterval.Seconds()))))
}

// dashboardEmbed builds the multi-service status board.
func (a *app) dashboardEmbed(ctx context.Context) *discordgo.MessageEmbed {
	list, err := a.services(ctx)
	if err != nil {
		return errEmbed("Dashboard: " + cleanError(err))
	}
	if len(list) == 0 {
		return infoEmbed("Keine Services gefunden.")
	}
	var b strings.Builder
	online := 0
	for _, sv := range list {
		name := a.label(sv)
		d, derr := a.detail(ctx, sv.ID)
		if derr != nil {
			fmt.Fprintf(&b, "⚪ **%s** — keine Daten\n", name)
			continue
		}
		st := render.State(d.Product.Status)
		if d.Product.Status == "running" {
			online++
		}
		line := fmt.Sprintf("%s **%s** · %s", st.Emoji, name, st.Desc)
		if ld, lerr := a.client.LiveData(ctx, sv.ID, a.apiToken); lerr == nil {
			ramPct := 0.0
			if d.Product.Memory > 0 {
				ramPct = float64(ld.Memory) / (1024 * 1024) / float64(d.Product.Memory) * 100
			}
			line += fmt.Sprintf(" · 🔥 %.0f %% · 🧠 %.0f %%", ld.CPU.Float()*100, ramPct)
		}
		if days := d.Service.DaysLeft.Float(); days >= 1 {
			line += fmt.Sprintf(" · ⏳ %.0f Tage", days)
		}
		fmt.Fprintln(&b, line)
	}
	color := render.ColGreen
	if online < len(list) {
		color = render.ColOrange
	}
	if online == 0 {
		color = render.ColRed
	}
	return render.Brand(&discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🖥️ Datalix Dashboard — %d/%d online", online, len(list)),
		Description: truncate(b.String(), 4096),
		Color:       color,
		Footer:      &discordgo.MessageEmbedFooter{Text: "Zuletzt aktualisiert"},
	})
}

// dashboardLoop keeps the dashboard message current; it stops updating a
// message that no longer exists.
func (a *app) dashboardLoop(ctx context.Context, s *discordgo.Session) {
	ticker := time.NewTicker(dashboardInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		ch, msg := a.getDashboard()
		if ch == "" || msg == "" {
			continue
		}
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		embed := a.dashboardEmbed(c)
		cancel()
		_, err := s.ChannelMessageEditEmbeds(ch, msg, []*discordgo.MessageEmbed{embed})
		if err == nil {
			continue
		}
		if restErr, ok := errors.AsType[*discordgo.RESTError](err); ok && restErr.Response != nil && restErr.Response.StatusCode == 404 {
			a.log.Info("dashboard message gone — stopping updates")
			a.setDashboard("", "")
			_ = os.Remove(dashboardFile)
		} else {
			a.log.Warn("dashboard update failed", "err", err)
		}
	}
}
