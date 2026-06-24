package main

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/render"
)

// cmdCron implements /cron list|add|delete. Cron support is gated on the
// documented display.cron flag; add/delete additionally require the owner.
func (a *app) cmdCron(s *discordgo.Session, i *discordgo.InteractionCreate) {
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
	if ok, msg := a.capabilityCheck(ctx, svc.ID, "cron"); !ok {
		editEmbed(s, i, warnEmbed(msg))
		return
	}

	switch sub {
	case "list":
		crons, err := a.client.Crons(ctx, svc.ID, a.apiToken)
		if err != nil {
			editEmbed(s, i, errEmbed("Cronjobs: "+cleanError(err)))
			return
		}
		if len(crons) == 0 {
			editEmbed(s, i, infoEmbed("Keine Cronjobs vorhanden."))
			return
		}
		var b strings.Builder
		for _, c := range crons {
			fmt.Fprintf(&b, "• **%s** — `%s`\n", c.Label(), orPlaceholder(c.Expression, "—"))
			if c.Action != "" {
				fmt.Fprintf(&b, "  ↳ %s\n", c.Action)
			}
		}
		editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
			Title:  "⏰ Cronjobs · " + a.label(svc),
			Color:  render.ColBlue,
			Fields: []*discordgo.MessageEmbedField{{Name: "Aktiv", Value: truncate(b.String(), 1024)}},
		}))

	case "add":
		if !a.isOwner(i) {
			editEmbed(s, i, deniedEmbed())
			return
		}
		name := strings.TrimSpace(optString(opts, "cronname"))
		expr := strings.TrimSpace(optString(opts, "expression"))
		cmd := strings.TrimSpace(optString(opts, "command"))
		if err := a.client.CreateCron(ctx, svc.ID, a.apiToken, name, cmd, expr); err != nil {
			editEmbed(s, i, errEmbed("Cron anlegen: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("Cronjob **%s** (`%s`) für `%s` angelegt.", orPlaceholder(name, "ohne Namen"), expr, a.label(svc))))

	case "delete":
		if !a.isOwner(i) {
			editEmbed(s, i, deniedEmbed())
			return
		}
		cronID := optString(opts, "cron")
		if err := a.client.DeleteCron(ctx, svc.ID, a.apiToken, cronID); err != nil {
			editEmbed(s, i, errEmbed("Cron löschen: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("Cronjob gelöscht (%s).", a.label(svc))))
	}
}
