package store

import "time"

// APIAuthConfig describes how to obtain a token and then fetch a node
// configuration from a client-style API. Credentials and tokens live in an
// encrypted blob and are never part of this structure.
type APIAuthConfig struct {
	Preset               string            `json:"preset,omitempty"` // okyun | custom
	LoginURL             string            `json:"login_url,omitempty"`
	RefreshURL           string            `json:"refresh_url,omitempty"`
	ConfigURL            string            `json:"config_url,omitempty"`
	MeURL                string            `json:"me_url,omitempty"`
	LoginBody            map[string]string `json:"login_body,omitempty"`
	RefreshBody          map[string]string `json:"refresh_body,omitempty"`
	LoginHeaders         map[string]string `json:"login_headers,omitempty"`
	RefreshHeaders       map[string]string `json:"refresh_headers,omitempty"`
	ConfigHeaders        map[string]string `json:"config_headers,omitempty"`
	MeHeaders            map[string]string `json:"me_headers,omitempty"`
	ContentPath          string            `json:"content_path,omitempty"`
	FormatPath           string            `json:"format_path,omitempty"`
	SHA256Path           string            `json:"sha256_path,omitempty"`
	AccessTokenPath      string            `json:"access_token_path,omitempty"`
	RefreshTokenPath     string            `json:"refresh_token_path,omitempty"`
	ExpiresInPath        string            `json:"expires_in_path,omitempty"`
	ExpiresAtPath        string            `json:"expires_at_path,omitempty"`
	RefreshExpiresAtPath string            `json:"refresh_expires_at_path,omitempty"`
	TokenTypePath        string            `json:"token_type_path,omitempty"`
	ClientID             string            `json:"client_id,omitempty"`
	DeviceName           string            `json:"device_name,omitempty"`
	Idempotency          bool              `json:"idempotency,omitempty"`
	VerifyContent        bool              `json:"verify_content,omitempty"`
	QuotaInfoNode        bool              `json:"quota_info_node,omitempty"`
}

// APICredentials is write-only form input.
type APICredentials struct {
	Email        string `json:"email,omitempty"`
	Password     string `json:"password,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
}

// APISecrets is the encrypted payload persisted for an API upstream.
type APISecrets struct {
	Email            string `json:"email,omitempty"`
	Password         string `json:"password,omitempty"`
	RefreshToken     string `json:"refresh_token,omitempty"`
	AccessToken      string `json:"access_token,omitempty"`
	AccessExpiresAt  int64  `json:"access_expires_at,omitempty"`
	RefreshExpiresAt int64  `json:"refresh_expires_at,omitempty"`
	UpdatedAt        string `json:"updated_at,omitempty"`
}

type APIQuota struct {
	Plan           string     `json:"plan,omitempty"`
	QuotaBytes     int64      `json:"quota_bytes,omitempty"`
	RemainingBytes int64      `json:"remaining_bytes,omitempty"`
	UsedBytes      int64      `json:"used_bytes,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	ResetAt        *time.Time `json:"reset_at,omitempty"`
	CheckedAt      *time.Time `json:"checked_at,omitempty"`
	RemainingKnown bool       `json:"remaining_known,omitempty"`
}

type APIStatus struct {
	EmailMasked      string     `json:"email_masked,omitempty"`
	HasPassword      bool       `json:"has_password,omitempty"`
	HasRefreshToken  bool       `json:"has_refresh_token,omitempty"`
	TokenExpiresAt   *time.Time `json:"token_expires_at,omitempty"`
	RefreshExpiresAt *time.Time `json:"refresh_expires_at,omitempty"`
	LastLoginAt      *time.Time `json:"last_login_at,omitempty"`
	Quota            *APIQuota  `json:"quota,omitempty"`
}

func (s APISecrets) HasLogin() bool {
	return s.Email != "" && s.Password != ""
}
