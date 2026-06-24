package main

import "github.com/bwmarrin/discordgo"

// serviceOption is the optional, autocompleted "service" alias selector reused
// by most commands. Empty selection => the configured default service.
func serviceOption() *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Type:         discordgo.ApplicationCommandOptionString,
		Name:         "service",
		Description:  "Service-Alias (leer = Standard)",
		Required:     false,
		Autocomplete: true,
	}
}

func strOption(name, desc string, required, autocomplete bool) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Type:         discordgo.ApplicationCommandOptionString,
		Name:         name,
		Description:  desc,
		Required:     required,
		Autocomplete: autocomplete,
	}
}

func boolOption(name, desc string) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Type:        discordgo.ApplicationCommandOptionBoolean,
		Name:        name,
		Description: desc,
		Required:    false,
	}
}

var commands = []*discordgo.ApplicationCommand{
	{Name: "start", Description: "Startet den Server", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "stop", Description: "Stoppt den Server", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "shutdown", Description: "Fährt den Server herunter", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "reboot", Description: "Startet den Server neu", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "ping", Description: "Zeigt die Latenz des Bots"},
	{Name: "status", Description: "Zeigt den aktuellen Service-Status", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "live", Description: "Echtzeit-Auslastung (CPU/RAM/Netz)", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "ip", Description: "Zeigt die IP-Adressen des Service", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "ddos", Description: "Zeigt Informationen über DDoS-Angriffe", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "traffic", Description: "Zeigt den Traffic-Verbrauch", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "services", Description: "Listet alle erreichbaren Services"},
	{Name: "dashboard", Description: "Postet ein Live-Status-Board, das sich selbst aktualisiert"},
	{
		Name:        "account",
		Description: "Account- und Abrechnungs-Informationen",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "info", Description: "Account-Übersicht"},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "invoices", Description: "Letzte Rechnungen"},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "credit", Description: "Guthaben-Verlauf"},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "orders", Description: "Letzte Bestellungen"},
		},
	},
	{
		Name:        "notify",
		Description: "E-Mail-Benachrichtigungen pro Service schalten",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "type",
				Description: "Art der Benachrichtigung",
				Required:    true,
				Choices: []*discordgo.ApplicationCommandOptionChoice{
					{Name: "DDoS-Angriffe", Value: "attack"},
					{Name: "Traffic", Value: "traffic"},
				},
			},
			{Type: discordgo.ApplicationCommandOptionBoolean, Name: "enabled", Description: "An (true) oder Aus (false)", Required: true},
			serviceOption(),
		},
	},
	{
		Name:        "rdns",
		Description: "Setzt den Reverse-DNS-Eintrag einer IP",
		Options: []*discordgo.ApplicationCommandOption{
			strOption("service", "Service auswählen", true, true),
			strOption("ip", "IP-Adresse (Vorschläge vom Service)", true, true),
			strOption("hostname", "Ziel-Hostname (z. B. mail.test.de)", true, false),
		},
	},
	{
		Name:        "reinstall",
		Description: "Installiert den Server neu (destruktiv)",
		Options: []*discordgo.ApplicationCommandOption{
			strOption("os", "OS-Template", true, true),
			serviceOption(),
		},
	},
	{Name: "rescue", Description: "Bootet den Server in den Rescue-Modus", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{Name: "forcestop", Description: "Erzwingt das harte Stoppen des Servers", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{
		Name:        "hardware",
		Description: "Hardware-Infos und -Einstellungen",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "info", Description: "Hardware-Übersicht",
				Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "uefi", Description: "UEFI ein-/ausschalten",
				Options: []*discordgo.ApplicationCommandOption{
					{Type: discordgo.ApplicationCommandOptionBoolean, Name: "enabled", Description: "An (true) oder Aus (false)", Required: true},
					serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "tpm", Description: "TPM ein-/ausschalten",
				Options: []*discordgo.ApplicationCommandOption{
					{Type: discordgo.ApplicationCommandOptionBoolean, Name: "enabled", Description: "An (true) oder Aus (false)", Required: true},
					serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "cputype", Description: "CPU-Typ setzen",
				Options: []*discordgo.ApplicationCommandOption{strOption("cputype", "CPU-Typ (z. B. host, kvm64)", true, false), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "uplink", Description: "Uplink (Mbit/s) setzen",
				Options: []*discordgo.ApplicationCommandOption{
					{Type: discordgo.ApplicationCommandOptionInteger, Name: "uplink", Description: "Uplink in Mbit/s", Required: true},
					serviceOption()}},
		},
	},
	{
		Name:        "cron",
		Description: "Cronjobs verwalten",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "list", Description: "Cronjobs auflisten",
				Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "add", Description: "Cronjob anlegen",
				Options: []*discordgo.ApplicationCommandOption{
					strOption("expression", "Cron-Ausdruck (z. B. 0 4 * * *)", true, false),
					strOption("command", "Auszuführender Befehl/Aktion", true, false),
					strOption("cronname", "Name des Jobs", false, false),
					serviceOption(),
				}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "delete", Description: "Cronjob löschen",
				Options: []*discordgo.ApplicationCommandOption{strOption("cron", "Cronjob", true, true), serviceOption()}},
		},
	},
	{
		Name:        "sshkey",
		Description: "SSH-Keys verwalten",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "list", Description: "SSH-Keys auflisten",
				Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "add", Description: "SSH-Key hinzufügen",
				Options: []*discordgo.ApplicationCommandOption{
					strOption("pubkey", "Öffentlicher Schlüssel (ssh-ed25519 …)", true, false),
					strOption("keyname", "Anzeigename", false, false),
					serviceOption(),
				}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "delete", Description: "SSH-Key löschen",
				Options: []*discordgo.ApplicationCommandOption{strOption("sshkey", "SSH-Key", true, true), serviceOption()}},
		},
	},
	{
		Name:        "iso",
		Description: "Eigene ISOs verwalten und einbinden",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "list", Description: "ISOs auflisten",
				Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "add", Description: "ISO per URL hinzufügen",
				Options: []*discordgo.ApplicationCommandOption{strOption("url", "Direkte .iso-URL", true, false), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "mount", Description: "ISO einbinden",
				Options: []*discordgo.ApplicationCommandOption{strOption("iso", "ISO", true, true), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "unmount", Description: "Eingebundene ISO auswerfen (verlässt auch Rescue)",
				Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "delete", Description: "Eigene ISO löschen",
				Options: []*discordgo.ApplicationCommandOption{strOption("iso", "ISO", true, true), serviceOption()}},
		},
	},
	{Name: "resetpassword", Description: "Setzt das Root-/Admin-Passwort neu", Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
	{
		Name:        "hostname",
		Description: "Setzt den System-Hostnamen des Servers",
		Options: []*discordgo.ApplicationCommandOption{
			strOption("hostname", "Neuer Hostname (leer + reset:true = Standard)", false, false),
			boolOption("reset", "Auf Standard-Hostnamen zurücksetzen"),
			serviceOption(),
		},
	},
	{
		Name:        "rename",
		Description: "Benennt den Service um",
		Options: []*discordgo.ApplicationCommandOption{
			strOption("name", "Neuer Anzeigename", true, false),
			serviceOption(),
		},
	},
	{
		Name:        "backup",
		Description: "Backups verwalten",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "list", Description: "Backups auflisten",
				Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "create", Description: "Backup erstellen",
				Options: []*discordgo.ApplicationCommandOption{strOption("name", "Name des Backups", true, false), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "restore", Description: "Backup wiederherstellen (destruktiv)",
				Options: []*discordgo.ApplicationCommandOption{strOption("name", "Backup", true, true), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "delete", Description: "Backup löschen",
				Options: []*discordgo.ApplicationCommandOption{strOption("name", "Backup", true, true), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "rename", Description: "Backup umbenennen",
				Options: []*discordgo.ApplicationCommandOption{strOption("name", "Backup", true, true), strOption("newname", "Neuer Name", true, false), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "lock", Description: "Backup sperren (schützt vor Auto-Löschung)",
				Options: []*discordgo.ApplicationCommandOption{strOption("name", "Backup", true, true), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "unlock", Description: "Backup entsperren",
				Options: []*discordgo.ApplicationCommandOption{strOption("name", "Backup", true, true), serviceOption()}},
			{Type: discordgo.ApplicationCommandOptionSubCommand, Name: "cancelplanned", Description: "Geplantes Backup abbrechen",
				Options: []*discordgo.ApplicationCommandOption{serviceOption()}},
		},
	},
}
