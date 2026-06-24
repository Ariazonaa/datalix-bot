package main

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/render"
)

// cmdISO implements /iso list|add|mount|unmount|delete for custom ISOs. Listing
// is open; the mutating subcommands require the owner. Unmount (DELETE …/iso)
// also ejects the rescue ISO, i.e. it is how a service leaves the rescue system.
func (a *app) cmdISO(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 {
		replyEmbed(s, i, errEmbed("Kein Unterbefehl angegeben."))
		return
	}
	sub := data.Options[0].Name
	opts := data.Options[0].Options

	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()
	svc, err := a.resolveService(ctx, opts)
	if err != nil {
		editEmbed(s, i, errEmbed(err.Error()))
		return
	}

	// Listing is the only non-owner subcommand.
	if sub != "list" && !a.isOwner(i) {
		editEmbed(s, i, deniedEmbed())
		return
	}

	switch sub {
	case "list":
		isos, err := a.client.CustomISOs(ctx, svc.ID, a.apiToken)
		if err != nil {
			editEmbed(s, i, errEmbed("ISOs: "+cleanError(err)))
			return
		}
		if len(isos) == 0 {
			editEmbed(s, i, infoEmbed("Keine eigenen ISOs hinterlegt."))
			return
		}
		var b strings.Builder
		for _, iso := range isos {
			fmt.Fprintf(&b, "• **%s**", iso.Label())
			if iso.Mounted.Bool() {
				b.WriteString(" · 📀 eingebunden")
			}
			b.WriteString("\n")
		}
		editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
			Title:  "📀 Eigene ISOs · " + a.label(svc),
			Color:  render.ColBlue,
			Fields: []*discordgo.MessageEmbedField{{Name: "Verfügbar", Value: truncate(b.String(), 1024)}},
		}))

	case "add":
		isoURL := strings.TrimSpace(optString(opts, "url"))
		if isoURL == "" {
			editEmbed(s, i, warnEmbed("Bitte eine direkte ISO-URL angeben."))
			return
		}
		if err := a.client.AddISO(ctx, svc.ID, a.apiToken, isoURL); err != nil {
			editEmbed(s, i, errEmbed("ISO hinzufügen: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("ISO wird geladen und zu `%s` hinzugefügt.", a.label(svc))))

	case "mount":
		isoID := optString(opts, "iso")
		if err := a.client.MountISO(ctx, svc.ID, a.apiToken, isoID); err != nil {
			editEmbed(s, i, errEmbed("ISO einbinden: "+cleanError(err)))
			return
		}
		a.invalidateDetail(svc.ID)
		editEmbed(s, i, okEmbed(fmt.Sprintf("ISO eingebunden — Server neu starten, um davon zu booten (`%s`).", a.label(svc))))

	case "unmount":
		if err := a.client.UnmountISO(ctx, svc.ID, a.apiToken); err != nil {
			editEmbed(s, i, errEmbed("ISO auswerfen: "+cleanError(err)))
			return
		}
		a.invalidateDetail(svc.ID)
		editEmbed(s, i, okEmbed(fmt.Sprintf("ISO ausgeworfen (`%s`). War der Server im Rescue-Modus, verlässt er ihn beim nächsten Neustart.", a.label(svc))))

	case "delete":
		isoID := optString(opts, "iso")
		if err := a.client.DeleteISO(ctx, svc.ID, a.apiToken, isoID); err != nil {
			editEmbed(s, i, errEmbed("ISO löschen: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("ISO gelöscht (%s).", a.label(svc))))
	}
}
