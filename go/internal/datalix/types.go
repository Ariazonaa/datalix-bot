package datalix

import (
	"encoding/json"
	"strconv"
	"strings"
)

// FlexFloat unmarshals a number that the API may deliver either as a JSON
// number or as a JSON string ("123.45"). The Datalix API is inconsistent here,
// so we accept both forms.
type FlexFloat float64

func (f *FlexFloat) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if s == "" {
			*f = 0
			return nil
		}
		// Tolerate a European decimal comma ("0,50").
		s = strings.Replace(s, ",", ".", 1)
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		*f = FlexFloat(v)
		return nil
	}
	var v float64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*f = FlexFloat(v)
	return nil
}

func (f FlexFloat) Float() float64 { return float64(f) }

// FlexBool unmarshals a flag the API may deliver as bool, number (0/1) or
// string ("true"/"1"). The documented schema types these as numbers but the
// examples show "true", so we accept all three.
type FlexBool bool

func (f *FlexBool) UnmarshalJSON(b []byte) error {
	s := strings.ToLower(strings.Trim(strings.TrimSpace(string(b)), `"`))
	switch s {
	case "", "false", "null", "no":
		*f = false
		return nil
	}
	// Treat any zero number ("0", "0.0", ...) as false, anything else as true.
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		*f = v != 0
		return nil
	}
	*f = true
	return nil
}

func (f FlexBool) Bool() bool { return bool(f) }

// Capabilities is the GET /service/{id} "display" object: per-service feature
// flags. These seven are the ones the API documents; only gate on these (the
// real API also returns undocumented flags, but they can be absent on some
// services, so gating on them risks false negatives).
type Capabilities struct {
	Backup   FlexBool `json:"backup"`   // backups available
	Cron     FlexBool `json:"cron"`     // cron jobs available
	Hardware FlexBool `json:"hardware"` // hardware / reinstall available (also = a real server)
	IP       FlexBool `json:"ip"`       // IP & rDNS management available
	LiveData FlexBool `json:"livedata"` // live stats available
	NoVNC    FlexBool `json:"novnc"`    // noVNC console available
	Traffic  FlexBool `json:"traffic"`  // traffic stats available
}

// Known reports whether any capability flag is set, i.e. whether the display
// object was actually populated. When false, capabilities are indeterminate.
func (c Capabilities) Known() bool {
	return bool(c.Backup || c.Cron || c.Hardware || c.IP || c.LiveData || c.NoVNC || c.Traffic)
}

// ServiceDetail is the payload of GET /service/{id}. The documented schema is
// {display, product, service}; some fields here (node/daysleft/...) come from
// the original scripts and may only be present on the real (undocumented) API.
type ServiceDetail struct {
	Display Capabilities `json:"display"`
	Product struct {
		Status              string   `json:"status"`
		StatusReason        string   `json:"statusreason"`
		Node                string   `json:"node"`
		Location            string   `json:"location"`
		Cluster             string   `json:"cluster"`
		Hostname            string   `json:"hostname"`
		Cores               int      `json:"cores"`  // vCPU count
		Memory              int      `json:"memory"` // RAM in MB
		Disk                int      `json:"disk"`   // disk in MB
		Uplink              int      `json:"uplink"` // network uplink in Mbit/s
		OSType              string   `json:"ostype"` // e.g. "linux"
		TrafficLimitReached int      `json:"trafficlimitreached"`
		PortBlock           int      `json:"portblock"`
		PortUnlockReason    string   `json:"portunlockreason"`
		PlannedMaintenance  int      `json:"plannedmaintenance"`
		Rescue              FlexBool `json:"rescue"`
	} `json:"product"`
	Service struct {
		DaysLeft       FlexFloat `json:"daysleft"`
		ExpireAt       int64     `json:"expire_at"`
		Locked         int       `json:"locked"`
		LockReason     string    `json:"lockreason"`
		Price          FlexFloat `json:"price"`
		ProductDisplay string    `json:"productdisplay"`
	} `json:"service"`
}

// IPResponse is the payload of GET /service/{id}/ip. rDNS is an IPv4 feature
// (IPv4 entries carry an "rdns" field); the "ipv6" array is the subnet
// allocation, while individually-assigned, rDNS-able IPv6 addresses (if any)
// live in "ipv6adresslist".
type IPResponse struct {
	IPv4 []struct {
		IP   string `json:"ip"`
		RDNS string `json:"rdns"`
		GW   string `json:"gw"`
	} `json:"ipv4"`
	IPv6 []struct {
		Subnet  string `json:"subnet"`
		Gateway string `json:"gw"`
		FirstIP string `json:"firstip"`
	} `json:"ipv6"`
	IPv6List []struct {
		IP   string `json:"ip"`
		RDNS string `json:"rdns"`
		Note string `json:"note"`
	} `json:"ipv6adresslist"`
}

// RDNSTargets returns the IPs for which a reverse DNS entry can be set
// (all IPv4 addresses plus individually-assigned IPv6 addresses).
func (r IPResponse) RDNSTargets() []string {
	var out []string
	for _, e := range r.IPv4 {
		if e.IP != "" {
			out = append(out, e.IP)
		}
	}
	for _, e := range r.IPv6List {
		if e.IP != "" {
			out = append(out, e.IP)
		}
	}
	return out
}

// Incident is a single DDoS event from GET /service/{id}/incidents.
type Incident struct {
	CreatedOn string    `json:"created_on"`
	IP        string    `json:"ip"`
	Mbps      FlexFloat `json:"mbps"`
	Pps       FlexFloat `json:"pps"`
	Mode      string    `json:"mode"`
	Method    string    `json:"method"`
}

// IncidentsResponse is the payload of GET /service/{id}/incidents.
type IncidentsResponse struct {
	Data []Incident `json:"data"`
}

// ServiceSummary is one entry of GET /service/list (a bare array of
// ServiceResponse). Status is NOT part of the list payload — fetch the detail
// for that.
type ServiceSummary struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	ProductDisplay string    `json:"productdisplay"`
	Price          FlexFloat `json:"price"`
	ExpireAt       int64     `json:"expire_at"`
}

// Label returns a human-friendly name for the service. When the service has no
// name it falls back to the product type plus a short id so that several
// same-type services stay distinguishable.
func (s ServiceSummary) Label() string {
	if s.Name != "" && s.Name != "null" {
		return s.Name
	}
	short := s.ID
	if len(short) > 8 {
		short = short[:8]
	}
	if s.ProductDisplay != "" {
		return s.ProductDisplay + " (" + short + ")"
	}
	return s.ID
}

// OS is one installable OS template from GET /service/{id}/os.
type OS struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayname"` // e.g. "Debian 12"
	Type        string `json:"type"`        // e.g. "linux"
	Sort        int    `json:"sort"`        // display order
}

// Label returns the human-friendly OS name (falls back to the id).
func (o OS) Label() string {
	if o.DisplayName != "" {
		return o.DisplayName
	}
	return o.ID
}

// Backup is one backup entry from GET /service/{id}/backup. Restore and delete
// key by ID, not by the display name.
type Backup struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayname"`
	BackupName  string `json:"backupname"`
	CreatedOn   string `json:"created_on"`
	Locked      int    `json:"locked"`
}

// Label returns a human-friendly name for the backup.
func (b Backup) Label() string {
	switch {
	case b.DisplayName != "":
		return b.DisplayName
	case b.BackupName != "":
		return b.BackupName
	default:
		return b.ID
	}
}

// LiveData is the payload of GET /service/{id}/livedata (real-time stats).
type LiveData struct {
	CPU    FlexFloat `json:"cpu"`    // fraction of allocated CPU (0..1 -> %)
	Memory int64     `json:"mem"`    // RAM used, bytes
	NetIn  int64     `json:"netin"`  // cumulative bytes in
	NetOut int64     `json:"netout"` // cumulative bytes out
}

// TrafficPoint is one in/out sample (values in MB).
type TrafficPoint struct {
	Date string    `json:"date"`
	In   FlexFloat `json:"in"`
	Out  FlexFloat `json:"out"`
}

// Traffic is the payload of GET /service/{id}/traffic.
type Traffic struct {
	Max        FlexFloat `json:"max"`        // limit, TB
	Current    FlexFloat `json:"current"`    // used, GB (German decimal comma)
	Percentage FlexFloat `json:"percentage"` // used percent
	History    struct {
		Last30Days []TrafficPoint `json:"last30days"`
		Months     []TrafficPoint `json:"months"`
	} `json:"history"`
}

// CronJob is one entry of GET /service/{id}/cron. The live list shape isn't in
// the spec, so the field names mirror the documented POST body (name/action/
// expression); absent fields decode to "" and are simply not rendered.
type CronJob struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Action     string `json:"action"`     // command/action to run
	Expression string `json:"expression"` // cron schedule, e.g. "0 4 * * *"
}

// Label returns a human-friendly name for the cron job (falls back to the id).
func (c CronJob) Label() string {
	switch {
	case c.Name != "":
		return c.Name
	case c.Action != "":
		return c.Action
	default:
		return c.ID
	}
}

// SSHKey is one entry of GET /service/{id}/sshkeys (shape mirrors the POST body
// key/displayname; fingerprint is rendered only when the API includes it).
type SSHKey struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayname"`
	Key         string `json:"key"`
	Fingerprint string `json:"fingerprint"`
}

// Label returns a human-friendly name for the SSH key (falls back to the id).
func (k SSHKey) Label() string {
	if k.DisplayName != "" {
		return k.DisplayName
	}
	return k.ID
}

// CustomISO is one entry of GET /service/{id}/iso/custom/list.
type CustomISO struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayname"`
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Mounted     FlexBool `json:"mounted"`
}

// Label returns a human-friendly name for the ISO (falls back to the id).
func (c CustomISO) Label() string {
	switch {
	case c.DisplayName != "":
		return c.DisplayName
	case c.Name != "":
		return c.Name
	default:
		return c.ID
	}
}

// Hardware is the payload of GET /service/{id}/hardware. EditCPUType, TPM and
// UEFI are 0/1 flags; Traffic is the included traffic (TB).
type Hardware struct {
	Cores          int    `json:"cores"`
	Memory         int    `json:"memory"` // MB
	Disk           int    `json:"disk"`   // MB
	ExtraDisk      int    `json:"extradisk"`
	Uplink         int    `json:"uplink"` // Mbit/s
	CPUType        string `json:"cputype"`
	Hostname       string `json:"hostname"`
	EditCPUType    int    `json:"editcputype"` // 1 = CPU type is changeable
	StorageType    string `json:"storagetype"`
	Traffic        int    `json:"traffic"` // included traffic, TB
	TPM            int    `json:"tpm"`     // 1 = TPM enabled
	UEFI           int    `json:"uefi"`    // 1 = UEFI enabled
	DDoSProtection string `json:"ddosprotection"`
}

// AccountInfo is the payload of GET /user/apikey/{key}. The top-level id is the
// API key; UserInfo.ID is the account id needed for the /user/{id}/… endpoints.
type AccountInfo struct {
	ID            string `json:"id"`            // api key id
	Requests      int64  `json:"requests"`      // total API calls made with this key
	Requests200   int64  `json:"requests200"`   // of those, successful
	RequestsOther int64  `json:"requestsother"` // of those, non-2xx
	UserInfo      struct {
		ID         string    `json:"id"` // account id → /user/{id}/…
		Username   string    `json:"username"`
		Email      string    `json:"email"`
		Credit     FlexFloat `json:"credit"`
		SupportPIN string    `json:"supportpin"`
		Lang       string    `json:"lang"`
		DiscordID  string    `json:"discordid"`
		CreatedOn  int64     `json:"created_on"`
	} `json:"userInfo"`
}

// Invoice is one entry of GET /user/{id}/invoice/list.
type Invoice struct {
	ID            string    `json:"id"`
	InvoiceNumber string    `json:"invoiceNumber"`
	Header        string    `json:"header"`
	Sum           FlexFloat `json:"sum"`
	Status        int       `json:"status"` // 1 = paid
	Create        string    `json:"create"` // "15:04:05 02.01.2006"
}

// CreditLogEntry is one entry of GET /user/{id}/credit/log. Change is the
// (positive) amount; Type carries the sign ("-" debit, "+" credit).
type CreditLogEntry struct {
	ID        string    `json:"id"`
	Change    FlexFloat `json:"change"`
	Type      string    `json:"type"`
	Display   string    `json:"display"`
	CreatedOn int64     `json:"created_on"`
}

// Order is one entry of GET /user/{id}/orders.
type Order struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"` // e.g. "kvmServerPacket"
	Price     FlexFloat `json:"price"`
	Status    int       `json:"status"`
	Paid      int       `json:"paid"`
	ServiceID string    `json:"serviceid"`
	CreatedOn int64     `json:"created_on"`
}

// AccountDashboard is the payload of GET /user/{id}/dashboard.
type AccountDashboard struct {
	Credit       FlexFloat `json:"credit"`
	SupportPIN   string    `json:"supportpin"`
	OrderCount   int       `json:"orderCount"`
	ProductCount int       `json:"productCount"`
	Activity     []struct {
		Icon string `json:"icon"`
		Text string `json:"text"` // contains HTML
		Time string `json:"time"`
	} `json:"activity"`
}
