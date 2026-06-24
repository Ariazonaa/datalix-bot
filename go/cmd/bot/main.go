// Command bot is the Datalix control bot: owner-gated slash commands to manage
// one or more services (power actions, status, IP, DDoS log, reinstall,
// backups, rDNS, account). Go rewrite of Datalix_discordBOT.py.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/applog"
	"datalixbot/internal/config"
	"datalixbot/internal/datalix"
)

const denied = "Die Durchführung dieser Aktion setzt eine vorherige Genehmigung voraus, die im vorliegenden Fall für Ihre Benutzeridentifikation nicht verzeichnet ist."

// presence rotation, preserved from the original script.
var statuses = []string{
	"Aufgrund von hohem Angriffsvolumen wurde die IP auf Smartmitgate umgestellt.",
	"45.131.65.0/24 bekommt Teppichbombenangriffe",
	"Florian muss sein Kaktus beschützen.",
	"Röhrenhosting.",
	"ChatGPT entschärft Angriff",
	"Leitet verdächtigen Datenverkehr um",
	"Ich sehe hier kein Problem im Monitoring",
	"hat aktuell keine Prio.",
	"Steht auf der ToDo liste.",
	"Liegt am Tunnel.",
	"Kann da nix machen",
}

// pendingAction is a destructive action awaiting button confirmation.
type pendingAction struct {
	kind      string // "reinstall" | "restore" | "delete" | "rescue" | "resetpassword"
	serviceID string
	label     string // service display name
	arg       string // os id or backup id (passed to the API)
	argLabel  string // human-friendly form of arg (shown to the user)
	expires   time.Time
}

type app struct {
	cfg      config.BotConfig
	client   *datalix.Client
	log      *slog.Logger
	apiToken string // Datalix account token used for all services

	mu      sync.Mutex
	pending map[string]pendingAction
	counter atomic.Uint64

	// live service discovery caches (see service.go)
	cacheMu     sync.Mutex
	svcList     []datalix.ServiceSummary
	svcListAt   time.Time
	detailCache map[string]detailEntry
	accUserID   string // cached account id for /user/{id}/… endpoints (see account.go)

	// live status dashboard (see dashboard.go)
	dashMu      sync.Mutex
	dashChannel string
	dashMessage string
}

func main() {
	cfgPath := flag.String("config", configPath(), "path to config.toml")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logger, closeLog, err := applog.Setup(cfg.Log)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer closeLog()

	if cfg.Bot.Token == "" {
		logger.Error("bot.token is empty in config")
		os.Exit(1)
	}
	if cfg.Bot.APIToken == "" {
		logger.Error("bot.api_token is empty (needed to discover services from the API)")
		os.Exit(1)
	}

	client := datalix.New()
	client.Logger = logger
	a := &app{
		cfg:         cfg.Bot,
		client:      client,
		log:         logger,
		apiToken:    cfg.Bot.APIToken,
		pending:     map[string]pendingAction{},
		detailCache: map[string]detailEntry{},
	}

	session, err := discordgo.New("Bot " + cfg.Bot.Token)
	if err != nil {
		logger.Error("creating session", "err", err)
		os.Exit(1)
	}

	session.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		// discordgo dispatches each handler in its own goroutine; recover here
		// so a bug in one interaction can never take the whole bot down.
		defer func() {
			if r := recover(); r != nil {
				a.log.Error("interaction handler panic", "type", i.Type, "panic", r)
			}
		}()
		switch i.Type {
		case discordgo.InteractionApplicationCommand:
			a.handleCommand(s, i)
		case discordgo.InteractionApplicationCommandAutocomplete:
			a.handleAutocomplete(s, i)
		case discordgo.InteractionMessageComponent:
			a.handleComponent(s, i)
		}
	})
	session.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		logger.Info("bot logged in", "user", r.User.Username)
	})

	if err := session.Open(); err != nil {
		logger.Error("opening session", "err", err)
		os.Exit(1)
	}
	defer session.Close()

	a.registerCommands(session)
	go rotatePresence(session)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a.loadDashboard() // resume updating a dashboard from a previous run
	go a.dashboardLoop(ctx, session)

	logger.Info("bot running")
	<-ctx.Done()
	logger.Info("bot shutting down")
}

// registerCommands sets the bot's slash commands in one bulk-overwrite call
// (atomic, a single request — avoids the per-command rate limit). Commands
// persist across restarts; they are not deleted on shutdown.
func (a *app) registerCommands(s *discordgo.Session) {
	if _, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, a.cfg.GuildID, commands); err != nil {
		a.log.Error("registering commands", "err", err)
		return
	}
	scope := "globally"
	if a.cfg.GuildID != "" {
		scope = "guild " + a.cfg.GuildID
	}
	a.log.Info("commands registered", "count", len(commands), "scope", scope)
}

func (a *app) handleCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	switch i.ApplicationCommandData().Name {
	case "ping":
		a.cmdPing(s, i)
	case "start", "stop", "shutdown", "reboot", "forcestop":
		a.cmdAction(s, i)
	case "status":
		a.cmdStatus(s, i)
	case "live":
		a.cmdLive(s, i)
	case "ip":
		a.cmdIP(s, i)
	case "ddos":
		a.cmdDDoS(s, i)
	case "traffic":
		a.cmdTraffic(s, i)
	case "services":
		a.cmdServices(s, i)
	case "dashboard":
		a.cmdDashboard(s, i)
	case "account":
		a.cmdAccount(s, i)
	case "notify":
		a.cmdNotify(s, i)
	case "rdns":
		a.cmdRDNS(s, i)
	case "reinstall":
		a.cmdReinstall(s, i)
	case "backup":
		a.cmdBackup(s, i)
	case "rescue":
		a.cmdRescue(s, i)
	case "hardware":
		a.cmdHardware(s, i)
	case "cron":
		a.cmdCron(s, i)
	case "sshkey":
		a.cmdSSHKey(s, i)
	case "iso":
		a.cmdISO(s, i)
	case "resetpassword":
		a.cmdResetPassword(s, i)
	case "hostname":
		a.cmdHostname(s, i)
	case "rename":
		a.cmdRename(s, i)
	}
}

func (a *app) isOwner(i *discordgo.InteractionCreate) bool {
	if a.cfg.OwnerID == "" {
		return false
	}
	uid := ""
	if i.Member != nil && i.Member.User != nil {
		uid = i.Member.User.ID
	} else if i.User != nil {
		uid = i.User.ID
	}
	return uid == a.cfg.OwnerID
}

func rotatePresence(s *discordgo.Session) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	idx := 0
	for range ticker.C {
		_ = s.UpdateGameStatus(0, statuses[idx%len(statuses)])
		idx++
	}
}

func configPath() string {
	if p := os.Getenv("DATALIX_CONFIG"); p != "" {
		return p
	}
	return "config.toml"
}
