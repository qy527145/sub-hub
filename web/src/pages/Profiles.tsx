import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Check,
  ExternalLink,
  Eye,
  Filter,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  SlidersHorizontal,
  Trash2,
  Users,
  Waypoints,
} from "lucide-react";
import { api } from "../lib/api";
import type { PreviewResult, Profile, ProxyNode, RenameRule, Upstream } from "../lib/types";
import {
  Badge,
  CopyButton,
  EmptyState,
  ErrorBanner,
  Field,
  LoadingBlock,
  Modal,
  PageHeader,
  QrCodeButton,
  Tabs,
  Toggle,
  useConfirm,
} from "../components/ui";
import { formatDateTime, formatLabel, truncateMiddle } from "../lib/format";
import { useToast } from "../context/ToastContext";

const NODE_TYPES = ["ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "tuic", "socks5", "http"];

const TARGETS = [
  { value: "auto", label: "自动（按客户端 UA）" },
  { value: "clash", label: "Clash / Clash Meta YAML" },
  { value: "singbox", label: "sing-box JSON" },
  { value: "base64", label: "Base64 通用订阅" },
  { value: "uri", label: "明文 URI 列表" },
  { value: "surge", label: "Surge 配置" },
  { value: "clash-provider", label: "Clash Provider（仅节点）" },
];

interface FormState {
  id?: number;
  name: string;
  slug: string;
  description: string;
  upstreamIds: number[];
  includeRegex: string;
  excludeRegex: string;
  includeTypes: string[];
  excludeTypes: string[];
  renameRules: RenameRule[];
  prefix: string;
  dedupe: boolean;
  target: string;
  enabled: boolean;
}

const emptyForm: FormState = {
  name: "",
  slug: "",
  description: "",
  upstreamIds: [],
  includeRegex: "",
  excludeRegex: "",
  includeTypes: [],
  excludeTypes: [],
  renameRules: [],
  prefix: "",
  dedupe: true,
  target: "auto",
  enabled: true,
};

function formFromProfile(p: Profile): FormState {
  return {
    id: p.id,
    name: p.name,
    slug: p.slug,
    description: p.description,
    upstreamIds: p.upstream_ids || [],
    includeRegex: p.include_regex,
    excludeRegex: p.exclude_regex,
    includeTypes: p.include_types || [],
    excludeTypes: p.exclude_types || [],
    renameRules: p.rename_rules || [],
    prefix: p.prefix,
    dedupe: p.dedupe,
    target: p.target,
    enabled: p.enabled,
  };
}

export function ProfilesPage() {
  const [items, setItems] = useState<Profile[]>([]);
  const [upstreams, setUpstreams] = useState<Upstream[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<FormState>(emptyForm);
  const [saving, setSaving] = useState(false);
  const [previewTarget, setPreviewTarget] = useState("clash");
  const [preview, setPreview] = useState<PreviewResult | null>(null);
  const [previewError, setPreviewError] = useState("");
  const [previewing, setPreviewing] = useState(false);
  const [previewTab, setPreviewTab] = useState<"nodes" | "content">("nodes");
  const [rotating, setRotating] = useState(false);
  const toast = useToast();
  const confirm = useConfirm();

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [profiles, ups] = await Promise.all([
        api.get<{ items: Profile[] }>("/profiles"),
        api.get<{ items: Upstream[] }>("/upstreams"),
      ]);
      setItems(profiles.items);
      setUpstreams(ups.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const upstreamMap = useMemo(() => new Map(upstreams.map((u) => [u.id, u])), [upstreams]);

  const openCreate = () => {
    setForm({ ...emptyForm });
    setPreview(null);
    setPreviewError("");
    setPreviewTarget("clash");
    setOpen(true);
  };

  const openEdit = (p: Profile) => {
    const next = formFromProfile(p);
    setForm(next);
    setPreview(null);
    setPreviewError("");
    setPreviewTarget(p.target === "auto" ? "clash" : p.target);
    setOpen(true);
  };

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const toggleListValue = (key: "upstreamIds" | "includeTypes" | "excludeTypes", value: number | string) => {
    setForm((prev) => {
      const list = prev[key] as (number | string)[];
      const next = list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
      return { ...prev, [key]: next } as FormState;
    });
  };

  const save = async () => {
    if (!form.name.trim()) {
      toast.error("请填写订阅组名称");
      return;
    }
    setSaving(true);
    try {
      const payload = {
        name: form.name.trim(),
        slug: form.slug.trim(),
        description: form.description,
        upstream_ids: form.upstreamIds,
        include_regex: form.includeRegex,
        exclude_regex: form.excludeRegex,
        include_types: form.includeTypes,
        exclude_types: form.excludeTypes,
        rename_rules: form.renameRules,
        prefix: form.prefix,
        dedupe: form.dedupe,
        target: form.target,
        enabled: form.enabled,
      };
      if (form.id) {
        await api.put(`/profiles/${form.id}`, payload);
        toast.success("订阅组已更新");
      } else {
        await api.post("/profiles", payload);
        toast.success("订阅组已创建");
      }
      setOpen(false);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  const runPreview = async () => {
    if (!form.id) {
      setPreviewError("请先保存订阅组，再生成预览。");
      return;
    }
    setPreviewing(true);
    setPreviewError("");
    setPreview(null);
    try {
      const result = await api.post<PreviewResult>(`/profiles/${form.id}/preview`, {
        target: previewTarget,
        user_agent: "subhub-preview",
      });
      setPreview(result);
    } catch (err) {
      setPreviewError(err instanceof Error ? err.message : "预览失败");
    } finally {
      setPreviewing(false);
    }
  };

  const remove = async (p: Profile) => {
    if (
      !(await confirm({
        title: "删除订阅组？",
        message: `将删除「${p.name}」。如果还有接收者绑定它，需要先删除接收者。`,
        confirmLabel: "删除",
        danger: true,
      }))
    )
      return;
    try {
      await api.del(`/profiles/${p.id}`);
      toast.success("已删除");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败");
    }
  };

  const rotate = async (p: Profile) => {
    if (
      !(await confirm({
        title: "更换个人订阅链接？",
        message: "旧的所有者订阅链接会立即失效；接收者链接不受影响。",
        confirmLabel: "更换链接",
        danger: true,
      }))
    )
      return;
    setRotating(true);
    try {
      await api.post(`/profiles/${p.id}/rotate-token`);
      toast.success("订阅链接已更换");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败");
    } finally {
      setRotating(false);
    }
  };

  const addRenameRule = () => {
    set("renameRules", [...form.renameRules, { pattern: "", replacement: "" }]);
  };

  if (loading && items.length === 0) {
    return (
      <>
        <PageHeader title="订阅转换" />
        <LoadingBlock label="正在加载订阅组…" />
      </>
    );
  }

  return (
    <div className="page">
      <PageHeader
        title="订阅转换"
        subtitle="组合上游、过滤节点并生成多格式订阅"
        actions={
          <button className="btn btn-primary" onClick={openCreate}>
            <Plus size={16} />
            新建订阅组
          </button>
        }
      />

      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {items.length === 0 ? (
        <div className="panel">
          <EmptyState
            icon={<SlidersHorizontal size={26} />}
            title="还没有订阅组"
            description="订阅组决定「哪些上游的哪些节点」以哪种格式输出。你可以创建多个，分别用于自用和分发给不同人群。"
            action={
              <button className="btn btn-primary" onClick={openCreate}>
                <Plus size={16} />
                新建订阅组
              </button>
            }
          />
        </div>
      ) : (
        <div className="profile-grid">
          {items.map((p) => {
            const selected = p.upstream_ids.length
              ? p.upstream_ids.map((id) => upstreamMap.get(id)).filter(Boolean)
              : upstreams.filter((u) => u.enabled);
            return (
              <article className={`profile-card ${p.enabled ? "" : "is-disabled"}`} key={p.id}>
                <div className="profile-top">
                  <div>
                    <div className="profile-title-row">
                      <h3>{p.name}</h3>
                      {p.enabled ? null : <Badge tone="gray">停用</Badge>}
                    </div>
                    <p>{p.description || "未填写描述"}</p>
                  </div>
                  <Badge tone={p.target === "auto" ? "purple" : "blue"}>{formatLabel(p.target)}</Badge>
                </div>

                <div className="profile-metrics">
                  <div>
                    <Waypoints size={15} />
                    <span>
                      <strong>{p.node_count}</strong> 源节点
                    </span>
                  </div>
                  <div>
                    <Users size={15} />
                    <span>
                      <strong>{p.recipient_count}</strong> 接收者
                    </span>
                  </div>
                  <div>
                    <Filter size={15} />
                    <span>
                      <strong>{p.upstream_ids.length || selected.length}</strong> 上游
                    </span>
                  </div>
                </div>

                <div className="chip-row">
                  {selected.slice(0, 4).map((u) => (
                    <span className="chip" key={u!.id}>
                      {u!.name}
                    </span>
                  ))}
                  {selected.length > 4 ? <span className="chip">+{selected.length - 4}</span> : null}
                  {selected.length === 0 ? <span className="chip muted">尚未选择上游</span> : null}
                </div>

                <div className="sub-link-box">
                  <span className="mono">{truncateMiddle(p.sub_url || "", 32, 10)}</span>
                  <CopyButton value={p.sub_url || ""} compact label="复制个人订阅" />
                  {p.sub_url ? (
                    <QrCodeButton
                      value={p.sub_url}
                      name={p.name}
                      label="显示订阅二维码"
                      subtitle={`${p.name} · ${p.node_count} 个源节点`}
                    />
                  ) : null}
                  <a
                    className="icon-btn"
                    href={`${p.sub_url}?view=info`}
                    target="_blank"
                    rel="noreferrer"
                    title="打开订阅信息页"
                  >
                    <ExternalLink size={15} />
                  </a>
                </div>

                <div className="profile-actions">
                  <button className="btn btn-sm btn-ghost" onClick={() => openEdit(p)}>
                    <Pencil size={14} />
                    编辑
                  </button>
                  <button className="btn btn-sm btn-ghost" onClick={() => void rotate(p)} disabled={rotating}>
                    <RotateCw size={14} />
                    换链接
                  </button>
                  <div className="spacer" />
                  <button className="icon-btn danger" title="删除" onClick={() => void remove(p)}>
                    <Trash2 size={16} />
                  </button>
                </div>
              </article>
            );
          })}
        </div>
      )}

      <div className="info-strip">
        <SlidersHorizontal size={15} />
        <span>
          所有者链接（个人订阅）不受额度限制；把订阅组分给他人时，在「分发与计量」中创建接收者，每个接收者都有独立 token。
        </span>
      </div>

      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={form.id ? "编辑订阅组" : "新建订阅组"}
        subtitle="决定上游组合、过滤规则与输出格式。"
        width="xl"
        footer={
          <>
            <button className="btn btn-ghost" onClick={runPreview} disabled={previewing}>
              <Eye size={15} />
              {previewing ? "生成中…" : "预览输出"}
            </button>
            <div className="spacer" />
            <button className="btn btn-ghost" onClick={() => setOpen(false)}>
              取消
            </button>
            <button className="btn btn-primary" onClick={save} disabled={saving}>
              {saving ? "保存中…" : "保存"}
            </button>
          </>
        }
      >
        <div className="editor-layout">
          <div className="form-stack">
            <div className="form-grid">
              <Field label="名称" required>
                <input
                  className="input"
                  value={form.name}
                  placeholder="例如：自用 · 全量节点"
                  onChange={(e) => set("name", e.target.value)}
                />
              </Field>
              <Field label="Slug" hint="用于标识，留空自动生成。">
                <input
                  className="input mono"
                  value={form.slug}
                  placeholder="self-use"
                  onChange={(e) => set("slug", e.target.value)}
                />
              </Field>
              <Field label="描述" wide>
                <input
                  className="input"
                  value={form.description}
                  placeholder="这个订阅组给谁用、包含什么"
                  onChange={(e) => set("description", e.target.value)}
                />
              </Field>
              <Field label="默认输出格式">
                <select className="input" value={form.target} onChange={(e) => set("target", e.target.value)}>
                  {TARGETS.map((t) => (
                    <option value={t.value} key={t.value}>
                      {t.label}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="节点名前缀" hint="可选，例如「HK · 」。">
                <input
                  className="input"
                  value={form.prefix}
                  placeholder="留空不添加"
                  onChange={(e) => set("prefix", e.target.value)}
                />
              </Field>
            </div>

            <div className="field">
              <span className="field-label">上游来源</span>
              <p className="field-hint">不勾选任何上游时，使用全部已启用的上游。</p>
              <div className="check-grid">
                {upstreams.map((u) => {
                  const checked = form.upstreamIds.includes(u.id);
                  return (
                    <label className={`check-card ${checked ? "is-checked" : ""}`} key={u.id}>
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => toggleListValue("upstreamIds", u.id)}
                      />
                      <span className="check-indicator">{checked ? <Check size={13} /> : null}</span>
                      <span className="check-text">
                        <strong>{u.name}</strong>
                        <em>
                          {u.node_count} 节点 · {u.enabled ? "启用" : "停用"}
                        </em>
                      </span>
                    </label>
                  );
                })}
              </div>
            </div>

            <div className="form-grid">
              <Field label="节点名包含正则" hint="留空不限制；例如 HK|香港。">
                <input
                  className="input mono"
                  value={form.includeRegex}
                  placeholder="HK|香港"
                  onChange={(e) => set("includeRegex", e.target.value)}
                />
              </Field>
              <Field label="节点名排除正则">
                <input
                  className="input mono"
                  value={form.excludeRegex}
                  placeholder="过期|剩余|官网"
                  onChange={(e) => set("excludeRegex", e.target.value)}
                />
              </Field>
            </div>

            <div className="form-grid">
              <div className="field">
                <span className="field-label">只保留类型</span>
                <div className="type-pills">
                  {NODE_TYPES.map((t) => (
                    <button
                      type="button"
                      key={t}
                      className={`type-pill ${form.includeTypes.includes(t) ? "is-on" : ""}`}
                      onClick={() => toggleListValue("includeTypes", t)}
                    >
                      {t}
                    </button>
                  ))}
                </div>
              </div>
              <div className="field">
                <span className="field-label">排除类型</span>
                <div className="type-pills">
                  {NODE_TYPES.map((t) => (
                    <button
                      type="button"
                      key={t}
                      className={`type-pill exclude ${form.excludeTypes.includes(t) ? "is-on" : ""}`}
                      onClick={() => toggleListValue("excludeTypes", t)}
                    >
                      {t}
                    </button>
                  ))}
                </div>
              </div>
            </div>

            <div className="field">
              <div className="field-label-row">
                <span className="field-label">重命名规则</span>
                <button className="btn btn-sm btn-ghost" onClick={addRenameRule} type="button">
                  <Plus size={13} />
                  添加规则
                </button>
              </div>
              <p className="field-hint">正则替换，按顺序应用。留空则不添加。</p>
              {form.renameRules.length === 0 ? (
                <div className="soft-empty small">暂无重命名规则</div>
              ) : (
                <div className="rename-list">
                  {form.renameRules.map((rule, idx) => (
                    <div className="rename-row" key={idx}>
                      <input
                        className="input mono"
                        value={rule.pattern}
                        placeholder="匹配正则，如 ^\[.*?\]"
                        onChange={(e) => {
                          const next = [...form.renameRules];
                          next[idx] = { ...next[idx], pattern: e.target.value };
                          set("renameRules", next);
                        }}
                      />
                      <input
                        className="input mono"
                        value={rule.replacement}
                        placeholder="替换为"
                        onChange={(e) => {
                          const next = [...form.renameRules];
                          next[idx] = { ...next[idx], replacement: e.target.value };
                          set("renameRules", next);
                        }}
                      />
                      <button
                        className="icon-btn danger"
                        type="button"
                        onClick={() => set("renameRules", form.renameRules.filter((_, i) => i !== idx))}
                      >
                        <Trash2 size={15} />
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>

            <div className="field-inline">
              <Toggle checked={form.dedupe} onChange={(v) => set("dedupe", v)} label="按服务器与凭据去重" />
              <Toggle checked={form.enabled} onChange={(v) => set("enabled", v)} label="启用该订阅组" />
            </div>
          </div>

          <aside className="preview-pane">
            <div className="preview-head">
              <div>
                <h4>输出预览</h4>
                <p>{form.id ? "基于已保存的配置生成" : "保存后可生成预览"}</p>
              </div>
              <select
                className="input input-sm"
                value={previewTarget}
                onChange={(e) => setPreviewTarget(e.target.value)}
              >
                {TARGETS.filter((t) => t.value !== "auto").map((t) => (
                  <option value={t.value} key={t.value}>
                    {t.label.split("（")[0]}
                  </option>
                ))}
              </select>
            </div>
            <button className="btn btn-ghost preview-run" onClick={runPreview} disabled={previewing || !form.id}>
              <RefreshCw size={14} className={previewing ? "spin" : ""} />
              {previewing ? "生成中…" : "生成预览"}
            </button>
            {previewError ? <div className="form-error">{previewError}</div> : null}
            {!preview && !previewError ? (
              <div className="preview-empty">
                <Eye size={22} />
                <p>预览会应用上游组合、过滤与重命名规则，并渲染为目标客户端格式。</p>
              </div>
            ) : null}
            {preview ? (
              <>
                <div className="preview-summary">
                  <Badge tone="green">{preview.node_count} 节点</Badge>
                  <Badge tone="blue">{formatLabel(preview.target)}</Badge>
                  <span>{preview.upstreams} 个上游</span>
                </div>
                {preview.warnings.length ? (
                  <div className="preview-warnings">
                    {preview.warnings.map((w, i) => (
                      <div key={i}>{w}</div>
                    ))}
                  </div>
                ) : null}
                <Tabs
                  value={previewTab}
                  onChange={setPreviewTab}
                  items={[
                    { value: "nodes", label: "节点", count: preview.node_count },
                    { value: "content", label: "内容" },
                  ]}
                />
                {previewTab === "nodes" ? (
                  <div className="preview-nodes">
                    {preview.nodes.slice(0, 20).map((n: ProxyNode, idx) => (
                      <div className="preview-node" key={`${n.name}-${idx}`}>
                        <Badge tone={n.info ? "amber" : "blue"}>{n.info ? "额度" : n.type}</Badge>
                        <span title={n.name}>{n.name}</span>
                        <em>
                          {n.server}:{n.port}
                        </em>
                      </div>
                    ))}
                    {preview.truncated ? (
                      <div className="node-preview-more">预览仅展示前 300 个节点…</div>
                    ) : null}
                  </div>
                ) : (
                  <div className="preview-content">
                    <div className="preview-content-bar">
                      <span>{formatBytesContent(preview.content)}</span>
                      <CopyButton value={preview.content} compact label="复制内容" />
                    </div>
                    <pre>{preview.content.slice(0, 12000)}</pre>
                  </div>
                )}
                <div className="preview-time">生成于 {formatDateTime(preview.generated_at)}</div>
              </>
            ) : null}
          </aside>
        </div>
      </Modal>
    </div>
  );
}

function formatBytesContent(content: string): string {
  const bytes = new TextEncoder().encode(content).length;
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`;
}

