package main

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/render"
)

// cmdSSHKey implements /sshkey list|add|delete. Listing is open; add/delete
// require the owner. There is no documented display flag, so it isn't gated.
func (a *app) cmdSSHKey(s *discordgo.Session, i *discordgo.InteractionCreate) {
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

	switch sub {
	case "list":
		keys, err := a.client.SSHKeys(ctx, svc.ID, a.apiToken)
		if err != nil {
			editEmbed(s, i, errEmbed("SSH-Keys: "+cleanError(err)))
			return
		}
		if len(keys) == 0 {
			editEmbed(s, i, infoEmbed("Keine SSH-Keys hinterlegt."))
			return
		}
		var b strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&b, "• **%s**", k.Label())
			if k.Fingerprint != "" {
				fmt.Fprintf(&b, " — `%s`", k.Fingerprint)
			}
			b.WriteString("\n")
		}
		editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
			Title:  "🔑 SSH-Keys · " + a.label(svc),
			Color:  render.ColBlue,
			Fields: []*discordgo.MessageEmbedField{{Name: "Hinterlegt", Value: truncate(b.String(), 1024)}},
		}))

	case "add":
		if !a.isOwner(i) {
			editEmbed(s, i, deniedEmbed())
			return
		}
		key := strings.TrimSpace(optString(opts, "pubkey"))
		name := strings.TrimSpace(optString(opts, "keyname"))
		if key == "" {
			editEmbed(s, i, warnEmbed("Bitte einen öffentlichen Schlüssel angeben."))
			return
		}
		if err := a.client.AddSSHKey(ctx, svc.ID, a.apiToken, key, name); err != nil {
			editEmbed(s, i, errEmbed("SSH-Key hinzufügen: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("SSH-Key **%s** zu `%s` hinzugefügt.", orPlaceholder(name, "Key"), a.label(svc))))

	case "delete":
		if !a.isOwner(i) {
			editEmbed(s, i, deniedEmbed())
			return
		}
		keyID := optString(opts, "sshkey")
		if err := a.client.DeleteSSHKey(ctx, svc.ID, a.apiToken, keyID); err != nil {
			editEmbed(s, i, errEmbed("SSH-Key löschen: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("SSH-Key gelöscht (%s).", a.label(svc))))
	}
}
