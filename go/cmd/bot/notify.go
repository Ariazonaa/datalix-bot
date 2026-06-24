package main

import (
	"fmt"

	"github.com/bwmarrin/discordgo"
)

// notifyLabel maps the API notify kind to a human label.
var notifyLabel = map[string]string{"attack": "DDoS", "traffic": "Traffic"}

// cmdNotify toggles a per-service e-mail notification (DDoS attack / traffic).
func (a *app) cmdNotify(s *discordgo.Session, i *discordgo.InteractionCreate) {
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
	kind := optString(opts, "type") // "attack" | "traffic"
	enabled := optBool(opts, "enabled")
	if err := a.client.SetNotify(ctx, svc.ID, a.apiToken, kind, enabled); err != nil {
		editEmbed(s, i, errEmbed("Benachrichtigung: "+cleanError(err)))
		return
	}
	label := notifyLabel[kind]
	if label == "" {
		label = kind
	}
	state := "aktiviert ✅"
	if !enabled {
		state = "deaktiviert 🔕"
	}
	editEmbed(s, i, okEmbed(fmt.Sprintf("%s-Benachrichtigung für `%s` %s.", label, a.label(svc), state)))
}
