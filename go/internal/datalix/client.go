// Package datalix is a small client for the Datalix backend API.
// See https://apidoc.datalix.de/ — auth is a per-service API token passed as
// the "token" query parameter, global rate limit 240 req/min per IP or token.
package datalix

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const BaseURL = "https://backend.datalix.de/v1"

// maxRetries bounds retries on 429/5xx/transport errors.
const maxRetries = 4

// userAgent identifies this client to the API.
const userAgent = "datalix-bot/1.0"

// APIError is returned for non-2xx responses so callers can branch on status.
type APIError struct {
	Status    int
	Body      string
	RequestID string
	Endpoint  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("datalix: %s -> HTTP %d (request-id %s): %s",
		e.Endpoint, e.Status, e.RequestID, strings.TrimSpace(e.Body))
}

// Client talks to the Datalix backend API.
type Client struct {
	HTTP    *http.Client
	BaseURL string
	// Logger, when set, receives a debug line per request (token redacted).
	Logger *slog.Logger
}

// New returns a Client with sensible defaults.
func New() *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 20 * time.Second},
		BaseURL: BaseURL,
	}
}

// doURL performs method against fullURL, sending form (if non-nil) as a
// form-urlencoded body — the Datalix API reads POST parameters from $_POST, not
// JSON — and decoding the response into out (if non-nil). It retries on 429, 5xx
// and transport errors with exponential backoff, honouring Retry-After.
func (c *Client) doURL(ctx context.Context, method, fullURL string, form url.Values, out any) error {
	var payload []byte
	if form != nil {
		payload = []byte(form.Encode())
	}

	backoff := time.Second
	var lastErr error
	for attempt := 0; ; attempt++ {
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
		if err != nil {
			return redactErr(err)
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = redactErr(err)
			if attempt < maxRetries && ctx.Err() == nil {
				if werr := wait(ctx, backoff); werr != nil {
					return werr
				}
				backoff *= 2
				continue
			}
			return lastErr
		}

		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		reqID := resp.Header.Get("X-Request-Id")
		c.logRequest(method, fullURL, resp.StatusCode, reqID)

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = &APIError{Status: resp.StatusCode, Body: string(data), RequestID: reqID, Endpoint: redact(fullURL)}
			if attempt < maxRetries {
				if werr := wait(ctx, retryAfter(resp.Header, backoff)); werr != nil {
					return werr
				}
				backoff *= 2
				continue
			}
			return lastErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &APIError{Status: resp.StatusCode, Body: string(data), RequestID: reqID, Endpoint: redact(fullURL)}
		}
		if out != nil {
			// Some endpoints answer 200 with an empty body (e.g. an empty list);
			// leave out at its zero value rather than failing to decode "".
			if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 {
				if err := json.Unmarshal(trimmed, out); err != nil {
					return fmt.Errorf("datalix: decoding %s: %w", redact(fullURL), err)
				}
			}
		}
		return nil
	}
}

func (c *Client) logRequest(method, fullURL string, status int, reqID string) {
	if c.Logger != nil {
		c.Logger.Debug("datalix request", "method", method, "url", redact(fullURL), "status", status, "request_id", reqID)
	}
}

// serviceURL builds .../service/{id}[/sub]?token=...
func (c *Client) serviceURL(serviceID, token, sub string) string {
	u := c.BaseURL + "/service/" + url.PathEscape(serviceID)
	if sub != "" {
		u += "/" + sub
	}
	return u + "?token=" + url.QueryEscape(token)
}

func (c *Client) getService(ctx context.Context, serviceID, token, sub string, out any) error {
	return c.doURL(ctx, http.MethodGet, c.serviceURL(serviceID, token, sub), nil, out)
}

// userURL builds .../user/{id}[/sub]?token=...
func (c *Client) userURL(userID, token, sub string) string {
	u := c.BaseURL + "/user/" + url.PathEscape(userID)
	if sub != "" {
		u += "/" + sub
	}
	return u + "?token=" + url.QueryEscape(token)
}

// wait sleeps for d unless ctx is cancelled first.
func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// retryAfter parses a Retry-After header (seconds) or falls back to def.
func retryAfter(h http.Header, def time.Duration) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if secs, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return def
}

// redact strips secrets from a URL before it lands in logs/errors: both the
// "token=" query parameter and the apikey embedded in the /user/apikey/<key>
// path (used by AccountInfo, where the key doubles as the token).
func redact(endpoint string) string {
	const marker = "/user/apikey/"
	if i := strings.Index(endpoint, marker); i >= 0 {
		rest := endpoint[i+len(marker):]
		if q := strings.IndexByte(rest, '?'); q >= 0 {
			endpoint = endpoint[:i+len(marker)] + "***" + rest[q:]
		} else {
			endpoint = endpoint[:i+len(marker)] + "***"
		}
	}
	if before, _, found := strings.Cut(endpoint, "token="); found {
		return before + "token=***"
	}
	return endpoint
}

// redactErr strips secrets from transport-level errors. net/http returns a
// *url.Error whose message embeds the full request URL — including the
// "token=" query parameter — so timeouts/DNS/connection failures would
// otherwise leak the token into logs and user-facing messages. We redact the
// URL in place (the APIError path is already redacted separately).
func redactErr(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		ue.URL = redact(ue.URL)
	}
	return err
}

// --- read endpoints ---

// ServiceDetail returns the full service payload (status, node, billing, ...).
func (c *Client) ServiceDetail(ctx context.Context, serviceID, token string) (*ServiceDetail, error) {
	var d ServiceDetail
	if err := c.getService(ctx, serviceID, token, "", &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// ServiceStatus returns just the current status string (GET …/status). Unlike
// ServiceDetail this is uncached on the bot side, so it reflects live changes.
func (c *Client) ServiceStatus(ctx context.Context, serviceID, token string) (string, error) {
	var r struct {
		Status string `json:"status"`
	}
	if err := c.getService(ctx, serviceID, token, "status", &r); err != nil {
		return "", err
	}
	return r.Status, nil
}

// ServiceIP returns the IP assignment of a service.
func (c *Client) ServiceIP(ctx context.Context, serviceID, token string) (*IPResponse, error) {
	var ip IPResponse
	if err := c.getService(ctx, serviceID, token, "ip", &ip); err != nil {
		return nil, err
	}
	return &ip, nil
}

// PrimaryIP returns the first IPv4 address, falling back to the first IPv6
// (for IPv6-only services), or an error if the service has neither.
func (c *Client) PrimaryIP(ctx context.Context, serviceID, token string) (string, error) {
	ip, err := c.ServiceIP(ctx, serviceID, token)
	if err != nil {
		return "", err
	}
	if len(ip.IPv4) > 0 && ip.IPv4[0].IP != "" {
		return ip.IPv4[0].IP, nil
	}
	if len(ip.IPv6) > 0 && ip.IPv6[0].FirstIP != "" {
		return ip.IPv6[0].FirstIP, nil
	}
	return "", fmt.Errorf("datalix: no IP returned for service %s", serviceID)
}

// LiveData returns real-time CPU/RAM/network stats for a service.
func (c *Client) LiveData(ctx context.Context, serviceID, token string) (*LiveData, error) {
	var d LiveData
	if err := c.getService(ctx, serviceID, token, "livedata", &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// Traffic returns the traffic usage/limit and history for a service.
func (c *Client) Traffic(ctx context.Context, serviceID, token string) (*Traffic, error) {
	var t Traffic
	if err := c.getService(ctx, serviceID, token, "traffic", &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// Incidents returns the DDoS incident log for a service.
func (c *Client) Incidents(ctx context.Context, serviceID, token string) ([]Incident, error) {
	var r IncidentsResponse
	if err := c.getService(ctx, serviceID, token, "incidents", &r); err != nil {
		return nil, err
	}
	return r.Data, nil
}

// ServiceList returns all services visible to the given token.
func (c *Client) ServiceList(ctx context.Context, token string) ([]ServiceSummary, error) {
	u := c.BaseURL + "/service/list?token=" + url.QueryEscape(token)
	var raw json.RawMessage
	if err := c.doURL(ctx, http.MethodGet, u, nil, &raw); err != nil {
		return nil, err
	}
	return decodeList[ServiceSummary](raw)
}

// OSList returns the OS templates installable on a service.
func (c *Client) OSList(ctx context.Context, serviceID, token string) ([]OS, error) {
	var raw json.RawMessage
	if err := c.getService(ctx, serviceID, token, "os", &raw); err != nil {
		return nil, err
	}
	return decodeList[OS](raw)
}

// Backups returns the backups of a service.
func (c *Client) Backups(ctx context.Context, serviceID, token string) ([]Backup, error) {
	var raw json.RawMessage
	if err := c.getService(ctx, serviceID, token, "backup", &raw); err != nil {
		return nil, err
	}
	return decodeList[Backup](raw)
}

// AccountInfo returns account/apikey data. The apikey doubles as the token.
func (c *Client) AccountInfo(ctx context.Context, apiKey string) (*AccountInfo, error) {
	u := c.BaseURL + "/user/apikey/" + url.PathEscape(apiKey) + "?token=" + url.QueryEscape(apiKey)
	var a AccountInfo
	if err := c.doURL(ctx, http.MethodGet, u, nil, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// Invoices returns the account's invoices (GET /user/{id}/invoice/list).
func (c *Client) Invoices(ctx context.Context, token, userID string) ([]Invoice, error) {
	var raw json.RawMessage
	if err := c.doURL(ctx, http.MethodGet, c.userURL(userID, token, "invoice/list"), nil, &raw); err != nil {
		return nil, err
	}
	return decodeList[Invoice](raw)
}

// CreditLog returns the account's credit movements (GET /user/{id}/credit/log).
func (c *Client) CreditLog(ctx context.Context, token, userID string) ([]CreditLogEntry, error) {
	var raw json.RawMessage
	if err := c.doURL(ctx, http.MethodGet, c.userURL(userID, token, "credit/log"), nil, &raw); err != nil {
		return nil, err
	}
	return decodeList[CreditLogEntry](raw)
}

// Orders returns the account's orders (GET /user/{id}/orders).
func (c *Client) Orders(ctx context.Context, token, userID string) ([]Order, error) {
	var raw json.RawMessage
	if err := c.doURL(ctx, http.MethodGet, c.userURL(userID, token, "orders"), nil, &raw); err != nil {
		return nil, err
	}
	return decodeList[Order](raw)
}

// AccountDashboard returns the account dashboard summary (GET /user/{id}/dashboard).
func (c *Client) AccountDashboard(ctx context.Context, token, userID string) (*AccountDashboard, error) {
	var d AccountDashboard
	if err := c.doURL(ctx, http.MethodGet, c.userURL(userID, token, "dashboard"), nil, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// Hardware returns the hardware specification of a service.
func (c *Client) Hardware(ctx context.Context, serviceID, token string) (*Hardware, error) {
	var h Hardware
	if err := c.getService(ctx, serviceID, token, "hardware", &h); err != nil {
		return nil, err
	}
	return &h, nil
}

// SetCPUType sets the CPU type (e.g. "host", "kvm64").
func (c *Client) SetCPUType(ctx context.Context, serviceID, token, cputype string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "cputype"), url.Values{"cputype": {cputype}}, nil)
}

// SetUplink sets the network uplink in Mbit/s.
func (c *Client) SetUplink(ctx context.Context, serviceID, token string, mbit int) error {
	v := strconv.Itoa(mbit)
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "uplink"), url.Values{"uplink": {v}}, nil)
}

// SetUEFI enables or disables UEFI (POST …/uefi/add or …/uefi/remove).
func (c *Client) SetUEFI(ctx context.Context, serviceID, token string, enable bool) error {
	sub := "uefi/remove"
	if enable {
		sub = "uefi/add"
	}
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), nil, nil)
}

// SetTPM enables or disables the TPM (POST …/tpm/add or …/tpm/remove).
func (c *Client) SetTPM(ctx context.Context, serviceID, token string, enable bool) error {
	sub := "tpm/remove"
	if enable {
		sub = "tpm/add"
	}
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), nil, nil)
}

// SetNotify toggles a per-service e-mail notification. kind is "attack" (DDoS)
// or "traffic"; the API reads a status flag (1 = on, 0 = off).
func (c *Client) SetNotify(ctx context.Context, serviceID, token, kind string, enabled bool) error {
	status := "0"
	if enabled {
		status = "1"
	}
	sub := kind + "/notify"
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), url.Values{"status": {status}}, nil)
}

// --- write endpoints ---

// Action performs a power action on a service: start, stop, shutdown,
// restart, ... It returns the raw response body.
func (c *Client) Action(ctx context.Context, serviceID, token, action string) (string, error) {
	var raw json.RawMessage
	if err := c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, action), nil, &raw); err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

// Reinstall reinstalls a service with the given OS template id.
func (c *Client) Reinstall(ctx context.Context, serviceID, token, osID string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "reinstall"), url.Values{"os": {osID}}, nil)
}

// CreateBackup triggers a new backup with the given name (required by the API).
func (c *Client) CreateBackup(ctx context.Context, serviceID, token, name string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "backup"), url.Values{"name": {name}}, nil)
}

// RestoreBackup restores the backup with the given id.
func (c *Client) RestoreBackup(ctx context.Context, serviceID, token, backupID string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "backup/restore"), url.Values{"backup": {backupID}}, nil)
}

// DeleteBackup deletes the backup with the given id.
func (c *Client) DeleteBackup(ctx context.Context, serviceID, token, backupID string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "backup/delete"), url.Values{"backup": {backupID}}, nil)
}

// RenameBackup renames the backup with the given id.
func (c *Client) RenameBackup(ctx context.Context, serviceID, token, backupID, name string) error {
	form := url.Values{"backup": {backupID}, "name": {name}}
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "backup/rename"), form, nil)
}

// LockBackup locks a backup so it is protected from automatic deletion.
func (c *Client) LockBackup(ctx context.Context, serviceID, token, backupID string) error {
	sub := "backup/" + url.PathEscape(backupID) + "/lock"
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), nil, nil)
}

// UnlockBackup unlocks a previously locked backup.
func (c *Client) UnlockBackup(ctx context.Context, serviceID, token, backupID string) error {
	sub := "backup/" + url.PathEscape(backupID) + "/unlock"
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), nil, nil)
}

// CancelPlannedBackup cancels a planned (scheduled) backup for a service.
func (c *Client) CancelPlannedBackup(ctx context.Context, serviceID, token string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "cancelplannedbackup"), nil, nil)
}

// SetRDNS sets the reverse DNS for an IP of a service.
func (c *Client) SetRDNS(ctx context.Context, serviceID, token, ip, hostname string) error {
	sub := "ip/" + url.PathEscape(ip) + "/rdns"
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), url.Values{"rdns": {hostname}}, nil)
}

// Rescue switches the rescue system for a service. The endpoint takes no body;
// the raw response is returned (it may carry a status message or credentials).
// The resulting on/off state is read back from the service detail (Product.Rescue).
func (c *Client) Rescue(ctx context.Context, serviceID, token string) (string, error) {
	var raw json.RawMessage
	if err := c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "rescue"), nil, &raw); err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

// ResetPassword resets the service's root/admin password. The endpoint takes no
// body; the raw response may contain the freshly generated password.
func (c *Client) ResetPassword(ctx context.Context, serviceID, token string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "resetpassword"), nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// SetHostname sets the server's system hostname. With reset=true it restores the
// default hostname instead (reset=1). The API reads $_POST and requires BOTH
// variables to be present — sending only one yields 400 "Fehlende Variable …" —
// so we always send hostname and reset together.
func (c *Client) SetHostname(ctx context.Context, serviceID, token, hostname string, reset bool) error {
	form := url.Values{"hostname": {hostname}, "reset": {"0"}}
	if reset {
		form.Set("hostname", "")
		form.Set("reset", "1")
	}
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "hostname"), form, nil)
}

// Crons returns the cron jobs configured for a service.
func (c *Client) Crons(ctx context.Context, serviceID, token string) ([]CronJob, error) {
	var raw json.RawMessage
	if err := c.getService(ctx, serviceID, token, "cron", &raw); err != nil {
		return nil, err
	}
	return decodeList[CronJob](raw)
}

// CreateCron adds a cron job (name + action/command + cron expression).
func (c *Client) CreateCron(ctx context.Context, serviceID, token, name, action, expression string) error {
	form := url.Values{"name": {name}, "action": {action}, "expression": {expression}}
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "cron"), form, nil)
}

// DeleteCron removes the cron job with the given id.
func (c *Client) DeleteCron(ctx context.Context, serviceID, token, cronID string) error {
	sub := "cron/" + url.PathEscape(cronID) + "/delete"
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), nil, nil)
}

// SSHKeys returns the SSH keys registered for a service.
func (c *Client) SSHKeys(ctx context.Context, serviceID, token string) ([]SSHKey, error) {
	var raw json.RawMessage
	if err := c.getService(ctx, serviceID, token, "sshkeys", &raw); err != nil {
		return nil, err
	}
	return decodeList[SSHKey](raw)
}

// AddSSHKey registers a public key (key text + display name).
func (c *Client) AddSSHKey(ctx context.Context, serviceID, token, key, displayName string) error {
	form := url.Values{"key": {key}, "displayname": {displayName}}
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "sshkeys"), form, nil)
}

// DeleteSSHKey removes the SSH key with the given id (HTTP DELETE).
func (c *Client) DeleteSSHKey(ctx context.Context, serviceID, token, keyID string) error {
	sub := "sshkeys/" + url.PathEscape(keyID)
	return c.doURL(ctx, http.MethodDelete, c.serviceURL(serviceID, token, sub), nil, nil)
}

// CustomISOs returns the custom ISOs registered for a service.
func (c *Client) CustomISOs(ctx context.Context, serviceID, token string) ([]CustomISO, error) {
	var raw json.RawMessage
	if err := c.getService(ctx, serviceID, token, "iso/custom/list", &raw); err != nil {
		return nil, err
	}
	return decodeList[CustomISO](raw)
}

// AddISO registers a custom ISO from a (direct) URL.
func (c *Client) AddISO(ctx context.Context, serviceID, token, isoURL string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "iso/custom"), url.Values{"url": {isoURL}}, nil)
}

// MountISO mounts the custom ISO with the given id.
func (c *Client) MountISO(ctx context.Context, serviceID, token, isoID string) error {
	sub := "iso/custom/" + url.PathEscape(isoID) + "/mount"
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, sub), nil, nil)
}

// UnmountISO ejects the currently mounted ISO (HTTP DELETE on …/iso). This is
// also how a service leaves the rescue system (rescue boots a rescue ISO).
func (c *Client) UnmountISO(ctx context.Context, serviceID, token string) error {
	return c.doURL(ctx, http.MethodDelete, c.serviceURL(serviceID, token, "iso"), nil, nil)
}

// DeleteISO removes the custom ISO with the given id (HTTP DELETE).
func (c *Client) DeleteISO(ctx context.Context, serviceID, token, isoID string) error {
	sub := "iso/custom/" + url.PathEscape(isoID)
	return c.doURL(ctx, http.MethodDelete, c.serviceURL(serviceID, token, sub), nil, nil)
}

// SetName renames the service (its friendly panel name shown in /service/list).
func (c *Client) SetName(ctx context.Context, serviceID, token, name string) error {
	return c.doURL(ctx, http.MethodPost, c.serviceURL(serviceID, token, "name"), url.Values{"name": {name}}, nil)
}

// decodeList accepts either a bare JSON array or a {"data": [...]} envelope,
// matching the inconsistent list responses of the Datalix API.
func decodeList[T any](raw json.RawMessage) ([]T, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil // empty body → empty list
	}
	if trimmed[0] == '[' {
		var out []T
		return out, json.Unmarshal(trimmed, &out)
	}
	var env struct {
		Data []T `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, err
	}
	return env.Data, nil
}
