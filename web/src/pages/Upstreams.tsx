import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Braces,
  CheckCircle2,
  CircleSlash,
  Clock,
  DownloadCloud,
  FileText,
  Globe,
  KeyRound,
  ListChecks,
  Pencil,
  Plus,
  RadioTower,
  RefreshCw,
  Server,
  Trash2,
  Zap,
} from "lucide-react";
import { api } from "../lib/api";
import type {
  Adapter,
  APIAuthConfig,
  APIStatus,
  ProxyNode,
  TestUpstreamResult,
  Upstream,
} from "../lib/types";
import {
  Badge,
  CopyButton,
  EmptyState,
  ErrorBanner,
  Field,
  LoadingBlock,
  Modal,
  PageHeader,
  Toggle,
  useConfirm,
} from "../components/ui";
import {
  formatBytes,
  formatLabel,
  formatQuota,
  relativeTime,
  truncateMiddle,
} from "../lib/format";
import { useToast } from "../context/ToastContext";

const OK_API_CONFIG: APIAuthConfig = {
  preset: "okyun",
  login_url: "https://live.xn--fiqs8s96v5tnx40a.net/ur/ok/auth/login",
  refresh_url: "https://live.xn--fiqs8s96v5tnx40a.net/ur/ok/auth/refresh",
  config_url: "https://live.xn--fiqs8s96v5tnx40a.net/ur/ok/configuration",
  me_url: "https://live.xn--fiqs8s96v5tnx40a.net/ur/ok/me",
  login_body: {
    email: "{{email}}",
    password: "{{password}}",
    client_id: "{{client_id}}",
    device_name: "{{device_name}}",
  },
  refresh_body: { refresh_token: "{{refresh_token}}" },
  login_headers: { "User-Agent": "OK-Client", Accept: "application/json" },
  refresh_headers: { "User-Agent": "OK-Client", Accept: "application/json" },
  config_headers: { "User-Agent": "OK-Client", Accept: "application/json", app: "1.2.7" },
  me_headers: { "User-Agent": "OK-Client", Accept: "application/json" },
  content_path: "data.content",
  format_path: "data.format",
  sha256_path: "data.sha256",
  access_token_path: "data.access_token",
  refresh_token_path: "data.refresh_token",
  expires_in_path: "data.expires_in",
  refresh_expires_at_path: "data.refresh_expires_at",
  token_type_path: "data.token_type",
  client_id: "okyun-windows",
  device_name: "Windows",
  idempotency: true,
  verify_content: true,
  quota_info_node: true,
};

const OK_API_CONFIG_TEXT = JSON.stringify(OK_API_CONFIG, null, 2);

interface FormState {
  id?: number;
  name: string;
  source: "url" | "content" | "api";
  url: string;
  fallbackText: string;
  content: string;
  format: string;
  adapterId: number | null;
  enabled: boolean;
  userAgent: string;
  headersText: string;
  proxyUrl: string;
  insecure: boolean;
  refreshMinutes: number;
  notes: string;
  sortOrder: number;
  apiPreset: string;
  apiConfigText: string;
  apiEmail: string;
  apiPassword: string;
  apiRefreshToken: string;
  apiStatus?: APIStatus | null;
}

const emptyForm: FormState = {
  name: "",
  source: "url",
  url: "",
  fallbackText: "",
  content: "",
  format: "auto",
  adapterId: null,
  enabled: true,
  userAgent: "",
  headersText: "",
  proxyUrl: "",
  insecure: false,
  refreshMinutes: 60,
  notes: "",
  sortOrder: 0,
  apiPreset: "okyun",
  apiConfigText: OK_API_CONFIG_TEXT,
  apiEmail: "",
  apiPassword: "",
  apiRefreshToken: "",
  apiStatus: null,
};

function formFromUpstream(u: Upstream): FormState {
  return {
    id: u.id,
    name: u.name,
    source: u.source,
    url: u.url,
    fallbackText: (u.fallback_urls || []).join("\n"),
    content: u.content || "",
    format: u.format,
    adapterId: u.adapter_id,
    enabled: u.enabled,
    userAgent: u.user_agent || "",
    headersText: Object.entries(u.headers || {})
      .map(([k, v]) => `${k}: ${v}`)
      .join("\n"),
    proxyUrl: u.proxy_url || "",
    insecure: u.insecure,
    refreshMinutes: Math.max(0, Math.round((u.refresh_interval || 0) / 60)),
    notes: u.notes || "",
    sortOrder: u.sort_order || 0,
    apiPreset: u.api_config?.preset || "custom",
    apiConfigText: JSON.stringify(u.api_config || OK_API_CONFIG, null, 2),
    apiEmail: "",
    apiPassword: "",
    apiRefreshToken: "",
    apiStatus: u.api_status || null,
  };
}

function parseHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean)
    .forEach((line) => {
      const idx = line.indexOf(":");
      if (idx > 0) out[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
    });
  return out;
}

function payloadFromForm(form: FormState) {
  let apiConfig: APIAuthConfig | null = null;
  if (form.source === "api") {
    apiConfig = JSON.parse(form.apiConfigText) as APIAuthConfig;
  }
  return {
    name: form.name.trim(),
    source: form.source,
    url: form.url.trim(),
    fallback_urls: form.fallbackText
      .split("\n")
      .map((v) => v.trim())
      .filter(Boolean),
    content: form.content,
    format: form.format,
    adapter_id: form.adapterId || null,
    enabled: form.enabled,
    user_agent: form.userAgent,
    headers: parseHeaders(form.headersText),
    proxy_url: form.proxyUrl,
    insecure: form.insecure,
    refresh_interval: Math.max(0, Math.round(form.refreshMinutes)) * 60,
    sort_order: form.sortOrder,
    notes: form.notes,
    api_config: apiConfig,
    api_credentials: {
      email: form.apiEmail.trim(),
      password: form.apiPassword,
      refresh_token: form.apiRefreshToken.trim(),
    },
    upstream_id: form.id ?? 0,
  };
}

export function UpstreamsPage() {
  const [items, setItems] = useState<Upstream[]>([]);
  const [adapters, setAdapters] = useState<Adapter[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [formOpen, setFormOpen] = useState(false);
  const [form, setForm] = useState<FormState>(emptyForm);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<TestUpstreamResult | null>(null);
  const [testError, setTestError] = useState("");
  const [busyIds, setBusyIds] = useState<Set<number>>(new Set());
  const [refreshingAll, setRefreshingAll] = useState(false);
  const [nodesFor, setNodesFor] = useState<Upstream | null>(null);
  const [nodes, setNodes] = useState<ProxyNode[]>([]);
  const [nodesLoading, setNodesLoading] = useState(false);
  const [nodesError, setNodesError] = useState("");
  const toast = useToast();
  const confirm = useConfirm();

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError("");
    try {
      const [upstreams, adapterList] = await Promise.all([
        api.get<{ items: Upstream[] }>("/upstreams"),
        api.get<{ items: Adapter[] }>("/adapters"),
      ]);
      setItems(upstreams.items);
      setAdapters(adapterList.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const openCreate = () => {
    setForm({ ...emptyForm });
    setTestResult(null);
    setTestError("");
    setFormOpen(true);
  };

  const openEdit = (u: Upstream) => {
    setForm(formFromUpstream(u));
    setTestResult(null);
    setTestError("");
    setFormOpen(true);
  };

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const save = async () => {
    if (!form.name.trim()) {
      toast.error("请填写上游名称");
      return;
    }
    if (form.source === "url" && !form.url.trim()) {
      toast.error("请填写订阅地址");
      return;
    }
    if (form.source === "content" && !form.content.trim()) {
      toast.error("请粘贴订阅内容");
      return;
    }
    if (form.source === "api") {
      try {
        JSON.parse(form.apiConfigText);
      } catch {
        toast.error("API 配置 JSON 格式不正确");
        return;
      }
      const hasSaved =
        Boolean(form.apiStatus?.has_password) || Boolean(form.apiStatus?.has_refresh_token);
      if (!(form.apiEmail && form.apiPassword) && !form.apiRefreshToken && !hasSaved) {
        toast.error("请填写登录邮箱/密码，或提供 refresh token");
        return;
      }
    }
    if (form.format === "custom" && !form.adapterId) {
      toast.error("自定义格式需要选择适配器");
      return;
    }
    setSaving(true);
    try {
      const payload = payloadFromForm(form);
      let saved: Upstream;
      if (form.id) {
        saved = await api.put<Upstream>(`/upstreams/${form.id}`, payload);
        if (saved.last_error) toast.error(`已保存，但刷新失败：${saved.last_error}`);
        else toast.success("上游已更新");
      } else {
        saved = await api.post<Upstream>("/upstreams", payload);
        if (saved.last_error) toast.error(`已创建，但首次抓取失败：${saved.last_error}`);
        else toast.success("上游已创建并完成首次抓取");
      }
      setFormOpen(false);
      await load();
      // URL-backed upstreams refresh asynchronously; poll once so the node
      // count appears without a manual reload.
      window.setTimeout(() => void load(true), 2500);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  const test = async () => {
    setTesting(true);
    setTestError("");
    setTestResult(null);
    if (form.source === "api") {
      try {
        JSON.parse(form.apiConfigText);
      } catch {
        setTestError("API 配置 JSON 格式不正确");
        setTesting(false);
        return;
      }
    }
    try {
      const result = await api.post<TestUpstreamResult>("/upstreams/test", payloadFromForm(form));
      setTestResult(result);
    } catch (err) {
      setTestError(err instanceof Error ? err.message : "测试失败");
    } finally {
      setTesting(false);
    }
  };

  const refresh = async (u: Upstream) => {
    setBusyIds((prev) => new Set(prev).add(u.id));
    try {
      const result = await api.post<{ node_count: number; format: string; not_modified: boolean }>(
        `/upstreams/${u.id}/refresh`,
      );
      toast.success(
        result.not_modified
          ? `${u.name} 无变化（304），使用缓存`
          : `${u.name} 刷新完成 · ${result.node_count} 个节点 · ${result.format}`,
      );
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "刷新失败");
      await load();
    } finally {
      setBusyIds((prev) => {
        const next = new Set(prev);
        next.delete(u.id);
        return next;
      });
    }
  };

  const refreshAll = async () => {
    setRefreshingAll(true);
    try {
      const result = await api.post<{ errors: { upstream_id: number; error: string }[] }>("/refresh-all");
      if (result.errors.length === 0) toast.success("全部上游刷新完成");
      else toast.error(`${result.errors.length} 个上游刷新失败，请查看卡片状态`);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "刷新失败");
    } finally {
      setRefreshingAll(false);
    }
  };

  const remove = async (u: Upstream) => {
    if (
      !(await confirm({
        title: "删除上游？",
        message: `将删除「${u.name}」及其节点缓存。已引用它的订阅组会自动移除该上游。`,
        confirmLabel: "删除",
        danger: true,
      }))
    )
      return;
    try {
      await api.del(`/upstreams/${u.id}`);
      toast.success("已删除");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败");
    }
  };

  const toggleEnabled = async (u: Upstream) => {
    try {
      await api.put(`/upstreams/${u.id}`, {
        ...payloadFromForm(formFromUpstream(u)),
        enabled: !u.enabled,
      });
      toast.success(u.enabled ? "已停用" : "已启用");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败");
    }
  };

  const openNodes = async (u: Upstream) => {
    setNodesFor(u);
    setNodesLoading(true);
    setNodesError("");
    setNodes([]);
    try {
      const result = await api.get<{ nodes: ProxyNode[]; last_error: string }>(`/upstreams/${u.id}/nodes`);
      setNodes(result.nodes || []);
      if (result.last_error) setNodesError(result.last_error);
    } catch (err) {
      setNodesError(err instanceof Error ? err.message : "加载失败");
    } finally {
      setNodesLoading(false);
    }
  };

  const activeAdapters = useMemo(() => adapters.filter((a) => a.enabled), [adapters]);
  const enabledCount = items.filter((u) => u.enabled).length;
  const totalNodes = items.reduce((sum, u) => (u.enabled ? sum + u.node_count : sum), 0);

  if (loading && items.length === 0) {
    return (
      <>
        <PageHeader title="上游订阅" />
        <LoadingBlock label="正在加载上游列表…" />
      </>
    );
  }

  return (
    <div className="page">
      <PageHeader
        title="上游订阅"
        subtitle="抓取、解析并缓存你购买的机场订阅"
        actions={
          <>
            <button className="btn btn-ghost" onClick={refreshAll} disabled={refreshingAll || items.length === 0}>
              <RefreshCw size={15} />
              {refreshingAll ? "刷新中…" : "全部刷新"}
            </button>
            <button className="btn btn-primary" onClick={openCreate}>
              <Plus size={16} />
              添加上游
            </button>
          </>
        }
      />

      <div className="mini-stats">
        <div>
          <RadioTower size={16} />
          <span>{items.length} 个上游</span>
        </div>
        <div>
          <CheckCircle2 size={16} />
          <span>{enabledCount} 个启用</span>
        </div>
        <div>
          <Server size={16} />
          <span>{totalNodes} 个节点</span>
        </div>
        <div>
          <Braces size={16} />
          <span>{activeAdapters.length} 个自定义适配器</span>
        </div>
      </div>

      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {items.length === 0 ? (
        <div className="panel">
          <EmptyState
            icon={<RadioTower size={26} />}
            title="还没有上游订阅"
            description="填一个机场订阅地址，或直接把下载好的订阅文件内容粘进来。SubHub 会自动识别格式并缓存节点。"
            action={
              <button className="btn btn-primary" onClick={openCreate}>
                <Plus size={16} />
                添加上游
              </button>
            }
          />
        </div>
      ) : (
        <div className="upstream-grid">
          {items.map((u) => {
            const busy = busyIds.has(u.id);
            const healthy = u.enabled && !u.last_error;
            return (
              <article className={`upstream-card ${!u.enabled ? "is-disabled" : ""}`} key={u.id}>
                <div className="upstream-card-top">
                  <div className="upstream-title">
                    <span className={`status-dot ${healthy ? "ok" : u.enabled ? "warn" : "off"}`} />
                    <div>
                      <h3>{u.name}</h3>
                      <span className="upstream-url">
                        {u.source === "content" ? (
                          <>
                            <FileText size={12} /> 手动内容
                          </>
                        ) : u.source === "api" ? (
                          <>
                            <KeyRound size={12} /> API 登录
                            {u.api_status?.email_masked ? ` · ${u.api_status.email_masked}` : ""}
                          </>
                        ) : (
                          <>
                            <Globe size={12} /> {truncateMiddle(u.url, 34, 12)}
                          </>
                        )}
                      </span>
                    </div>
                  </div>
                  <div className="upstream-badges">
                    <Badge tone={u.format === "custom" ? "purple" : "blue"}>
                      {u.format === "custom" ? "自定义" : formatLabel(u.format)}
                    </Badge>
                    {u.source === "api" ? <Badge tone="purple">API</Badge> : null}
                    {!u.enabled ? <Badge tone="gray">停用</Badge> : null}
                  </div>
                </div>

                <div className="upstream-stats">
                  <div>
                    <span>节点</span>
                    <strong>{u.node_count}</strong>
                  </div>
                  <div>
                    <span>识别格式</span>
                    <strong>{formatLabel(u.last_format || "—")}</strong>
                  </div>
                  <div>
                    <span>刷新间隔</span>
                    <strong>{u.refresh_interval ? `${Math.round(u.refresh_interval / 60)} 分钟` : "手动"}</strong>
                  </div>
                  <div>
                    <span>最近抓取</span>
                    <strong>{relativeTime(u.last_fetched_at)}</strong>
                  </div>
                </div>

                {u.source === "api" && u.api_status ? (
                  <div className="api-status-strip">
                    <KeyRound size={13} />
                    <span>
                      {u.api_status.quota
                        ? `${u.api_status.quota.plan || "套餐"}${
                            u.api_status.quota.remaining_bytes != null
                              ? ` · 剩余 ${formatQuota(u.api_status.quota.remaining_bytes)}${
                                  u.api_status.quota.quota_bytes
                                    ? ` / ${formatQuota(u.api_status.quota.quota_bytes)}`
                                    : ""
                                }`
                              : ""
                          }`
                        : u.api_status.has_password
                          ? "已保存账号密码"
                          : "已保存 refresh token"}
                    </span>
                    {u.api_status.token_expires_at ? (
                      <em>token {relativeTime(u.api_status.token_expires_at)}</em>
                    ) : null}
                  </div>
                ) : null}

                {u.last_error ? (
                  <div className="upstream-error">
                    <AlertTriangle size={14} />
                    <span title={u.last_error}>{u.last_error}</span>
                  </div>
                ) : (
                  <div className="upstream-ok">
                    <CheckCircle2 size={14} /> 抓取正常，节点缓存可用于转换
                  </div>
                )}

                <div className="upstream-actions">
                  <button className="btn btn-sm btn-ghost" onClick={() => openNodes(u)}>
                    <ListChecks size={14} />
                    查看节点
                  </button>
                  <button className="btn btn-sm btn-ghost" onClick={() => void refresh(u)} disabled={busy}>
                    <RefreshCw size={14} className={busy ? "spin" : ""} />
                    {busy ? "刷新中" : "刷新"}
                  </button>
                  <button className="btn btn-sm btn-ghost" onClick={() => openEdit(u)}>
                    <Pencil size={14} />
                    编辑
                  </button>
                  <div className="spacer" />
                  <button
                    className="icon-btn"
                    title={u.enabled ? "停用" : "启用"}
                    onClick={() => void toggleEnabled(u)}
                  >
                    {u.enabled ? <CircleSlash size={16} /> : <Zap size={16} />}
                  </button>
                  <button className="icon-btn danger" title="删除" onClick={() => void remove(u)}>
                    <Trash2 size={16} />
                  </button>
                </div>
              </article>
            );
          })}
        </div>
      )}

      <div className="info-strip">
        <Clock size={15} />
        <span>
          上游默认每小时自动刷新；抓取失败时会保留最后一次成功的节点缓存，转换不会立刻失效。
        </span>
      </div>

      <Modal
        open={formOpen}
        onClose={() => setFormOpen(false)}
        title={form.id ? "编辑上游订阅" : "添加上游订阅"}
        subtitle="支持地址抓取或直接粘贴内容，保存后会自动刷新一次。"
        width="xl"
        footer={
          <>
            <button className="btn btn-ghost" onClick={test} disabled={testing}>
              <DownloadCloud size={15} />
              {testing ? "测试中…" : "抓取并测试解析"}
            </button>
            <div className="spacer" />
            <button className="btn btn-ghost" onClick={() => setFormOpen(false)}>
              取消
            </button>
            <button className="btn btn-primary" onClick={save} disabled={saving}>
              {saving ? "保存中…" : "保存"}
            </button>
          </>
        }
      >
        <div className="form-grid">
          <Field label="上游名称" required>
            <input
              className="input"
              value={form.name}
              placeholder="例如：某某机场 · 主力"
              onChange={(e) => set("name", e.target.value)}
            />
          </Field>
          <Field label="刷新间隔（分钟）" hint="0 表示只手动刷新">
            <input
              className="input"
              type="number"
              min={0}
              value={form.refreshMinutes}
              onChange={(e) => set("refreshMinutes", Number(e.target.value))}
            />
          </Field>

          <div className="field field-wide">
            <span className="field-label">订阅来源</span>
            <div className="segmented">
              <button
                type="button"
                className={form.source === "url" ? "is-active" : ""}
                onClick={() => set("source", "url")}
              >
                <Globe size={14} /> 远程地址
              </button>
              <button
                type="button"
                className={form.source === "content" ? "is-active" : ""}
                onClick={() => set("source", "content")}
              >
                <FileText size={14} /> 手动内容
              </button>
              <button
                type="button"
                className={form.source === "api" ? "is-active" : ""}
                onClick={() => {
                  set("source", "api");
                  if (!form.apiConfigText.trim()) set("apiConfigText", OK_API_CONFIG_TEXT);
                }}
              >
                <KeyRound size={14} /> API 登录
              </button>
            </div>
          </div>

          {form.source === "api" ? (
            <>
              <div className="api-status-strip field-wide">
                <KeyRound size={14} />
                <span>
                  {form.apiStatus?.email_masked
                    ? `已保存：${form.apiStatus.email_masked}`
                    : "首次添加请输入客户端账号（凭据会加密保存）"}
                </span>
                {form.apiStatus?.quota ? (
                  <em>
                    {form.apiStatus.quota.plan || "套餐"}
                    {form.apiStatus.quota.remaining_bytes != null
                      ? ` · 剩余 ${formatQuota(form.apiStatus.quota.remaining_bytes)}`
                      : ""}
                  </em>
                ) : null}
              </div>
              <Field label="API 预设" hint="OK 云会填入登录/刷新/配置/用量地址与请求头。">
                <select
                  className="input"
                  value={form.apiPreset}
                  onChange={(e) => {
                    const preset = e.target.value;
                    set("apiPreset", preset);
                    if (preset === "okyun") {
                      set("apiConfigText", OK_API_CONFIG_TEXT);
                    } else {
                      try {
                        const parsed = JSON.parse(form.apiConfigText) as APIAuthConfig;
                        set("apiConfigText", JSON.stringify({ ...parsed, preset: "custom" }, null, 2));
                      } catch {
                        // Keep the text as-is; the user can fix the JSON manually.
                      }
                    }
                  }}
                >
                  <option value="okyun">OK 云（OK-Client）</option>
                  <option value="custom">自定义 API</option>
                </select>
              </Field>
              <Field label="登录邮箱">
                <input
                  className="input"
                  value={form.apiEmail}
                  placeholder={form.apiStatus?.email_masked || "user@example.com"}
                  onChange={(e) => set("apiEmail", e.target.value)}
                />
              </Field>
              <Field label="登录密码" hint="留空保留已保存密码。">
                <input
                  className="input"
                  type="password"
                  value={form.apiPassword}
                  placeholder={form.apiStatus?.has_password ? "已保存，留空不修改" : "密码"}
                  onChange={(e) => set("apiPassword", e.target.value)}
                />
              </Field>
              <Field label="Refresh token" hint="可选，会被轮换。建议用邮箱/密码；单独用 token 时请勿在未保存状态下测试。">
                <input
                  className="input mono"
                  value={form.apiRefreshToken}
                  placeholder={form.apiStatus?.has_refresh_token ? "已保存，留空不修改" : "pr_..."}
                  onChange={(e) => set("apiRefreshToken", e.target.value)}
                />
              </Field>
              <Field
                label="API 配置 JSON"
                wide
                hint="自动登录、刷新、取节点与用量的声明式配置。OK 预设已填好，一般不需要改。"
              >
                <textarea
                  className="input textarea mono"
                  rows={12}
                  value={form.apiConfigText}
                  onChange={(e) => set("apiConfigText", e.target.value)}
                />
              </Field>
            </>
          ) : form.source === "url" ? (
            <>
              <Field label="订阅地址" required wide hint="支持 http(s)，可以带机场要求的查询参数。">
                <input
                  className="input mono"
                  value={form.url}
                  placeholder="https://example.com/api/v1/client/subscribe?token=..."
                  onChange={(e) => set("url", e.target.value)}
                />
              </Field>
              <Field label="备用地址" wide hint="每行一个。主地址失败时按顺序尝试。">
                <textarea
                  className="input textarea mono"
                  rows={3}
                  value={form.fallbackText}
                  placeholder="https://backup.example.com/sub/..."
                  onChange={(e) => set("fallbackText", e.target.value)}
                />
              </Field>
            </>
          ) : (
            <Field label="订阅内容" required wide hint="直接粘贴 Clash YAML、Base64 订阅或 JSON。">
              <textarea
                className="input textarea mono"
                rows={9}
                value={form.content}
                placeholder="proxies:&#10;  - name: ..."
                onChange={(e) => set("content", e.target.value)}
              />
            </Field>
          )}

          <Field label="格式" hint="不确定就选自动。">
            <select className="input" value={form.format} onChange={(e) => set("format", e.target.value)}>
              <option value="auto">自动识别</option>
              <option value="clash">Clash YAML</option>
              <option value="base64">Base64 订阅</option>
              <option value="uri">URI 列表</option>
              <option value="singbox">sing-box JSON</option>
              <option value="v2ray">V2Ray JSON</option>
              <option value="surge">Surge 配置</option>
              <option value="ssd">SSD (ssd://)</option>
              <option value="sip008">SIP008 / SS JSON</option>
              <option value="custom">自定义 JS 适配器</option>
            </select>
          </Field>
          <Field label="自定义适配器" hint={activeAdapters.length ? "仅自定义格式使用。" : "还没有适配器，可以去「格式适配器」创建。"}>
            <select
              className="input"
              value={form.adapterId ?? ""}
              onChange={(e) => {
                const value = e.target.value ? Number(e.target.value) : null;
                set("adapterId", value);
                if (value) set("format", "custom");
              }}
            >
              <option value="">不使用</option>
              {activeAdapters.map((a) => (
                <option value={a.id} key={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
          </Field>

          {form.source !== "api" ? (
            <Field label="自定义 User-Agent" hint="留空使用全局默认 UA；有些机场按 UA 返回不同格式。">
              <input
                className="input mono"
                value={form.userAgent}
                placeholder="clash-verge/v2.0.0"
                onChange={(e) => set("userAgent", e.target.value)}
              />
            </Field>
          ) : null}
          <Field label="抓取代理" hint="例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080。">
            <input
              className="input mono"
              value={form.proxyUrl}
              placeholder="留空使用全局设置"
              onChange={(e) => set("proxyUrl", e.target.value)}
            />
          </Field>

          {form.source !== "api" ? (
            <Field label="请求头" hint="每行 Key: Value，可覆盖 UA。" wide>
              <textarea
                className="input textarea mono"
                rows={3}
                value={form.headersText}
                placeholder="Authorization: Bearer ..."
                onChange={(e) => set("headersText", e.target.value)}
              />
            </Field>
          ) : null}

          <Field label="备注" wide>
            <input
              className="input"
              value={form.notes}
              placeholder="可选，例如到期日、机场客服等"
              onChange={(e) => set("notes", e.target.value)}
            />
          </Field>

          <div className="field-inline field-wide">
            <Toggle checked={form.enabled} onChange={(v) => set("enabled", v)} label="启用该上游" />
            <Toggle
              checked={form.insecure}
              onChange={(v) => set("insecure", v)}
              label="跳过 TLS 证书校验（仅排障时）"
            />
          </div>
        </div>

        {testError ? <div className="form-error">{testError}</div> : null}
        {testing ? <LoadingBlock label="正在抓取并解析…" /> : null}
        {testResult ? (
          <div className="test-result">
            <div className="test-result-head">
              <Badge tone="green" dot>
                解析成功
              </Badge>
              <span>
                {testResult.count} 个节点 · {formatLabel(testResult.format)} · {formatBytes(testResult.bytes)}
              </span>
            </div>
            <div className="node-preview">
              {testResult.nodes.slice(0, 6).map((n, idx) => (
                <div className="node-preview-row" key={`${n.name}-${idx}`}>
                  <Badge tone="blue">{n.type.toUpperCase()}</Badge>
                  <strong>{n.name}</strong>
                  <span className="mono">
                    {n.server}:{n.port}
                  </span>
                  <span>{n.network || "tcp"}{n.tls ? " · TLS" : ""}</span>
                </div>
              ))}
              {testResult.count > 6 ? (
                <div className="node-preview-more">还有 {testResult.count - 6} 个节点…</div>
              ) : null}
            </div>
          </div>
        ) : null}
      </Modal>

      <Modal
        open={Boolean(nodesFor)}
        onClose={() => setNodesFor(null)}
        title={nodesFor ? `节点预览 · ${nodesFor.name}` : "节点预览"}
        subtitle={nodesFor ? `${nodesFor.node_count} 个缓存节点，最多展示 1000 条` : undefined}
        width="xl"
      >
        {nodesLoading ? <LoadingBlock /> : null}
        {nodesError ? <div className="form-error">{nodesError}</div> : null}
        {!nodesLoading && nodes.length === 0 ? (
          <EmptyState
            icon={<Server size={24} />}
            title="没有节点缓存"
            description="回到列表刷新这个上游，或检查格式与地址。"
          />
        ) : null}
        {nodes.length > 0 ? (
          <div className="table-wrap">
            <table className="table compact">
              <thead>
                <tr>
                  <th>类型</th>
                  <th>名称</th>
                  <th>服务器</th>
                  <th>端口</th>
                  <th>传输</th>
                  <th>TLS / SNI</th>
                </tr>
              </thead>
              <tbody>
                {nodes.slice(0, 1000).map((n, idx) => (
                  <tr key={`${n.name}-${n.server}-${idx}`}>
                    <td>
                      <Badge tone="blue">{n.type.toUpperCase()}</Badge>
                    </td>
                    <td className="cell-strong">{n.name}</td>
                    <td className="mono">{n.server}</td>
                    <td className="mono">{n.port}</td>
                    <td>{n.network || "tcp"}</td>
                    <td className="muted">
                      {n.tls ? "TLS" : "—"} {n.sni ? `· ${n.sni}` : ""}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
        {nodesFor ? (
          <div className="modal-foot-inline">
            <CopyButton value={nodesFor.url} label="复制上游地址" />
            <button className="btn btn-ghost" onClick={() => void refresh(nodesFor)} disabled={busyIds.has(nodesFor.id)}>
              <RefreshCw size={14} />
              重新抓取
            </button>
          </div>
        ) : null}
      </Modal>
    </div>
  );
}
