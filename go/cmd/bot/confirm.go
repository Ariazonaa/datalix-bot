package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/datalix"
	"datalixbot/internal/render"
)

const pendingTTL = 2 * time.Minute

func (a *app) addPending(p pendingAction) string {
	now := time.Now()
	p.expires = now.Add(pendingTTL)
	id := strconv.FormatUint(a.counter.Add(1), 10)
	a.mu.Lock()
	// Sweep abandoned (never-confirmed) entries so the map can't grow forever.
	for k, v := range a.pending {
		if now.After(v.expires) {
			delete(a.pending, k)
		}
	}
	a.pending[id] = p
	a.mu.Unlock()
	return id
}

func (a *app) takePending(id string) (pendingAction, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.pending[id]
	if ok {
		delete(a.pending, id)
	}
	return p, ok
}

// statusButtons builds the one-click power buttons shown under /status.
func statusButtons(serviceID string) []discordgo.MessageComponent {
	btn := func(label, action, emoji string, style discordgo.ButtonStyle) discordgo.Button {
		return discordgo.Button{Label: label, Style: style, CustomID: "act:" + action + ":" + serviceID, Emoji: &discordgo.ComponentEmoji{Name: emoji}}
	}
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			btn("Start", "start", "▶️", discordgo.SuccessButton),
			btn("Stop", "stop", "⏹️", discordgo.DangerButton),
			btn("Neustart", "reboot", "🔄", discordgo.PrimaryButton),
		}},
	}
}

// handleActionButton runs a power action from a /status button ("start:<id>").
func (a *app) handleActionButton(s *discordgo.Session, i *discordgo.InteractionCreate, rest string) {
	actionName, serviceID, _ := strings.Cut(rest, ":")
	v, ok := actionVerb[actionName]
	if !ok {
		replyEmbed(s, i, errEmbed("Unbekannte Aktion."))
		return
	}
	deferReply(s, i) // new ephemeral reply, leaving the /status message intact
	ctx, cancel := bg()
	defer cancel()
	resp, err := a.client.Action(ctx, serviceID, a.apiToken, v.api)
	if err != nil {
		editEmbed(s, i, errEmbed(fmt.Sprintf("`%s`: %s", v.api, cleanError(err))))
		return
	}
	body := fmt.Sprintf("**%s**", v.done)
	if m := apiMessage(resp); m != "" {
		body += "\n> " + m
	}
	editEmbed(s, i, okEmbed(body))
}

// confirmButtons builds the confirm/cancel button row for a pending action.
func confirmButtons(id string) []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Bestätigen", Style: discordgo.DangerButton, CustomID: "do:" + id, Emoji: &discordgo.ComponentEmoji{Name: "✅"}},
			discordgo.Button{Label: "Abbrechen", Style: discordgo.SecondaryButton, CustomID: "cancel:" + id, Emoji: &discordgo.ComponentEmoji{Name: "✖️"}},
		}},
	}
}

func (a *app) cmdReinstall(s *discordgo.Session, i *discordgo.InteractionCreate) {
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
	if ok, msg := a.capabilityCheck(ctx, svc.ID, "hardware"); !ok {
		editEmbed(s, i, warnEmbed(msg))
		return
	}
	os := optString(opts, "os")
	id := a.addPending(pendingAction{kind: "reinstall", serviceID: svc.ID, label: a.label(svc), arg: os, argLabel: os})
	embed := render.Brand(&discordgo.MessageEmbed{
		Title:       "⚠️ Neuinstallation bestätigen",
		Description: fmt.Sprintf("Service **%s** mit OS `%s` neu installieren.\n**Alle Daten gehen verloren.**", a.label(svc), os),
		Color:       render.ColOrange,
	})
	editEmbedButtons(s, i, embed, confirmButtons(id))
}

// cmdRescue asks for confirmation, then boots the server into rescue. The
// endpoint only ENABLES rescue (it 406s when already in rescue); leaving rescue
// is done by ejecting the rescue ISO, so we point the user at /iso unmount.
func (a *app) cmdRescue(s *discordgo.Session, i *discordgo.InteractionCreate) {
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
	if d, err := a.detail(ctx, svc.ID); err == nil && (d.Product.Rescue.Bool() || d.Product.Status == "rescue") {
		editEmbed(s, i, infoEmbed(fmt.Sprintf("**%s** ist bereits im Rescue-Modus.\nZum Verlassen: `/iso unmount` (Rescue bootet eine Rescue-ISO).", a.label(svc))))
		return
	}
	id := a.addPending(pendingAction{kind: "rescue", serviceID: svc.ID, label: a.label(svc)})
	embed := render.Brand(&discordgo.MessageEmbed{
		Title:       "🆘 Rescue-Modus aktivieren",
		Description: fmt.Sprintf("**%s** in den Rescue-Modus booten.\nDer Server wird neu gestartet und bootet eine Rescue-Umgebung.\nVerlassen später mit `/iso unmount`.", a.label(svc)),
		Color:       render.ColOrange,
	})
	editEmbedButtons(s, i, embed, confirmButtons(id))
}

// cmdResetPassword asks for confirmation, then resets the root/admin password.
func (a *app) cmdResetPassword(s *discordgo.Session, i *discordgo.InteractionCreate) {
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
	id := a.addPending(pendingAction{kind: "resetpassword", serviceID: svc.ID, label: a.label(svc)})
	embed := render.Brand(&discordgo.MessageEmbed{
		Title:       "🔑 Passwort zurücksetzen",
		Description: fmt.Sprintf("Das Root-/Admin-Passwort von **%s** wird neu gesetzt.\nBestehende Sitzungen können getrennt werden.", a.label(svc)),
		Color:       render.ColOrange,
	})
	editEmbedButtons(s, i, embed, confirmButtons(id))
}

func (a *app) cmdBackup(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 {
		replyEmbed(s, i, errEmbed("Kein Unterbefehl angegeben."))
		return
	}
	sub := data.Options[0].Name
	opts := data.Options[0].Options

	switch sub {
	case "list":
		deferReply(s, i)
		ctx, cancel := bg()
		defer cancel()
		svc, err := a.resolveService(ctx, opts)
		if err != nil {
			editEmbed(s, i, errEmbed(err.Error()))
			return
		}
		if ok, msg := a.capabilityCheck(ctx, svc.ID, "backup"); !ok {
			editEmbed(s, i, warnEmbed(msg))
			return
		}
		backups, err := a.client.Backups(ctx, svc.ID, a.apiToken)
		if err != nil {
			editEmbed(s, i, errEmbed("Backups: "+cleanError(err)))
			return
		}
		if len(backups) == 0 {
			editEmbed(s, i, infoEmbed("Keine Backups vorhanden."))
			return
		}
		var b strings.Builder
		for _, bk := range backups {
			lock := ""
			if bk.Locked != 0 {
				lock = " 🔒"
			}
			fmt.Fprintf(&b, "• **%s**%s _(%s)_\n", bk.Label(), lock, germanFromString(bk.CreatedOn))
		}
		editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
			Title:  "💾 Backups · " + a.label(svc),
			Color:  render.ColViolet,
			Fields: []*discordgo.MessageEmbedField{{Name: "Verfügbar", Value: truncate(b.String(), 1024)}},
		}))

	case "create":
		if !a.isOwner(i) {
			replyEmbed(s, i, deniedEmbed())
			return
		}
		deferReply(s, i)
		// Backups are created asynchronously and can take a while, so use a
		// generous timeout and report progress by editing the response.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		svc, err := a.resolveService(ctx, opts)
		if err != nil {
			editEmbed(s, i, errEmbed(err.Error()))
			return
		}
		if ok, msg := a.capabilityCheck(ctx, svc.ID, "backup"); !ok {
			editEmbed(s, i, warnEmbed(msg))
			return
		}
		name := optString(opts, "name")
		if err := a.client.CreateBackup(ctx, svc.ID, a.apiToken, name); err != nil {
			editEmbed(s, i, errEmbed("Backup erstellen: "+cleanError(err)))
			return
		}
		editEmbed(s, i, workingEmbed(fmt.Sprintf("Backup `%s` für `%s` wird erstellt…", name, a.label(svc))))
		a.awaitBackup(ctx, s, i, svc, name)

	case "restore", "delete":
		if !a.isOwner(i) {
			replyEmbed(s, i, deniedEmbed())
			return
		}
		deferReply(s, i)
		ctx, cancel := bg()
		defer cancel()
		svc, err := a.resolveService(ctx, opts)
		if err != nil {
			editEmbed(s, i, errEmbed(err.Error()))
			return
		}
		if ok, msg := a.capabilityCheck(ctx, svc.ID, "backup"); !ok {
			editEmbed(s, i, warnEmbed(msg))
			return
		}
		backupID := optString(opts, "name")
		backupLabel := a.backupLabel(ctx, svc.ID, backupID)
		id := a.addPending(pendingAction{kind: sub, serviceID: svc.ID, label: a.label(svc), arg: backupID, argLabel: backupLabel})
		var embed *discordgo.MessageEmbed
		if sub == "restore" {
			embed = render.Brand(&discordgo.MessageEmbed{
				Title:       "⚠️ Backup wiederherstellen",
				Description: fmt.Sprintf("Backup **%s** auf **%s** wiederherstellen.\nAktuelle Daten werden überschrieben.", backupLabel, a.label(svc)),
				Color:       render.ColOrange,
			})
		} else {
			embed = render.Brand(&discordgo.MessageEmbed{
				Title:       "🗑️ Backup löschen",
				Description: fmt.Sprintf("Backup **%s** von **%s** löschen.", backupLabel, a.label(svc)),
				Color:       render.ColRed,
			})
		}
		editEmbedButtons(s, i, embed, confirmButtons(id))

	case "rename", "lock", "unlock", "cancelplanned":
		if !a.isOwner(i) {
			replyEmbed(s, i, deniedEmbed())
			return
		}
		deferReply(s, i)
		ctx, cancel := bg()
		defer cancel()
		svc, err := a.resolveService(ctx, opts)
		if err != nil {
			editEmbed(s, i, errEmbed(err.Error()))
			return
		}
		if ok, msg := a.capabilityCheck(ctx, svc.ID, "backup"); !ok {
			editEmbed(s, i, warnEmbed(msg))
			return
		}
		if sub == "cancelplanned" {
			if err := a.client.CancelPlannedBackup(ctx, svc.ID, a.apiToken); err != nil {
				editEmbed(s, i, errEmbed("Geplantes Backup abbrechen: "+cleanError(err)))
				return
			}
			editEmbed(s, i, okEmbed(fmt.Sprintf("Geplantes Backup für `%s` abgebrochen.", a.label(svc))))
			return
		}
		backupID := optString(opts, "name")
		label := a.backupLabel(ctx, svc.ID, backupID)
		switch sub {
		case "rename":
			newname := strings.TrimSpace(optString(opts, "newname"))
			if newname == "" {
				editEmbed(s, i, warnEmbed("Bitte einen neuen Namen angeben."))
				return
			}
			if err := a.client.RenameBackup(ctx, svc.ID, a.apiToken, backupID, newname); err != nil {
				editEmbed(s, i, errEmbed("Backup umbenennen: "+cleanError(err)))
				return
			}
			editEmbed(s, i, okEmbed(fmt.Sprintf("Backup **%s** → **%s** umbenannt.", label, newname)))
		case "lock":
			if err := a.client.LockBackup(ctx, svc.ID, a.apiToken, backupID); err != nil {
				editEmbed(s, i, errEmbed("Backup sperren: "+cleanError(err)))
				return
			}
			editEmbed(s, i, okEmbed(fmt.Sprintf("Backup **%s** gesperrt 🔒 (vor automatischer Löschung geschützt).", label)))
		case "unlock":
			if err := a.client.UnlockBackup(ctx, svc.ID, a.apiToken, backupID); err != nil {
				editEmbed(s, i, errEmbed("Backup entsperren: "+cleanError(err)))
				return
			}
			editEmbed(s, i, okEmbed(fmt.Sprintf("Backup **%s** entsperrt 🔓.", label)))
		}
	}
}

// backupLabel resolves a backup id to its display label (falls back to the id).
func (a *app) backupLabel(ctx context.Context, serviceID, backupID string) string {
	if list, err := a.client.Backups(ctx, serviceID, a.apiToken); err == nil {
		for _, bk := range list {
			if bk.ID == backupID {
				return bk.Label()
			}
		}
	}
	return backupID
}

// awaitBackup polls the backup list until the freshly-created backup appears
// (or the context expires) and updates the interaction message with the result.
func (a *app) awaitBackup(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, svc datalix.ServiceSummary, name string) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			editEmbed(s, i, workingEmbed(fmt.Sprintf("Backup `%s` für `%s` wurde angestoßen — es erscheint in Kürze in `/backup list`.", name, a.label(svc))))
			return
		case <-ticker.C:
			list, err := a.client.Backups(ctx, svc.ID, a.apiToken)
			if err != nil {
				continue
			}
			for _, bk := range list {
				// The API may store the name under displayname or backupname —
				// match either so we don't always fall through to the timeout text.
				if bk.DisplayName == name || bk.BackupName == name {
					editEmbed(s, i, okEmbed(fmt.Sprintf("Backup `%s` für `%s` erstellt _(%s)_.", name, a.label(svc), germanFromString(bk.CreatedOn))))
					return
				}
			}
		}
	}
}

// handleComponent processes confirm/cancel button clicks.
func (a *app) handleComponent(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	kind, rest, _ := strings.Cut(i.MessageComponentData().CustomID, ":")
	switch kind {
	case "act": // quick power button under /status — "act:start:<serviceID>"
		a.handleActionButton(s, i, rest)
		return
	case "cancel":
		a.takePending(rest)
		updateEmbed(s, i, infoEmbed("Abgebrochen."), nil)
		return
	}
	// kind == "do": execute the confirmed pending action.
	p, ok := a.takePending(rest)
	if !ok || time.Now().After(p.expires) {
		updateEmbed(s, i, warnEmbed("Diese Bestätigung ist abgelaufen."), nil)
		return
	}

	updateEmbed(s, i, workingEmbed("Wird ausgeführt…"), nil)
	// reinstall/restore run asynchronously — give them time and report the live
	// status until the service is back online.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	switch p.kind {
	case "reinstall":
		if err := a.client.Reinstall(ctx, p.serviceID, a.apiToken, p.arg); err != nil {
			editEmbed(s, i, errEmbed(cleanError(err)))
			return
		}
		a.awaitRunning(ctx, s, i, p.serviceID,
			fmt.Sprintf("Neuinstallation von `%s` (OS `%s`) läuft…", p.label, p.argLabel),
			fmt.Sprintf("Neuinstallation von `%s` abgeschlossen.", p.label))
	case "restore":
		if err := a.client.RestoreBackup(ctx, p.serviceID, a.apiToken, p.arg); err != nil {
			editEmbed(s, i, errEmbed(cleanError(err)))
			return
		}
		a.awaitRunning(ctx, s, i, p.serviceID,
			fmt.Sprintf("Backup `%s` wird auf `%s` wiederhergestellt…", p.argLabel, p.label),
			fmt.Sprintf("Backup `%s` auf `%s` wiederhergestellt.", p.argLabel, p.label))
	case "delete":
		if err := a.client.DeleteBackup(ctx, p.serviceID, a.apiToken, p.arg); err != nil {
			editEmbed(s, i, errEmbed(cleanError(err)))
			return
		}
		editEmbed(s, i, workingEmbed(fmt.Sprintf("Backup `%s` wird gelöscht…", p.argLabel)))
		a.awaitBackupGone(ctx, s, i, p.serviceID, p.arg,
			fmt.Sprintf("Backup `%s` von `%s` gelöscht.", p.argLabel, p.label))
	case "rescue":
		resp, err := a.client.Rescue(ctx, p.serviceID, a.apiToken)
		if err != nil {
			editEmbed(s, i, errEmbed(cleanError(err)))
			return
		}
		a.invalidateDetail(p.serviceID)
		body := fmt.Sprintf("Rescue-Modus für `%s` aktiviert — der Server bootet die Rescue-Umgebung.\nZum Verlassen: `/iso unmount`.", p.label)
		if m := apiMessage(resp); m != "" {
			body += "\n> " + m
		}
		editEmbed(s, i, okEmbed(body))
	case "resetpassword":
		raw, err := a.client.ResetPassword(ctx, p.serviceID, a.apiToken)
		if err != nil {
			editEmbed(s, i, errEmbed(cleanError(err)))
			return
		}
		body := fmt.Sprintf("Passwort von `%s` wurde zurückgesetzt.", p.label)
		if pw := extractPassword(raw); pw != "" {
			// Replies are ephemeral; spoiler-tag it so it isn't shoulder-surfed.
			body += fmt.Sprintf("\n🔑 Neues Passwort: ||`%s`||", pw)
		} else {
			body += "\nDas neue Passwort findest du im Panel bzw. in der bestätigenden E-Mail."
		}
		editEmbed(s, i, okEmbed(body))
	}
}

// awaitBackupGone polls the backup list until the backup id has disappeared,
// updating the message when the deletion has gone through.
func (a *app) awaitBackupGone(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, serviceID, backupID, doneMsg string) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			editEmbed(s, i, workingEmbed("Backup wird gelöscht… _(läuft noch — `/backup list` prüfen)_"))
			return
		case <-ticker.C:
			list, err := a.client.Backups(ctx, serviceID, a.apiToken)
			if err != nil {
				continue
			}
			gone := true
			for _, bk := range list {
				if bk.ID == backupID {
					gone = false
					break
				}
			}
			if gone {
				editEmbed(s, i, okEmbed(doneMsg))
				return
			}
		}
	}
}

// awaitRunning polls a service's live status after an async operation and
// updates the message until the service returns to "running" (or times out).
func (a *app) awaitRunning(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, serviceID, busyMsg, doneMsg string) {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	sawBusy := false
	runningStreak := 0
	for {
		select {
		case <-ctx.Done():
			editEmbed(s, i, workingEmbed(busyMsg+"\n_(läuft noch — Status mit `/status` prüfen)_"))
			return
		case <-ticker.C:
			st, err := a.client.ServiceStatus(ctx, serviceID, a.apiToken)
			if err != nil {
				continue
			}
			if st == "running" {
				runningStreak++
				// Done once we've seen the busy phase, or after a short grace
				// period of stable "running" (operation finished very quickly).
				if sawBusy || runningStreak >= 4 {
					editEmbed(s, i, okEmbed(doneMsg))
					return
				}
			} else {
				sawBusy = true
				runningStreak = 0
				editEmbed(s, i, workingEmbed(fmt.Sprintf("%s\n_Status: %s_", busyMsg, render.State(st).Desc)))
			}
		}
	}
}
