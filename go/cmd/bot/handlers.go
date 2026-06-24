package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/datalix"
	"datalixbot/internal/render"
)

// bg returns a background context with the standard API timeout.
func bg() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}

func (a *app) cmdPing(s *discordgo.Session, i *discordgo.InteractionCreate) {
	replyEmbed(s, i, infoEmbed(fmt.Sprintf("Latenz: **%dms**", s.HeartbeatLatency().Milliseconds())))
}

// actionVerb maps a command name to the API action and the success message.
var actionVerb = map[string]struct{ api, done string }{
	"start":     {"start", "Server gestartet"},
	"stop":      {"stop", "Server gestoppt"},
	"shutdown":  {"shutdown", "Server heruntergefahren"},
	"reboot":    {"restart", "Server rebootet"},
	"forcestop": {"forcestop", "Server hart gestoppt"},
}

func (a *app) cmdAction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	data := i.ApplicationCommandData()
	v := actionVerb[data.Name]
	deferReply(s, i)

	ctx, cancel := bg()
	defer cancel()
	svc, err := a.resolveService(ctx, commandOptions(data))
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	resp, err := a.client.Action(ctx, svc.ID, a.apiToken, v.api)
	if err != nil {
		editEmbed(s, i, errEmbed(fmt.Sprintf("`%s` (%s): %s", v.api, a.label(svc), cleanError(err))))
		return
	}
	body := fmt.Sprintf("**%s** — %s", v.done, a.label(svc))
	if m := apiMessage(resp); m != "" {
		body += "\n> " + m
	}
	editEmbed(s, i, okEmbed(body))
}

func (a *app) cmdStatus(s *discordgo.Session, i *discordgo.InteractionCreate) {
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	svc, err := a.resolveService(ctx, commandOptions(i.ApplicationCommandData()))
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	detail, err := a.detail(ctx, svc.ID)
	if err != nil {
		editEmbed(s, i, errEmbed("Status: "+cleanError(err)))
		return
	}
	live, _ := a.client.LiveData(ctx, svc.ID, a.apiToken) // best-effort
	embed := render.Status(a.label(svc), svc.ID, detail, live, -1)
	// Owner gets one-click power buttons on real servers (hardware flag). We
	// deliberately don't gate on an "actionbuttons" flag — it isn't part of the
	// documented display schema and can be absent on services that do support power.
	if a.isOwner(i) && (!detail.Display.Known() || detail.Display.Hardware.Bool()) {
		editEmbedButtons(s, i, embed, statusButtons(svc.ID))
		return
	}
	editEmbed(s, i, embed)
}

func (a *app) cmdIP(s *discordgo.Session, i *discordgo.InteractionCreate) {
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	svc, err := a.resolveService(ctx, commandOptions(i.ApplicationCommandData()))
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	if ok, msg := a.capabilityCheck(ctx, svc.ID, "ip"); !ok {
		editEmbed(s, i, warnEmbed(msg))
		return
	}
	ip, err := a.client.ServiceIP(ctx, svc.ID, a.apiToken)
	if err != nil {
		editEmbed(s, i, errEmbed("IPs: "+cleanError(err)))
		return
	}
	if len(ip.IPv4) == 0 && len(ip.IPv6) == 0 && len(ip.IPv6List) == 0 {
		editEmbed(s, i, infoEmbed("Keine IP-Adressen gefunden."))
		return
	}
	rdnsOrDash := func(r string) string {
		if strings.TrimSpace(r) == "" {
			return "—"
		}
		return r
	}
	var fields []*discordgo.MessageEmbedField
	if len(ip.IPv4) > 0 {
		var b strings.Builder
		for _, e := range ip.IPv4 {
			fmt.Fprintf(&b, "`%s` · rDNS: `%s`\n", e.IP, rdnsOrDash(e.RDNS))
		}
		fields = append(fields, &discordgo.MessageEmbedField{Name: "IPv4", Value: strings.TrimSpace(b.String())})
	}
	if len(ip.IPv6List) > 0 {
		var b strings.Builder
		for _, e := range ip.IPv6List {
			fmt.Fprintf(&b, "`%s` · rDNS: `%s`\n", e.IP, rdnsOrDash(e.RDNS))
		}
		fields = append(fields, &discordgo.MessageEmbedField{Name: "IPv6-Adressen", Value: strings.TrimSpace(b.String())})
	}
	if len(ip.IPv6) > 0 {
		var b strings.Builder
		for _, e := range ip.IPv6 {
			fmt.Fprintf(&b, "`%s`", e.FirstIP)
			if e.Subnet != "" {
				fmt.Fprintf(&b, " _(Subnetz %s)_", e.Subnet)
			}
			b.WriteString("\n")
		}
		fields = append(fields, &discordgo.MessageEmbedField{Name: "IPv6-Subnetz", Value: strings.TrimSpace(b.String())})
	}
	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
		Title:  "🌐 IP-Adressen · " + a.label(svc),
		URL:    render.ServiceURL(svc.ID),
		Color:  render.ColBlue,
		Fields: fields,
	}))
}

func (a *app) cmdDDoS(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	svc, err := a.resolveService(ctx, commandOptions(i.ApplicationCommandData()))
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	incidents, err := a.client.Incidents(ctx, svc.ID, a.apiToken)
	if err != nil {
		editEmbed(s, i, errEmbed("DDoS-Daten: "+cleanError(err)))
		return
	}
	if len(incidents) == 0 {
		editEmbed(s, i, infoEmbed("Aktuell liegen keine DDoS-Angriffsdaten vor."))
		return
	}

	sorted := make([]datalix.Incident, len(incidents))
	copy(sorted, incidents)
	sort.Slice(sorted, func(x, y int) bool { return sorted[x].Mbps > sorted[y].Mbps })

	f := func(name string, in datalix.Incident) *discordgo.MessageEmbedField {
		return &discordgo.MessageEmbedField{
			Name: name,
			Value: fmt.Sprintf("IP: %s\nMBps: %.2f / GBps: %.2f\nPPS: %.0f\nMethode: %s",
				in.IP, in.Mbps.Float(), in.Mbps.Float()/1024, in.Pps.Float(), in.Method),
		}
	}
	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
		Title: "🛡️ DDoS Logs · " + a.label(svc),
		Color: render.ColDDoS,
		Fields: []*discordgo.MessageEmbedField{
			f("💥 Größter Angriff", sorted[0]),
			f("🕑 Letzter Angriff", incidents[len(incidents)-1]),
			f("🐝 Kleinster Angriff", sorted[len(sorted)-1]),
		},
	}))
}

func (a *app) cmdLive(s *discordgo.Session, i *discordgo.InteractionCreate) {
	deferReply(s, i)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc, err := a.resolveService(ctx, commandOptions(i.ApplicationCommandData()))
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	totalMB := 0
	if detail, derr := a.detail(ctx, svc.ID); derr == nil {
		totalMB = detail.Product.Memory
	}
	prev, err := a.client.LiveData(ctx, svc.ID, a.apiToken)
	if err != nil {
		editEmbed(s, i, errEmbed("Live-Daten: "+cleanError(err)))
		return
	}
	samples := []float64{prev.CPU.Float() * 100}
	show := func(ld *datalix.LiveData, inRate, outRate float64, netKnown, live bool) {
		e := liveEmbed(a.label(svc), ld, totalMB, inRate, outRate, netKnown, live)
		e.Image = &discordgo.MessageEmbedImage{URL: "attachment://live.png"}
		editEmbedFile(s, i, e, cpuChart(samples))
	}
	show(prev, 0, 0, false, true)

	const refreshes = 12
	const interval = 4 * time.Second
	for n := 1; n <= refreshes; n++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		cur, err := a.client.LiveData(ctx, svc.ID, a.apiToken)
		if err != nil {
			continue
		}
		samples = append(samples, cur.CPU.Float()*100)
		if len(samples) > 40 {
			samples = samples[len(samples)-40:]
		}
		inRate := byteRate(prev.NetIn, cur.NetIn, interval.Seconds())
		outRate := byteRate(prev.NetOut, cur.NetOut, interval.Seconds())
		show(cur, inRate, outRate, true, n < refreshes)
		prev = cur
	}
}

// liveEmbed builds the /live stats embed.
func liveEmbed(name string, ld *datalix.LiveData, totalMB int, inRate, outRate float64, netKnown, live bool) *discordgo.MessageEmbed {
	usedMB := float64(ld.Memory) / (1024 * 1024)
	ram := fmt.Sprintf("%.0f MB", usedMB)
	if totalMB > 0 {
		ram = fmt.Sprintf("%.0f / %d MB (%.0f %%)", usedMB, totalMB, usedMB/float64(totalMB)*100)
	}
	net := "messe…"
	if netKnown {
		net = fmt.Sprintf("↓ %s/s\n↑ %s/s", humanBytes(inRate), humanBytes(outRate))
	}
	footer := "letzte Aktualisierung"
	if live {
		footer = "🔄 aktualisiert sich live…"
	}
	return render.Brand(&discordgo.MessageEmbed{
		Title: "📈 Live · " + name,
		Color: render.ColGreen,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "🔥 CPU", Value: fmt.Sprintf("%.1f %%", ld.CPU.Float()*100), Inline: true},
			{Name: "🧠 RAM", Value: ram, Inline: true},
			{Name: "🌐 Netz", Value: net, Inline: true},
		},
		Footer: &discordgo.MessageEmbedFooter{Text: footer},
	})
}

func (a *app) cmdTraffic(s *discordgo.Session, i *discordgo.InteractionCreate) {
	// Defer first: the API calls below can exceed Discord's 3 s ack window. The
	// chart still attaches via editEmbedFile (declares the attachments array),
	// the same path /live uses.
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	svc, err := a.resolveService(ctx, commandOptions(i.ApplicationCommandData()))
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	tr, err := a.client.Traffic(ctx, svc.ID, a.apiToken)
	if err != nil {
		editEmbed(s, i, errEmbed("Traffic: "+cleanError(err)))
		return
	}
	var inGB, outGB float64
	for _, p := range tr.History.Last30Days {
		inGB += p.In.Float() / 1024
		outGB += p.Out.Float() / 1024
	}
	pct := tr.Percentage.Float()
	usage := fmt.Sprintf("**%.2f GB** / %.0f TB\n%s %.2f %%", tr.Current.Float(), tr.Max.Float(), progressBar(pct), pct)
	embed := render.Brand(&discordgo.MessageEmbed{
		Title: "📊 Traffic · " + a.label(svc),
		URL:   render.ServiceURL(svc.ID),
		Color: render.ColBlue,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Verbrauch (Monat)", Value: usage},
			{Name: "↓ Eingehend", Value: fmt.Sprintf("%.2f GB", inGB), Inline: true},
			{Name: "↑ Ausgehend", Value: fmt.Sprintf("%.2f GB", outGB), Inline: true},
		},
	})
	if file := trafficChartFile(tr.History.Last30Days); file != nil {
		embed.Image = &discordgo.MessageEmbedImage{URL: "attachment://traffic.png"}
		editEmbedFile(s, i, embed, file)
		return
	}
	editEmbed(s, i, embed)
}

func (a *app) cmdServices(s *discordgo.Session, i *discordgo.InteractionCreate) {
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	list, err := a.services(ctx)
	if err != nil {
		editEmbed(s, i, errEmbed("Services: "+cleanError(err)))
		return
	}
	if len(list) == 0 {
		editEmbed(s, i, infoEmbed("Keine Services gefunden."))
		return
	}
	var b strings.Builder
	for _, sv := range list {
		_, _ = a.detail(ctx, sv.ID) // best-effort: populate hostname cache
		typ := sv.ProductDisplay
		if typ == "" {
			typ = "?"
		}
		fmt.Fprintf(&b, "• **%s** — `%s` _(%s)_\n", a.label(sv), sv.ID, typ)
	}
	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
		Title:  fmt.Sprintf("🗄️ Services (%d)", len(list)),
		Color:  render.ColBlue,
		Fields: []*discordgo.MessageEmbedField{{Name: "Erreichbar", Value: truncate(b.String(), 1024)}},
	}))
}

func (a *app) cmdRDNS(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	opts := commandOptions(i.ApplicationCommandData())
	svc, err := a.resolveService(ctx, opts)
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	if ok, msg := a.capabilityCheck(ctx, svc.ID, "ip"); !ok {
		editEmbed(s, i, warnEmbed(msg))
		return
	}
	ip := optString(opts, "ip")
	host := optString(opts, "hostname")
	if err := a.client.SetRDNS(ctx, svc.ID, a.apiToken, ip, host); err != nil {
		if apiErr, ok := errors.AsType[*datalix.APIError](err); ok && (apiErr.Status == 404 || apiErr.Status == 406) {
			editEmbed(s, i, warnEmbed(fmt.Sprintf("Für `%s` kann kein rDNS gesetzt werden.\n**IPv4**-rDNS funktioniert; **IPv6**-rDNS unterstützt die Datalix-API leider nicht — das geht aktuell nur im Panel.", ip)))
			return
		}
		editEmbed(s, i, errEmbed("rDNS: "+cleanError(err)))
		return
	}
	editEmbed(s, i, okEmbed(fmt.Sprintf("rDNS für `%s` → `%s` gesetzt (%s).", ip, host, a.label(svc))))
}

// cmdHostname sets (or, with reset:true, restores the default) system hostname.
func (a *app) cmdHostname(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	opts := commandOptions(i.ApplicationCommandData())
	svc, err := a.resolveService(ctx, opts)
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	hostname := strings.TrimSpace(optString(opts, "hostname"))
	reset := optBool(opts, "reset")
	if !reset && hostname == "" {
		editEmbed(s, i, warnEmbed("Bitte einen `hostname` angeben oder `reset:true` setzen."))
		return
	}
	if err := a.client.SetHostname(ctx, svc.ID, a.apiToken, hostname, reset); err != nil {
		editEmbed(s, i, errEmbed("Hostname: "+cleanError(err)))
		return
	}
	a.invalidateDetail(svc.ID) // the detail caches the hostname
	if reset {
		editEmbed(s, i, okEmbed(fmt.Sprintf("Hostname von `%s` auf den Standard zurückgesetzt.", a.label(svc))))
		return
	}
	editEmbed(s, i, okEmbed(fmt.Sprintf("Hostname von `%s` auf `%s` gesetzt.", a.label(svc), hostname)))
}

// cmdRename changes a service's friendly panel name.
func (a *app) cmdRename(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	opts := commandOptions(i.ApplicationCommandData())
	svc, err := a.resolveService(ctx, opts)
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}
	name := strings.TrimSpace(optString(opts, "name"))
	if name == "" {
		editEmbed(s, i, warnEmbed("Bitte einen `name` angeben."))
		return
	}
	if err := a.client.SetName(ctx, svc.ID, a.apiToken, name); err != nil {
		editEmbed(s, i, errEmbed("Umbenennen: "+cleanError(err)))
		return
	}
	a.invalidateList() // so the new name shows in /services and autocomplete
	editEmbed(s, i, okEmbed(fmt.Sprintf("Service umbenannt zu **%s**.", name)))
}

// --- small helpers ---

// byteRate returns (b-a)/seconds, clamped to >= 0 (counters can reset).
func byteRate(a, b int64, seconds float64) float64 {
	d := float64(b - a)
	if d < 0 || seconds <= 0 {
		return 0
	}
	return d / seconds
}

// humanBytes formats a byte count with a binary unit (KB/MB/GB).
func humanBytes(n float64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", n/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", n/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", n/(1<<10))
	default:
		return fmt.Sprintf("%.0f B", n)
	}
}

// progressBar renders a 10-cell bar for a 0–100 percentage.
func progressBar(pct float64) string {
	const n = 10
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := int(pct/100*n + 0.5)
	return "`[" + strings.Repeat("█", filled) + strings.Repeat("░", n-filled) + "]`"
}

func orPlaceholder(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// truncate shortens s to at most max characters (rune-safe).
func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}

// apiMessage extracts a human-readable message from an API response body,
// returning "" for empty or trivial bodies so we never dump raw JSON at users.
func apiMessage(body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal([]byte(body), &obj) == nil {
		for _, k := range []string{"error", "message", "msg", "reason"} {
			if v, ok := obj[k]; ok {
				if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
					return str
				}
			}
		}
		return ""
	}
	switch strings.ToLower(body) {
	case "ok", "true", "[]", "{}", "null", `"ok"`:
		return ""
	}
	if len(body) <= 140 {
		return body
	}
	return ""
}

// cleanError turns a verbose datalix.APIError into a short user message
// (HTTP code + API message), hiding the URL and request id.
func cleanError(err error) string {
	if apiErr, ok := errors.AsType[*datalix.APIError](err); ok {
		if m := apiMessage(apiErr.Body); m != "" {
			return fmt.Sprintf("HTTP %d – %s", apiErr.Status, m)
		}
		return fmt.Sprintf("HTTP %d", apiErr.Status)
	}
	return err.Error()
}

// extractPassword digs a freshly generated password out of the (undocumented)
// /resetpassword response. The shape isn't in the spec, so we probe the common
// key names at the top level and under a "data" envelope. Returns "" if none.
func extractPassword(raw json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	return findPassword(m)
}

func findPassword(m map[string]any) string {
	for _, k := range []string{"password", "newpassword", "new_password", "rootpassword", "root_password", "passwort", "pass"} {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	if d, ok := m["data"].(map[string]any); ok {
		return findPassword(d)
	}
	return ""
}

// maskEmail hides the local part like the original script (abc###@host).
func maskEmail(email string) string {
	at := strings.IndexByte(email, '@')
	if at <= 0 {
		return orPlaceholder(email, "—")
	}
	local := email[:at]
	if len(local) > 3 {
		local = local[:3]
	}
	return local + "###" + email[at:]
}
