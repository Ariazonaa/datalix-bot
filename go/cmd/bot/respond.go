package main

import (
	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/render"
)

// All bot replies are ephemeral (only the invoking user sees them) and rendered
// as embeds. The flow is: deferReply (private "thinking…") → editEmbed(result).
// Commands that answer instantly use replyEmbed.

const ephemeral = discordgo.MessageFlagsEphemeral

// deferReply privately acknowledges the interaction; follow up with editEmbed.
func deferReply(s *discordgo.Session, i *discordgo.InteractionCreate) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: ephemeral},
	})
}

// editEmbed replaces the deferred response with an embed.
func editEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, e *discordgo.MessageEmbed) {
	embeds := []*discordgo.MessageEmbed{e}
	empty := ""
	_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &empty, Embeds: &embeds})
}

// replyEmbedFile sends an immediate private embed with a file attachment.
// (Files attach reliably on the initial response, not when editing a deferred
// one, where Discord needs an explicit attachments declaration.)
func replyEmbedFile(s *discordgo.Session, i *discordgo.InteractionCreate, e *discordgo.MessageEmbed, file *discordgo.File) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: ephemeral, Embeds: []*discordgo.MessageEmbed{e}, Files: []*discordgo.File{file}},
	})
}

// editEmbedFile replaces the response with an embed plus a (re)attached file.
// Editing requires the attachments array to be declared for the new file to
// bind, so it is set explicitly here.
func editEmbedFile(s *discordgo.Session, i *discordgo.InteractionCreate, e *discordgo.MessageEmbed, file *discordgo.File) {
	embeds := []*discordgo.MessageEmbed{e}
	atts := []*discordgo.MessageAttachment{{ID: "0", Filename: file.Name}}
	_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds:      &embeds,
		Files:       []*discordgo.File{file},
		Attachments: &atts,
	})
}

// editEmbedButtons replaces the deferred response with an embed plus components.
func editEmbedButtons(s *discordgo.Session, i *discordgo.InteractionCreate, e *discordgo.MessageEmbed, comps []discordgo.MessageComponent) {
	embeds := []*discordgo.MessageEmbed{e}
	_, _ = s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Embeds: &embeds, Components: &comps})
}

// replyEmbed sends an immediate private embed (for instant answers / denials).
func replyEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, e *discordgo.MessageEmbed) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: ephemeral, Embeds: []*discordgo.MessageEmbed{e}},
	})
}

// updateEmbed updates the message a component (button) is attached to.
func updateEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, e *discordgo.MessageEmbed, comps []discordgo.MessageComponent) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{e}, Components: comps},
	})
}

// --- styled one-line embeds ---

func okEmbed(body string) *discordgo.MessageEmbed  { return render.Notice("✅", body, render.ColGreen) }
func errEmbed(body string) *discordgo.MessageEmbed { return render.Notice("❌", body, render.ColRed) }
func warnEmbed(body string) *discordgo.MessageEmbed {
	return render.Notice("⚠️", body, render.ColOrange)
}
func infoEmbed(body string) *discordgo.MessageEmbed {
	return render.Notice("ℹ️", body, render.ColBlue)
}
func deniedEmbed() *discordgo.MessageEmbed { return render.Notice("⛔", denied, render.ColRed) }
func workingEmbed(body string) *discordgo.MessageEmbed {
	return render.Notice("⏳", body, render.ColLightBlue)
}

// --- option helpers (service resolution lives in service.go) ---

// commandOptions returns the effective option list, descending into a
// subcommand when present (e.g. /backup restore ...).
func commandOptions(data discordgo.ApplicationCommandInteractionData) []*discordgo.ApplicationCommandInteractionDataOption {
	opts := data.Options
	if len(opts) == 1 && opts[0].Type == discordgo.ApplicationCommandOptionSubCommand {
		return opts[0].Options
	}
	return opts
}

func optString(opts []*discordgo.ApplicationCommandInteractionDataOption, name string) string {
	for _, o := range opts {
		if o.Name == name {
			return o.StringValue()
		}
	}
	return ""
}

func optBool(opts []*discordgo.ApplicationCommandInteractionDataOption, name string) bool {
	for _, o := range opts {
		if o.Name == name {
			return o.BoolValue()
		}
	}
	return false
}

func optInt(opts []*discordgo.ApplicationCommandInteractionDataOption, name string) int {
	for _, o := range opts {
		if o.Name == name {
			return int(o.IntValue())
		}
	}
	return 0
}
