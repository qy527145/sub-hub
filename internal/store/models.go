package store

import "time"

// AdminUser is a panel login account. SubHub is designed for a single
// operator, but the schema keeps room for more accounts.
type AdminUser struct {
	ID                 int64     `json:"id"`
	Username           string    `json:"username"`
	PasswordHash       string    `json:"-"`
	MustChangePassword bool      `json:"must_change_password"`
	CreatedAt          time.Time `json:"created_at"`
}

type Upstream struct {
	ID               int64             `json:"id"`
	Name             string            `json:"name"`
	URL              string            `json:"url"`
	FallbackURLs     []string          `json:"fallback_urls"`
	Source           string            `json:"source"` // url | content
	Content          string            `json:"content"`
	Format           string            `json:"format"` // auto | clash | base64 | uri | singbox | v2ray | surge | custom
	AdapterID        *int64            `json:"adapter_id"`
	Enabled          bool              `json:"enabled"`
	UserAgent        string            `json:"user_agent"`
	Headers          map[string]string `json:"headers"`
	ProxyURL         string            `json:"proxy_url"`
	Insecure         bool              `json:"insecure"`
	RefreshInterval  int               `json:"refresh_interval"` // seconds, 0 disables auto refresh
	SortOrder        int               `json:"sort_order"`
	Notes            string            `json:"notes"`
	CacheBody        string            `json:"-"`
	CacheContentType string            `json:"-"`
	CacheETag        string            `json:"-"`
	CacheLastMod     string            `json:"-"`
	CacheNodes       string            `json:"-"`
	NodeCount        int               `json:"node_count"`
	LastFetchedAt    *time.Time        `json:"last_fetched_at"`
	LastError        string            `json:"last_error"`
	LastStatus       int               `json:"last_status"`
	LastFormat       string            `json:"last_format"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`

	APIConfig  APIAuthConfig `json:"api_config,omitempty"`
	APIStatus  APIStatus     `json:"api_status,omitempty"`
	APISecrets string        `json:"-"`
}

// Adapter is a runtime parser written in JavaScript. It is the escape hatch
// for airports whose subscription format is not one of the built-in parsers.
type Adapter struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	Script      string    `json:"script"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type RenameRule struct {
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
}

type Profile struct {
	ID             int64        `json:"id"`
	Name           string       `json:"name"`
	Slug           string       `json:"slug"`
	Description    string       `json:"description"`
	UpstreamIDs    []int64      `json:"upstream_ids"`
	IncludeRegex   string       `json:"include_regex"`
	ExcludeRegex   string       `json:"exclude_regex"`
	IncludeTypes   []string     `json:"include_types"`
	ExcludeTypes   []string     `json:"exclude_types"`
	RenameRules    []RenameRule `json:"rename_rules"`
	Prefix         string       `json:"prefix"`
	Dedupe         bool         `json:"dedupe"`
	Target         string       `json:"target"` // auto | clash | base64 | singbox | uri | surge | clash-provider
	Token          string       `json:"token"`
	Enabled        bool         `json:"enabled"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
	UpstreamCount  int          `json:"upstream_count"`
	NodeCount      int          `json:"node_count"` // cached count of selected upstream nodes
	RecipientCount int          `json:"recipient_count"`
	SubURL         string       `json:"sub_url,omitempty"`
}

type Recipient struct {
	ID             int64      `json:"id"`
	ProfileID      int64      `json:"profile_id"`
	ProfileName    string     `json:"profile_name"`
	Name           string     `json:"name"`
	Token          string     `json:"token"`
	ReportKey      string     `json:"report_key"`
	Enabled        bool       `json:"enabled"`
	QuotaBytes     int64      `json:"quota_bytes"`
	UsedBytes      int64      `json:"used_bytes"`
	ResetPeriod    string     `json:"reset_period"` // none | daily | weekly | monthly
	LastResetAt    time.Time  `json:"last_reset_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	Note           string     `json:"note"`
	AccessCount    int64      `json:"access_count"`
	DeliveredBytes int64      `json:"delivered_bytes"`
	LastAccessAt   *time.Time `json:"last_access_at"`
	LastIP         string     `json:"last_ip"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (r Recipient) Expired(now time.Time) bool {
	return r.ExpiresAt != nil && !r.ExpiresAt.After(now)
}

func (r Recipient) QuotaExceeded() bool {
	return r.QuotaBytes > 0 && r.UsedBytes >= r.QuotaBytes
}

func (r Recipient) RemainingBytes() int64 {
	if r.QuotaBytes <= 0 {
		return -1
	}
	remaining := r.QuotaBytes - r.UsedBytes
	if remaining < 0 {
		return 0
	}
	return remaining
}

// ResetDue reports whether the recipient's rolling quota window has rolled
// over. Windows are evaluated in UTC to keep behaviour deterministic across
// deployments.
func (r Recipient) ResetDue(now time.Time) bool {
	if r.QuotaBytes <= 0 || r.ResetPeriod == "" || r.ResetPeriod == "none" {
		return false
	}
	now = now.UTC()
	last := r.LastResetAt.UTC()
	if last.IsZero() {
		return true
	}
	switch r.ResetPeriod {
	case "daily":
		return now.Format("2006-01-02") != last.Format("2006-01-02")
	case "weekly":
		ny, nw := now.ISOWeek()
		ly, lw := last.ISOWeek()
		return ny != ly || nw != lw
	case "monthly":
		return now.Year() != last.Year() || now.Month() != last.Month()
	default:
		return false
	}
}

type Plan struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	PriceCents   int64     `json:"price_cents"`
	Currency     string    `json:"currency"`
	QuotaBytes   int64     `json:"quota_bytes"`
	DurationDays int       `json:"duration_days"`
	ResetPeriod  string    `json:"reset_period"`
	Description  string    `json:"description"`
	Enabled      bool      `json:"enabled"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Order struct {
	ID            int64      `json:"id"`
	RecipientID   int64      `json:"recipient_id"`
	RecipientName string     `json:"recipient_name"`
	PlanID        *int64     `json:"plan_id"`
	PlanName      string     `json:"plan_name"`
	AmountCents   int64      `json:"amount_cents"`
	Currency      string     `json:"currency"`
	Status        string     `json:"status"` // paid | refunded | pending
	Note          string     `json:"note"`
	CreatedAt     time.Time  `json:"created_at"`
	PaidAt        *time.Time `json:"paid_at"`
}

type AccessLog struct {
	ID            int64     `json:"id"`
	RecipientID   *int64    `json:"recipient_id"`
	RecipientName string    `json:"recipient_name"`
	ProfileID     int64     `json:"profile_id"`
	ProfileName   string    `json:"profile_name"`
	IP            string    `json:"ip"`
	UserAgent     string    `json:"user_agent"`
	Format        string    `json:"format"`
	Status        int       `json:"status"`
	Bytes         int64     `json:"bytes"`
	CreatedAt     time.Time `json:"created_at"`
}

type TrafficReport struct {
	ID            int64     `json:"id"`
	RecipientID   int64     `json:"recipient_id"`
	RecipientName string    `json:"recipient_name"`
	UploadBytes   int64     `json:"upload_bytes"`
	DownloadBytes int64     `json:"download_bytes"`
	Source        string    `json:"source"`
	CreatedAt     time.Time `json:"created_at"`
}

type DailyUsage struct {
	Day            string `json:"day"`
	TrafficBytes   int64  `json:"traffic_bytes"`
	DeliveredBytes int64  `json:"delivered_bytes"`
	Requests       int64  `json:"requests"`
}

type DashboardStats struct {
	Upstreams         int   `json:"upstreams"`
	UpstreamsHealthy  int   `json:"upstreams_healthy"`
	Nodes             int   `json:"nodes"`
	Profiles          int   `json:"profiles"`
	Recipients        int   `json:"recipients"`
	RecipientsActive  int   `json:"recipients_active"`
	TrafficTotal      int64 `json:"traffic_total"`
	TrafficToday      int64 `json:"traffic_today"`
	DeliveredTotal    int64 `json:"delivered_total"`
	RevenueCents      int64 `json:"revenue_cents"`
	RecipientsBlocked int   `json:"recipients_blocked"`
}

type TopRecipient struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	ProfileName string `json:"profile_name"`
	UsedBytes   int64  `json:"used_bytes"`
	QuotaBytes  int64  `json:"quota_bytes"`
}

type UpstreamHealth struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Enabled       bool       `json:"enabled"`
	NodeCount     int        `json:"node_count"`
	LastFetchedAt *time.Time `json:"last_fetched_at"`
	LastError     string     `json:"last_error"`
	LastStatus    int        `json:"last_status"`
}

type Dashboard struct {
	Stats        DashboardStats   `json:"stats"`
	Daily        []DailyUsage     `json:"daily"`
	RecentAccess []AccessLog      `json:"recent_access"`
	Top          []TopRecipient   `json:"top_recipients"`
	Alerts       []Recipient      `json:"quota_alerts"`
	Upstreams    []UpstreamHealth `json:"upstreams"`
}

// Page is a small pagination envelope used by list endpoints.
type Page[T any] struct {
	Items  []T   `json:"items"`
	Total  int64 `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}
