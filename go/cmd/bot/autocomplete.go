package main

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func choice(name, value string) *discordgo.ApplicationCommandOptionChoice {
	return &discordgo.ApplicationCommandOptionChoice{Name: truncate(name, 100), Value: value}
}

// handleAutocomplete answers option suggestions for service/os/ip/backup-name.
func (a *app) handleAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	focused, siblings := focusedOption(data)
	if focused == nil {
		sendChoices(s, i, nil)
		return
	}
	typed := strings.ToLower(focused.StringValue())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var choices []*discordgo.ApplicationCommandOptionChoice
	switch focused.Name {
	case "service":
		if list, err := a.services(ctx); err == nil {
			for _, sv := range list {
				_, _ = a.detail(ctx, sv.ID) // populate hostname cache → label shows hostname
				label := a.label(sv)
				if typed == "" || strings.Contains(strings.ToLower(label), typed) || strings.Contains(strings.ToLower(sv.ID), typed) {
					choices = append(choices, choice(label, sv.ID))
				}
			}
		}
	case "os":
		if svc, err := a.resolveService(ctx, siblings); err == nil {
			if list, err := a.client.OSList(ctx, svc.ID, a.apiToken); err == nil {
				sort.Slice(list, func(x, y int) bool { return list[x].Sort < list[y].Sort })
				for _, o := range list {
					label := o.Label()
					if typed == "" || strings.Contains(strings.ToLower(label), typed) {
						choices = append(choices, choice(label, o.ID))
					}
				}
			}
		}
	case "ip":
		if svc, err := a.resolveService(ctx, siblings); err == nil {
			if ipr, err := a.client.ServiceIP(ctx, svc.ID, a.apiToken); err == nil {
				// Only rDNS-able IPs (IPv4 + assigned IPv6) — not the IPv6 subnet.
				for _, addr := range ipr.RDNSTargets() {
					if typed == "" || strings.Contains(strings.ToLower(addr), typed) {
						choices = append(choices, choice(addr, addr))
					}
				}
			}
		}
	case "name":
		if svc, err := a.resolveService(ctx, siblings); err == nil {
			if list, err := a.client.Backups(ctx, svc.ID, a.apiToken); err == nil {
				for _, b := range list {
					label := b.Label()
					if b.CreatedOn != "" {
						label += " · " + b.CreatedOn
					}
					if typed == "" || strings.Contains(strings.ToLower(label), typed) {
						choices = append(choices, choice(label, b.ID)) // value = backup id
					}
				}
			}
		}
	case "cron":
		if svc, err := a.resolveService(ctx, siblings); err == nil {
			if list, err := a.client.Crons(ctx, svc.ID, a.apiToken); err == nil {
				for _, c := range list {
					label := c.Label()
					if c.Expression != "" {
						label += " · " + c.Expression
					}
					if typed == "" || strings.Contains(strings.ToLower(label), typed) {
						choices = append(choices, choice(label, c.ID)) // value = cron id
					}
				}
			}
		}
	case "sshkey":
		if svc, err := a.resolveService(ctx, siblings); err == nil {
			if list, err := a.client.SSHKeys(ctx, svc.ID, a.apiToken); err == nil {
				for _, k := range list {
					label := k.Label()
					if typed == "" || strings.Contains(strings.ToLower(label), typed) {
						choices = append(choices, choice(label, k.ID)) // value = key id
					}
				}
			}
		}
	case "iso":
		if svc, err := a.resolveService(ctx, siblings); err == nil {
			if list, err := a.client.CustomISOs(ctx, svc.ID, a.apiToken); err == nil {
				for _, iso := range list {
					label := iso.Label()
					if typed == "" || strings.Contains(strings.ToLower(label), typed) {
						choices = append(choices, choice(label, iso.ID)) // value = iso id
					}
				}
			}
		}
	}

	if len(choices) > 25 {
		choices = choices[:25]
	}
	sendChoices(s, i, choices)
}

// focusedOption returns the option currently being typed plus its sibling
// options (descending into a subcommand when present).
func focusedOption(data discordgo.ApplicationCommandInteractionData) (*discordgo.ApplicationCommandInteractionDataOption, []*discordgo.ApplicationCommandInteractionDataOption) {
	opts := data.Options
	if len(opts) == 1 && opts[0].Type == discordgo.ApplicationCommandOptionSubCommand {
		opts = opts[0].Options
	}
	for _, o := range opts {
		if o.Focused {
			return o, opts
		}
	}
	return nil, opts
}

func sendChoices(s *discordgo.Session, i *discordgo.InteractionCreate, choices []*discordgo.ApplicationCommandOptionChoice) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	})
}
