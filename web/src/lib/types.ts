export interface User {
  id: number;
  username: string;
  must_change_password: boolean;
  created_at: string;
}

export interface APIAuthConfig {
  preset?: string;
  login_url?: string;
  refresh_url?: string;
  config_url?: string;
  me_url?: string;
  login_body?: Record<string, string>;
  refresh_body?: Record<string, string>;
  login_headers?: Record<string, string>;
  refresh_headers?: Record<string, string>;
  config_headers?: Record<string, string>;
  me_headers?: Record<string, string>;
  content_path?: string;
  format_path?: string;
  sha256_path?: string;
  access_token_path?: string;
  refresh_token_path?: string;
  expires_in_path?: string;
  expires_at_path?: string;
  refresh_expires_at_path?: string;
  token_type_path?: string;
  client_id?: string;
  device_name?: string;
  idempotency?: boolean;
  verify_content?: boolean;
  quota_info_node?: boolean;
}

export interface APIQuota {
  plan?: string;
  quota_bytes?: number;
  remaining_bytes?: number;
  used_bytes?: number;
  expires_at?: string | null;
  checked_at?: string | null;
}

export interface APIStatus {
  email_masked?: string;
  has_password?: boolean;
  has_refresh_token?: boolean;
  token_expires_at?: string | null;
  refresh_expires_at?: string | null;
  last_login_at?: string | null;
  quota?: APIQuota | null;
}

export interface Upstream {
  id: number;
  name: string;
  url: string;
  fallback_urls: string[];
  source: "url" | "content" | "api";
  content: string;
  format: string;
  adapter_id: number | null;
  enabled: boolean;
  user_agent: string;
  headers: Record<string, string>;
  proxy_url: string;
  insecure: boolean;
  refresh_interval: number;
  sort_order: number;
  notes: string;
  node_count: number;
  last_fetched_at: string | null;
  last_error: string;
  last_status: number;
  last_format: string;
  created_at: string;
  updated_at: string;
  api_config?: APIAuthConfig;
  api_status?: APIStatus;
}

export interface ProxyNode {
  type: string;
  name: string;
  server: string;
  port: number;
  uuid?: string;
  password?: string;
  cipher?: string;
  username?: string;
  alter_id?: number;
  network?: string;
  tls?: boolean;
  sni?: string;
  host?: string;
  path?: string;
  service_name?: string;
  flow?: string;
  security?: string;
  public_key?: string;
  short_id?: string;
  fingerprint?: string;
  skip_cert_verify?: boolean;
  udp?: boolean;
  plugin?: string;
  plugin_opts?: Record<string, string>;
  alpn?: string[];
  obfs?: string;
  obfs_password?: string;
  up_mbps?: number;
  down_mbps?: number;
  congestion?: string;
  udp_relay_mode?: string;
  raw_uri?: string;
  info?: boolean;
  source?: string;
  upstream_id?: number;
  upstream_name?: string;
}

export interface Adapter {
  id: number;
  name: string;
  slug: string;
  description: string;
  script: string;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface RenameRule {
  pattern: string;
  replacement: string;
}

export interface Profile {
  id: number;
  name: string;
  slug: string;
  description: string;
  upstream_ids: number[];
  include_regex: string;
  exclude_regex: string;
  include_types: string[];
  exclude_types: string[];
  rename_rules: RenameRule[];
  prefix: string;
  dedupe: boolean;
  target: string;
  token: string;
  enabled: boolean;
  created_at: string;
  updated_at: string;
  upstream_count: number;
  node_count: number;
  recipient_count: number;
  sub_url?: string;
}

export interface Recipient {
  id: number;
  profile_id: number;
  profile_name: string;
  name: string;
  token: string;
  report_key: string;
  enabled: boolean;
  quota_bytes: number;
  used_bytes: number;
  reset_period: string;
  last_reset_at: string;
  expires_at: string | null;
  note: string;
  access_count: number;
  delivered_bytes: number;
  last_access_at: string | null;
  last_ip: string;
  created_at: string;
  updated_at: string;
  status: "active" | "disabled" | "expired" | "quota_exceeded";
  usage_percent: number;
  sub_url: string;
  report_url: string;
}

export interface Plan {
  id: number;
  name: string;
  price_cents: number;
  currency: string;
  quota_bytes: number;
  duration_days: number;
  reset_period: string;
  description: string;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface Order {
  id: number;
  recipient_id: number;
  recipient_name: string;
  plan_id: number | null;
  plan_name: string;
  amount_cents: number;
  currency: string;
  status: "paid" | "refunded" | "pending";
  note: string;
  created_at: string;
  paid_at: string | null;
}

export interface AccessLog {
  id: number;
  recipient_id: number | null;
  recipient_name: string;
  profile_id: number;
  profile_name: string;
  ip: string;
  user_agent: string;
  format: string;
  status: number;
  bytes: number;
  created_at: string;
}

export interface TrafficReport {
  id: number;
  recipient_id: number;
  recipient_name: string;
  upload_bytes: number;
  download_bytes: number;
  source: string;
  created_at: string;
}

export interface DailyUsage {
  day: string;
  traffic_bytes: number;
  delivered_bytes: number;
  requests: number;
}

export interface DashboardStats {
  upstreams: number;
  upstreams_healthy: number;
  nodes: number;
  profiles: number;
  recipients: number;
  recipients_active: number;
  traffic_total: number;
  traffic_today: number;
  delivered_total: number;
  revenue_cents: number;
  recipients_blocked: number;
}

export interface TopRecipient {
  id: number;
  name: string;
  profile_name: string;
  used_bytes: number;
  quota_bytes: number;
}

export interface UpstreamHealth {
  id: number;
  name: string;
  enabled: boolean;
  node_count: number;
  last_fetched_at: string | null;
  last_error: string;
  last_status: number;
}

export interface Dashboard {
  stats: DashboardStats;
  daily: DailyUsage[];
  recent_access: AccessLog[];
  top_recipients: TopRecipient[];
  quota_alerts: Recipient[];
  upstreams: UpstreamHealth[];
}

export interface Page<T> {
  items: T[];
  total: number;
  limit: number;
  offset: number;
}

export interface SettingsPayload {
  settings: Record<string, string>;
  version?: string;
  sub_base?: string;
  server_time?: string;
}

export interface PreviewResult {
  nodes: ProxyNode[];
  content: string;
  content_type: string;
  extension: string;
  target: string;
  filename: string;
  warnings: string[];
  upstreams: number;
  node_count: number;
  truncated: boolean;
  generated_at: string;
}

export interface TestUpstreamResult {
  nodes: ProxyNode[];
  count: number;
  format: string;
  status: number;
  bytes: number;
}

export interface UsageResponse {
  items: DailyUsage[];
  days: number;
}

export interface AuthPayload {
  user: User;
  site_name: string;
  version?: string;
}
