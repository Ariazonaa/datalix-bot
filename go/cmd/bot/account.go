package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/render"
)

// userID resolves (and caches) the account id needed for the /user/{id}/…
// billing endpoints. It comes from the apikey payload (userInfo.id).
func (a *app) userID(ctx context.Context) (string, error) {
	a.cacheMu.Lock()
	if a.accUserID != "" {
		id := a.accUserID
		a.cacheMu.Unlock()
		return id, nil
	}
	a.cacheMu.Unlock()

	acc, err := a.client.AccountInfo(ctx, a.apiToken)
	if err != nil {
		return "", err
	}
	a.cacheMu.Lock()
	a.accUserID = acc.UserInfo.ID
	a.cacheMu.Unlock()
	return acc.UserInfo.ID, nil
}

// cmdAccount implements /account info|invoices|credit|orders (all owner-only).
func (a *app) cmdAccount(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if !a.isOwner(i) {
		replyEmbed(s, i, deniedEmbed())
		return
	}
	data := i.ApplicationCommandData()
	sub := "info"
	if len(data.Options) > 0 {
		sub = data.Options[0].Name
	}
	deferReply(s, i)
	ctx, cancel := bg()
	defer cancel()

	switch sub {
	case "info":
		a.accountInfo(ctx, s, i)
	case "invoices":
		a.accountInvoices(ctx, s, i)
	case "credit":
		a.accountCredit(ctx, s, i)
	case "orders":
		a.accountOrders(ctx, s, i)
	}
}

func (a *app) accountInfo(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	acc, err := a.client.AccountInfo(ctx, a.apiToken)
	if err != nil {
		editEmbed(s, i, errEmbed("Account-Daten: "+cleanError(err)))
		return
	}
	a.cacheMu.Lock()
	a.accUserID = acc.UserInfo.ID // warm the cache for the other subcommands
	a.cacheMu.Unlock()

	fields := []*discordgo.MessageEmbedField{
		{Name: "Username", Value: orPlaceholder(acc.UserInfo.Username, "—"), Inline: true},
		{Name: "E-Mail", Value: maskEmail(acc.UserInfo.Email), Inline: true},
		{Name: "Guthaben", Value: fmt.Sprintf("%.2f €", acc.UserInfo.Credit.Float()), Inline: true},
		{Name: "Support-PIN", Value: orPlaceholder(acc.UserInfo.SupportPIN, "—"), Inline: true},
		{Name: "Erstellt", Value: germanFromUnix(acc.UserInfo.CreatedOn), Inline: true},
		{Name: "API-Aufrufe", Value: fmt.Sprintf("%d (✅ %d / ❌ %d)", acc.Requests, acc.Requests200, acc.RequestsOther), Inline: true},
	}

	// The dashboard adds product/order counts and a recent activity feed.
	if dash, err := a.client.AccountDashboard(ctx, a.apiToken, acc.UserInfo.ID); err == nil {
		fields = append(fields,
			&discordgo.MessageEmbedField{Name: "Produkte", Value: fmt.Sprintf("%d", dash.ProductCount), Inline: true},
			&discordgo.MessageEmbedField{Name: "Bestellungen", Value: fmt.Sprintf("%d", dash.OrderCount), Inline: true})
		var b strings.Builder
		for n, ev := range dash.Activity {
			if n >= 5 {
				break
			}
			fmt.Fprintf(&b, "• %s _(%s)_\n", truncate(stripHTML(ev.Text), 80), ev.Time)
		}
		if b.Len() > 0 {
			fields = append(fields, &discordgo.MessageEmbedField{Name: "Letzte Aktivität", Value: truncate(b.String(), 1024)})
		}
	}

	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{Title: "👤 Account", Color: render.ColBlue, Fields: fields}))
}

func (a *app) accountInvoices(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	uid, err := a.userID(ctx)
	if err != nil {
		editEmbed(s, i, errEmbed("Account-Daten: "+cleanError(err)))
		return
	}
	invoices, err := a.client.Invoices(ctx, a.apiToken, uid)
	if err != nil {
		editEmbed(s, i, errEmbed("Rechnungen: "+cleanError(err)))
		return
	}
	if len(invoices) == 0 {
		editEmbed(s, i, infoEmbed("Keine Rechnungen vorhanden."))
		return
	}
	var b strings.Builder
	for n, inv := range invoices {
		if n >= 12 {
			break
		}
		state := "🟠 offen"
		if inv.Status == 1 {
			state = "✅ bezahlt"
		}
		fmt.Fprintf(&b, "• **%s** — %.2f € · %s _(%s)_\n",
			orPlaceholder(inv.InvoiceNumber, inv.ID), inv.Sum.Float(), state, germanFromString(inv.Create))
	}
	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
		Title:  "🧾 Rechnungen",
		Color:  render.ColBlue,
		Fields: []*discordgo.MessageEmbedField{{Name: fmt.Sprintf("Neueste (%d gesamt)", len(invoices)), Value: truncate(b.String(), 1024)}},
	}))
}

func (a *app) accountCredit(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	uid, err := a.userID(ctx)
	if err != nil {
		editEmbed(s, i, errEmbed("Account-Daten: "+cleanError(err)))
		return
	}
	log, err := a.client.CreditLog(ctx, a.apiToken, uid)
	if err != nil {
		editEmbed(s, i, errEmbed("Guthaben-Verlauf: "+cleanError(err)))
		return
	}
	if len(log) == 0 {
		editEmbed(s, i, infoEmbed("Keine Guthaben-Bewegungen vorhanden."))
		return
	}
	var b strings.Builder
	for n, e := range log {
		if n >= 12 {
			break
		}
		sign := "+"
		if strings.TrimSpace(e.Type) == "-" {
			sign = "−"
		}
		fmt.Fprintf(&b, "• %s%.2f € — %s _(%s)_\n",
			sign, e.Change.Float(), truncate(orPlaceholder(e.Display, "—"), 60), germanFromUnix(e.CreatedOn))
	}
	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
		Title:  "💶 Guthaben-Verlauf",
		Color:  render.ColBlue,
		Fields: []*discordgo.MessageEmbedField{{Name: fmt.Sprintf("Neueste (%d gesamt)", len(log)), Value: truncate(b.String(), 1024)}},
	}))
}

func (a *app) accountOrders(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	uid, err := a.userID(ctx)
	if err != nil {
		editEmbed(s, i, errEmbed("Account-Daten: "+cleanError(err)))
		return
	}
	orders, err := a.client.Orders(ctx, a.apiToken, uid)
	if err != nil {
		editEmbed(s, i, errEmbed("Bestellungen: "+cleanError(err)))
		return
	}
	if len(orders) == 0 {
		editEmbed(s, i, infoEmbed("Keine Bestellungen vorhanden."))
		return
	}
	var b strings.Builder
	for n, o := range orders {
		if n >= 12 {
			break
		}
		state := "🟠 offen"
		if o.Paid == 1 {
			state = "✅ bezahlt"
		}
		fmt.Fprintf(&b, "• **%s** — %.2f € · %s _(%s)_\n",
			orPlaceholder(o.Type, o.ID), o.Price.Float(), state, germanFromUnix(o.CreatedOn))
	}
	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
		Title:  "🛒 Bestellungen",
		Color:  render.ColBlue,
		Fields: []*discordgo.MessageEmbedField{{Name: fmt.Sprintf("Neueste (%d gesamt)", len(orders)), Value: truncate(b.String(), 1024)}},
	}))
}

var htmlTag = regexp.MustCompile(`<[^>]*>`)

// stripHTML removes HTML tags and collapses whitespace (the dashboard activity
// and order info fields carry small HTML snippets).
func stripHTML(s string) string {
	s = htmlTag.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	return strings.Join(strings.Fields(s), " ")
}
