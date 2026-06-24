package main

import (
	"context"
	"errors"
	"time"

	"github.com/bwmarrin/discordgo"

	"datalixbot/internal/datalix"
)

const (
	listTTL   = 60 * time.Second
	detailTTL = 30 * time.Second
)

var errNoServices = errors.New("keine Services auf diesem Account gefunden")

type detailEntry struct {
	detail *datalix.ServiceDetail
	at     time.Time
}

// services returns the account's services, cached for listTTL.
func (a *app) services(ctx context.Context) ([]datalix.ServiceSummary, error) {
	a.cacheMu.Lock()
	if a.svcList != nil && time.Since(a.svcListAt) < listTTL {
		list := a.svcList
		a.cacheMu.Unlock()
		return list, nil
	}
	a.cacheMu.Unlock()

	list, err := a.client.ServiceList(ctx, a.apiToken)
	if err != nil {
		return nil, err
	}
	a.cacheMu.Lock()
	a.svcList = list
	a.svcListAt = time.Now()
	a.cacheMu.Unlock()
	return list, nil
}

// detail returns GET /service/{id}, cached for detailTTL.
func (a *app) detail(ctx context.Context, id string) (*datalix.ServiceDetail, error) {
	a.cacheMu.Lock()
	if e, ok := a.detailCache[id]; ok && time.Since(e.at) < detailTTL {
		a.cacheMu.Unlock()
		return e.detail, nil
	}
	a.cacheMu.Unlock()

	d, err := a.client.ServiceDetail(ctx, id, a.apiToken)
	if err != nil {
		return nil, err
	}
	a.cacheMu.Lock()
	a.detailCache[id] = detailEntry{detail: d, at: time.Now()}
	a.cacheMu.Unlock()
	return d, nil
}

// invalidateList drops the cached /service/list so the next call refetches it
// (used after a rename, which changes a service's name).
func (a *app) invalidateList() {
	a.cacheMu.Lock()
	a.svcList = nil
	a.cacheMu.Unlock()
}

// invalidateDetail drops a service's cached detail so the next call refetches it
// (used after a mutation that changes the detail, e.g. a hostname change).
func (a *app) invalidateDetail(id string) {
	a.cacheMu.Lock()
	delete(a.detailCache, id)
	a.cacheMu.Unlock()
}

// hostnameOf returns the cached service hostname (e.g. "v68295.datalix.de") if
// a detail has been fetched, otherwise "".
func (a *app) hostnameOf(id string) string {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	if e, ok := a.detailCache[id]; ok {
		return e.detail.Product.Hostname
	}
	return ""
}

// label returns the best display name for a service: the hostname when known,
// otherwise the summary's own label (product type + short id).
func (a *app) label(svc datalix.ServiceSummary) string {
	if h := a.hostnameOf(svc.ID); h != "" {
		return h
	}
	return svc.Label()
}

// resolveService resolves the "service" option to a service summary. An empty
// option selects the first discovered service.
func (a *app) resolveService(ctx context.Context, opts []*discordgo.ApplicationCommandInteractionDataOption) (datalix.ServiceSummary, error) {
	id := optString(opts, "service")
	list, err := a.services(ctx)
	if err != nil {
		return datalix.ServiceSummary{}, err
	}
	if id == "" {
		if len(list) == 0 {
			return datalix.ServiceSummary{}, errNoServices
		}
		return list[0], nil
	}
	for _, s := range list {
		if s.ID == id {
			return s, nil
		}
	}
	// A raw/unknown id — let the API be the judge.
	return datalix.ServiceSummary{ID: id}, nil
}

// capabilityCheck verifies that a service supports an action via its display
// flags. Only the documented flags are gated (hardware, backup, ip); power and
// DDoS actions are intentionally NOT gated here — their flags ("actionbuttons",
// "ddoslog") aren't part of the documented display schema and can be absent on
// services that do support them, so we let the API be the judge. If the flags
// can't be determined at all it allows the action (reactive fallback).
// Returns (allowed, reason).
func (a *app) capabilityCheck(ctx context.Context, id, capName string) (bool, string) {
	d, err := a.detail(ctx, id)
	if err != nil || !d.Display.Known() {
		return true, "" // unknown capabilities → don't block, the API decides
	}
	switch capName {
	case "hardware":
		if !d.Display.Hardware.Bool() {
			return false, "❌ Neuinstallation wird von diesem Service nicht unterstützt."
		}
	case "backup":
		if !d.Display.Backup.Bool() {
			return false, "❌ Backups werden von diesem Service nicht unterstützt."
		}
	case "ip":
		if !d.Display.IP.Bool() {
			return false, "❌ IP-/rDNS-Verwaltung wird von diesem Service nicht unterstützt."
		}
	}
	return true, ""
}
