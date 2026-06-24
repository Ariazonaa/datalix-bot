package main

import (
	"context"
	"fmt"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/datalix"
	"datalixbot/internal/render"
)

// cmdHardware implements /hardware info|uefi|tpm|cputype|uplink. info is open;
// the setters require the owner (and usually a powered-off server + reboot).
func (a *app) cmdHardware(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	if len(data.Options) == 0 {
		replyEmbed(s, i, errEmbed("Kein Unterbefehl angegeben."))
		return
	}
	sub := data.Options[0].Name
	opts := data.Options[0].Options

	if sub != "info" && !a.isOwner(i) {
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

	switch sub {
	case "info":
		a.hardwareInfo(ctx, s, i, svc)
	case "uefi":
		on := optBool(opts, "enabled")
		if err := a.client.SetUEFI(ctx, svc.ID, a.apiToken, on); err != nil {
			editEmbed(s, i, errEmbed("UEFI: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("UEFI für `%s` %s. _(Server-Neustart nötig.)_", a.label(svc), enabledWord(on))))
	case "tpm":
		on := optBool(opts, "enabled")
		if err := a.client.SetTPM(ctx, svc.ID, a.apiToken, on); err != nil {
			editEmbed(s, i, errEmbed("TPM: "+cleanError(err)))
			return
		}
		editEmbed(s, i, okEmbed(fmt.Sprintf("TPM für `%s` %s. _(Server-Neustart nötig.)_", a.label(svc), enabledWord(on))))
	case "cputype":
		cputype := optString(opts, "cputype")
		if err := a.client.SetCPUType(ctx, svc.ID, a.apiToken, cputype); err != nil {
			editEmbed(s, i, errEmbed("CPU-Typ: "+cleanError(err)))
			return
		}
		a.invalidateDetail(svc.ID)
		editEmbed(s, i, okEmbed(fmt.Sprintf("CPU-Typ von `%s` auf `%s` gesetzt.", a.label(svc), cputype)))
	case "uplink":
		mbit := optInt(opts, "uplink")
		if err := a.client.SetUplink(ctx, svc.ID, a.apiToken, mbit); err != nil {
			editEmbed(s, i, errEmbed("Uplink: "+cleanError(err)))
			return
		}
		a.invalidateDetail(svc.ID)
		editEmbed(s, i, okEmbed(fmt.Sprintf("Uplink von `%s` auf %s gesetzt.", a.label(svc), mbitFmt(mbit))))
	}
}

func (a *app) hardwareInfo(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, svc datalix.ServiceSummary) {
	hw, err := a.client.Hardware(ctx, svc.ID, a.apiToken)
	if err != nil {
		editEmbed(s, i, errEmbed("Hardware: "+cleanError(err)))
		return
	}
	disk := mbToGB(hw.Disk)
	if hw.ExtraDisk > 0 {
		disk += fmt.Sprintf(" (+%s)", mbToGB(hw.ExtraDisk))
	}
	fields := []*discordgo.MessageEmbedField{
		{Name: "CPU", Value: fmt.Sprintf("%d vCore · `%s`", hw.Cores, orPlaceholder(hw.CPUType, "—")), Inline: true},
		{Name: "RAM", Value: mbToGB(hw.Memory), Inline: true},
		{Name: "Disk", Value: disk, Inline: true},
		{Name: "Uplink", Value: mbitFmt(hw.Uplink), Inline: true},
		{Name: "Traffic", Value: fmt.Sprintf("%d TB", hw.Traffic), Inline: true},
		{Name: "Speicher", Value: orPlaceholder(hw.StorageType, "—"), Inline: true},
		{Name: "UEFI", Value: onOff(hw.UEFI), Inline: true},
		{Name: "TPM", Value: onOff(hw.TPM), Inline: true},
	}
	if hw.DDoSProtection != "" {
		fields = append(fields, &discordgo.MessageEmbedField{Name: "DDoS-Schutz", Value: hw.DDoSProtection, Inline: true})
	}
	editEmbed(s, i, render.Brand(&discordgo.MessageEmbed{
		Title:  "🧰 Hardware · " + a.label(svc),
		URL:    render.ServiceURL(svc.ID),
		Color:  render.ColBlue,
		Fields: fields,
	}))
}

// mbToGB renders a size given in MB as a whole/▁-decimal GB string.
func mbToGB(mb int) string {
	v := float64(mb) / 1024
	if v == float64(int(v)) {
		return fmt.Sprintf("%d GB", int(v))
	}
	return fmt.Sprintf("%.1f GB", v)
}

// mbitFmt renders a Mbit/s value as a whole-Gbit tier when ≥ 1000 (matching the
// status embed's uplink formatting).
func mbitFmt(mbit int) string {
	if mbit >= 1000 {
		return fmt.Sprintf("%d Gbit/s", mbit/1000)
	}
	return fmt.Sprintf("%d Mbit/s", mbit)
}

func onOff(v int) string {
	if v != 0 {
		return "✅ An"
	}
	return "❌ Aus"
}

func enabledWord(on bool) string {
	if on {
		return "aktiviert"
	}
	return "deaktiviert"
}
