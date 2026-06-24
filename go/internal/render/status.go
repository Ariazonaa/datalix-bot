// Package render turns Datalix API payloads into discordgo embeds shared by the
// monitor (posts to channels) and the bot (slash-command replies).
package render

import (
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/datalix"
)

// Discord embed colours.
const (
	ColGreen     = 0x57F287
	ColYellow    = 0xFEE75C
	ColOrange    = 0xE67E22
	ColRed       = 0xED4245
	ColGray      = 0x95A5A6
	ColBlue      = 0x5865F2
	ColLightBlue = 0x3498DB
	ColViolet    = 0x9B59B6
	ColDDoS      = 0xEB459E
)

const (
	avatar     = "https://cdn.discordapp.com/emojis/1176196317781966920.gif?size=96&quality=lossless"
	footerName = "Datalix Bot"
)

// StateInfo describes one service status.
type StateInfo struct {
	Desc  string
	Color int
	Emoji string
}

// States maps the API status string to a human description, colour and emoji.
var States = map[string]StateInfo{
	"running":        {"Online", ColGreen, "🟢"},
	"stopped":        {"Offline", ColRed, "🔴"},
	"stopping":       {"Wird gestoppt", ColOrange, "🟠"},
	"shutdown":       {"Heruntergefahren", ColYellow, "🟠"},
	"starting":       {"Startet…", ColLightBlue, "🟡"},
	"installing":     {"Wird installiert", ColLightBlue, "🔧"},
	"rescue":         {"Rescue-Modus", ColOrange, "🆘"},
	"backupplanned":  {"Backup geplant", ColViolet, "💾"},
	"restorebackup":  {"Backup wird eingespielt", ColViolet, "💾"},
	"createbackup":   {"Backup wird erstellt", ColViolet, "💾"},
	"restoreplanned": {"Wiederherstellung geplant", ColViolet, "💾"},
	"preorder":       {"Vorbestellt", ColBlue, "🔵"},
	"deletedService": {"Endgültig gelöscht", ColRed, "🗑️"},
	"error":          {"Fehler", ColRed, "❌"},
	"unk":            {"Keine Daten", ColGray, "⚪"},
}

// State resolves a status string. An empty status yields "Keine Daten"; any
// status the API sends that we don't recognise is shown as "Unbekannt (<raw>)".
func State(status string) StateInfo {
	if status == "" {
		return States["unk"]
	}
	if info, ok := States[status]; ok {
		return info
	}
	return StateInfo{Desc: fmt.Sprintf("Unbekannt (%s)", status), Color: ColGray, Emoji: "⚪"}
}

// ServiceURL is the control-panel link for a service.
func ServiceURL(id string) string { return "https://datalix.de/cp/service/" + id }

// base applies the elements shared by every embed: the Datalix author line, a
// default footer (with icon) and a timestamp. Existing footer/timestamp values
// are kept, so callers can override them.
func base(e *discordgo.MessageEmbed) *discordgo.MessageEmbed {
	e.Author = &discordgo.MessageEmbedAuthor{Name: "Datalix", IconURL: avatar}
	if e.Footer == nil {
		e.Footer = &discordgo.MessageEmbedFooter{Text: footerName, IconURL: avatar}
	}
	if e.Timestamp == "" {
		e.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	return e
}

// Brand decorates a rich (multi-field) embed: base styling plus a thumbnail.
func Brand(e *discordgo.MessageEmbed) *discordgo.MessageEmbed {
	if e.Thumbnail == nil {
		e.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: avatar}
	}
	return base(e)
}

// field is a shorthand constructor for an embed field.
func field(name, value string, inline bool) *discordgo.MessageEmbedField {
	return &discordgo.MessageEmbedField{Name: name, Value: value, Inline: inline}
}

// Notice builds a compact one-line embed (no thumbnail) for command
// confirmations and errors; the emoji is prepended to the message.
func Notice(emoji, body string, color int) *discordgo.MessageEmbed {
	return base(&discordgo.MessageEmbed{Description: emoji + "  " + body, Color: color})
}

// gb formats a size given in MB as a human GB string.
func gb(mb int) string {
	v := float64(mb) / 1024
	if v == float64(int(v)) {
		return fmt.Sprintf("%d GB", int(v))
	}
	return fmt.Sprintf("%.1f GB", v)
}

// uplink formats a Mbit/s value as the guaranteed Gbit/s tier. The API reports
// e.g. 1250 Mbit/s for a "1 Gbit/s" port (with burst headroom), so we show the
// whole-Gbit floor (1250 -> "1 Gbit/s") rather than 1.25.
func uplink(mbit int) string {
	if mbit >= 1000 {
		return fmt.Sprintf("%d Gbit/s", mbit/1000)
	}
	return fmt.Sprintf("%d Mbit/s", mbit)
}

// capitalize upper-cases the first letter (e.g. "linux" -> "Linux").
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Status builds the status embed for a service. live adds a real-time
// CPU/RAM field when non-nil; apiMillis is the measured API round-trip (pass -1
// to omit it).
func Status(name, serviceID string, d *datalix.ServiceDetail, live *datalix.LiveData, apiMillis int64) *discordgo.MessageEmbed {
	info := State(d.Product.Status)

	fields := []*discordgo.MessageEmbedField{
		field("Status", info.Emoji+" "+info.Desc, true),
	}
	if d.Service.ProductDisplay != "" {
		fields = append(fields, field("Produkt", d.Service.ProductDisplay, true))
	}
	if d.Product.OSType != "" {
		fields = append(fields, field("OS", capitalize(d.Product.OSType), true))
	}
	if d.Product.Cores > 0 {
		fields = append(fields, field("CPU", fmt.Sprintf("%d vCore", d.Product.Cores), true))
	}
	if d.Product.Memory > 0 {
		fields = append(fields, field("RAM", gb(d.Product.Memory), true))
	}
	if d.Product.Disk > 0 {
		fields = append(fields, field("Disk", gb(d.Product.Disk), true))
	}
	if d.Product.Uplink > 0 {
		fields = append(fields, field("Uplink", uplink(d.Product.Uplink), true))
	}
	if d.Product.Location != "" {
		fields = append(fields, field("Standort", d.Product.Location, true))
	}
	if d.Product.Node != "" {
		fields = append(fields, field("Node", d.Product.Node, true))
	}
	if v := d.Service.DaysLeft.Float(); v >= 1 {
		fields = append(fields, field("Restlaufzeit", fmt.Sprintf("%.0f Tage", v), true))
	}
	fields = append(fields, field("Preis", fmt.Sprintf("%.2f €", d.Service.Price.Float()), true))

	if live != nil {
		cpuPct := live.CPU.Float() * 100
		usedMB := float64(live.Memory) / (1024 * 1024)
		memPct := 0.0
		if d.Product.Memory > 0 {
			memPct = usedMB / float64(d.Product.Memory) * 100
		}
		fields = append(fields, field("📊 Live-Auslastung",
			fmt.Sprintf("🔥 CPU: **%.1f %%**\n🧠 RAM: **%.0f MB** / %s (%.0f %%)", cpuPct, usedMB, gb(d.Product.Memory), memPct), false))
	}

	// Consolidated warnings — only shown when something is off.
	var w strings.Builder
	if d.Product.StatusReason != "" {
		fmt.Fprintf(&w, "• Grund: %s\n", d.Product.StatusReason)
	}
	if d.Product.PortBlock != 0 {
		if d.Product.PortUnlockReason != "" {
			fmt.Fprintf(&w, "• 🔒 Ports gesperrt (%s)\n", d.Product.PortUnlockReason)
		} else {
			w.WriteString("• 🔒 Ports gesperrt\n")
		}
	}
	if d.Product.TrafficLimitReached != 0 {
		w.WriteString("• 🚦 Traffic-Limit erreicht\n")
	}
	if d.Service.Locked != 0 {
		if d.Service.LockReason != "" {
			fmt.Fprintf(&w, "• ⛔ Gesperrt: %s\n", d.Service.LockReason)
		} else {
			w.WriteString("• ⛔ Gesperrt\n")
		}
	}
	if d.Product.PlannedMaintenance != 0 {
		w.WriteString("• 🛠️ Wartung geplant\n")
	}
	if d.Product.Rescue.Bool() {
		w.WriteString("• 🆘 Rescue-Modus aktiv\n")
	}
	if w.Len() > 0 {
		fields = append(fields, field("⚠️ Hinweise", strings.TrimRight(w.String(), "\n"), false))
	}

	footer := "ID " + serviceID
	if apiMillis >= 0 {
		footer += fmt.Sprintf(" · API %dms", apiMillis)
	}
	if name == "" {
		name = "Server"
	}

	return Brand(&discordgo.MessageEmbed{
		Title:       "Server Status",
		URL:         ServiceURL(serviceID),
		Description: "## " + info.Emoji + "  " + name,
		Color:       info.Color,
		Fields:      fields,
		Footer:      &discordgo.MessageEmbedFooter{Text: footer, IconURL: avatar},
	})
}
