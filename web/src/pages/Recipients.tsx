import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  CheckCircle2,
  CreditCard,
  Eye,
  Gauge,
  KeyRound,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  Search,
  Send,
  Trash2,
  UserPlus,
  Users,
} from "lucide-react";
import { api } from "../lib/api";
import type { DailyUsage, Plan, Profile, Recipient, UsageResponse } from "../lib/types";
import {
  Badge,
  CopyButton,
  EmptyState,
  ErrorBanner,
  Field,
  LoadingBlock,
  Modal,
  PageHeader,
  ProgressBar,
  QrCodeButton,
  Tabs,
  Toggle,
  UsageChart,
  useConfirm,
} from "../components/ui";
import {
  currency,
  daysLeft,
  formatBytes,
  formatDateTime,
  formatGB,
  formatQuota,
  gbToBytes,
  localInputToISO,
  relativeTime,
  resetPeriodLabel,
  statusLabel,
  toDateTimeLocal,
} from "../lib/format";
import { useToast } from "../context/ToastContext";

type FilterStatus = "all" | "active" | "expired" | "quota_exceeded" | "disabled";

interface FormState {
  id?: number;
  profileId: number;
  name: string;
  enabled: boolean;
  quotaGB: string;
  resetPeriod: string;
  expiresLocal: string;
  note: string;
  planId: number | null;
}

const emptyForm = (profileId: number): FormState => ({
  profileId,
  name: "",
  enabled: true,
  quotaGB: "",
  resetPeriod: "none",
  expiresLocal: "",
  note: "",
  planId: null,
});

function formFromRecipient(r: Recipient): FormState {
  return {
    id: r.id,
    profileId: r.profile_id,
    name: r.name,
    enabled: r.enabled,
    quotaGB: r.quota_bytes ? formatGB(r.quota_bytes) : "",
    resetPeriod: r.reset_period,
    expiresLocal: toDateTimeLocal(r.expires_at),
    note: r.note,
    planId: null,
  };
}

function statusTone(status: Recipient["status"]) {
  switch (status) {
    case "active":
      return "green" as const;
    case "quota_exceeded":
      return "amber" as const;
    case "expired":
      return "red" as const;
    default:
      return "gray" as const;
  }
}

export function RecipientsPage() {
  const [items, setItems] = useState<Recipient[]>([]);
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [plans, setPlans] = useState<Plan[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState<FilterStatus>("all");
  const [search, setSearch] = useState("");
  const [formOpen, setFormOpen] = useState(false);
  const [form, setForm] = useState<FormState>(emptyForm(0));
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState<Recipient | null>(null);
  const [usage, setUsage] = useState<DailyUsage[]>([]);
  const [usageLoading, setUsageLoading] = useState(false);
  const [applyPlanId, setApplyPlanId] = useState<number | null>(null);
  const [applying, setApplying] = useState(false);
  const toast = useToast();
  const confirm = useConfirm();

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [recs, profs, planList] = await Promise.all([
        api.get<{ items: Recipient[] }>("/recipients"),
        api.get<{ items: Profile[] }>("/profiles"),
        api.get<{ items: Plan[] }>("/plans"),
      ]);
      setItems(recs.items);
      setProfiles(profs.items);
      setPlans(planList.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const refreshDetail = useCallback(async (id: number) => {
    setUsageLoading(true);
    try {
      const [rec, use] = await Promise.all([
        api.get<Recipient>(`/recipients/${id}`),
        api.get<UsageResponse>(`/recipients/${id}/usage?days=30`),
      ]);
      setDetail(rec);
      setUsage(use.items);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "加载详情失败");
    } finally {
      setUsageLoading(false);
    }
  }, [toast]);

  const openDetail = (rec: Recipient) => {
    setDetail(rec);
    setUsage([]);
    setApplyPlanId(null);
    void refreshDetail(rec.id);
  };

  const openCreate = () => {
    if (profiles.length === 0) {
      toast.error("请先创建一个订阅组");
      return;
    }
    setForm(emptyForm(profiles[0].id));
    setFormOpen(true);
  };

  const openEdit = (rec: Recipient) => {
    setForm(formFromRecipient(rec));
    setFormOpen(true);
  };

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const selectedPlan = form.planId ? plans.find((p) => p.id === form.planId) : null;

  const save = async () => {
    if (!form.name.trim()) {
      toast.error("请填写接收者名称");
      return;
    }
    if (!form.profileId) {
      toast.error("请选择订阅组");
      return;
    }
    setSaving(true);
    try {
      const quota = form.planId ? 0 : gbToBytes(Number(form.quotaGB) || 0);
      const payload: Record<string, unknown> = {
        profile_id: form.profileId,
        name: form.name.trim(),
        enabled: form.enabled,
        quota_bytes: quota,
        reset_period: form.planId ? "none" : form.resetPeriod,
        expires_at: form.planId ? "" : localInputToISO(form.expiresLocal),
        note: form.note,
      };
      if (form.id) {
        await api.put(`/recipients/${form.id}`, payload);
        toast.success("接收者已更新");
        if (detail?.id === form.id) void refreshDetail(form.id);
      } else {
        if (form.planId) payload.plan_id = form.planId;
        const result = await api.post<{ recipient: Recipient }>("/recipients", payload);
        toast.success("接收者已创建，订阅链接可以分发了");
        setDetail(result.recipient);
        setUsage([]);
        void refreshDetail(result.recipient.id);
      }
      setFormOpen(false);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  const remove = async (rec: Recipient) => {
    if (
      !(await confirm({
        title: "删除接收者？",
        message: `将立即注销「${rec.name}」的订阅链接。已产生的订单与访问日志会保留。`,
        confirmLabel: "删除",
        danger: true,
      }))
    )
      return;
    try {
      await api.del(`/recipients/${rec.id}`);
      toast.success("已删除");
      if (detail?.id === rec.id) setDetail(null);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败");
    }
  };

  const resetTraffic = async (rec: Recipient) => {
    if (
      !(await confirm({
        title: "重置已用流量？",
        message: "只会把已用流量归零，不会修改额度和到期时间。",
        confirmLabel: "重置",
      }))
    )
      return;
    try {
      await api.post(`/recipients/${rec.id}/reset-traffic`);
      toast.success("流量已重置");
      await load();
      void refreshDetail(rec.id);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败");
    }
  };

  const rotate = async (rec: Recipient) => {
    if (
      !(await confirm({
        title: "更换订阅密钥？",
        message: "旧订阅链接与旧上报密钥会立即失效。请重新分发给接收者。",
        confirmLabel: "更换密钥",
        danger: true,
      }))
    )
      return;
    try {
      const result = await api.post<{ token: string; report_key: string; sub_url: string }>(
        `/recipients/${rec.id}/rotate`,
      );
      toast.success("密钥已更换");
      setDetail((prev) =>
        prev && prev.id === rec.id
          ? { ...prev, token: result.token, report_key: result.report_key, sub_url: result.sub_url }
          : prev,
      );
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败");
    }
  };

  const applyPlan = async () => {
    if (!detail || !applyPlanId) return;
    setApplying(true);
    try {
      await api.post(`/recipients/${detail.id}/apply-plan`, { plan_id: applyPlanId });
      toast.success("套餐已开通，额度与期限已更新");
      setApplyPlanId(null);
      await load();
      void refreshDetail(detail.id);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "开通失败");
    } finally {
      setApplying(false);
    }
  };

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    return items.filter((r) => {
      if (filter !== "all" && r.status !== filter) return false;
      if (!keyword) return true;
      return (
        r.name.toLowerCase().includes(keyword) ||
        r.profile_name.toLowerCase().includes(keyword) ||
        r.note.toLowerCase().includes(keyword)
      );
    });
  }, [items, filter, search]);

  const counts = useMemo(
    () => ({
      all: items.length,
      active: items.filter((r) => r.status === "active").length,
      expired: items.filter((r) => r.status === "expired").length,
      quota_exceeded: items.filter((r) => r.status === "quota_exceeded").length,
      disabled: items.filter((r) => r.status === "disabled").length,
    }),
    [items],
  );
  const totalUsed = items.reduce((sum, r) => sum + r.used_bytes, 0);
  const totalDelivered = items.reduce((sum, r) => sum + r.delivered_bytes, 0);

  if (loading && items.length === 0) {
    return (
      <>
        <PageHeader title="分发与计量" />
        <LoadingBlock label="正在加载接收者…" />
      </>
    );
  }

  return (
    <div className="page">
      <PageHeader
        title="分发与计量"
        subtitle="把订阅安全地分给他人，控制流量与期限"
        actions={
          <button className="btn btn-primary" onClick={openCreate} disabled={profiles.length === 0}>
            <UserPlus size={16} />
            新增接收者
          </button>
        }
      />

      {profiles.length === 0 ? (
        <div className="info-strip warn">
          <AlertTriangle size={15} />
          <span>还没有订阅组。先在「订阅转换」创建一个，才能分发订阅。</span>
        </div>
      ) : null}

      <div className="mini-stats">
        <div>
          <Users size={16} />
          <span>{items.length} 个接收者</span>
        </div>
        <div>
          <CheckCircle2 size={16} />
          <span>{counts.active} 个正常</span>
        </div>
        <div>
          <Gauge size={16} />
          <span>已上报 {formatBytes(totalUsed)}</span>
        </div>
        <div>
          <Send size={16} />
          <span>分发 {formatBytes(totalDelivered)}</span>
        </div>
      </div>

      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      <div className="panel">
        <div className="panel-head recipients-toolbar">
          <Tabs
            value={filter}
            onChange={setFilter}
            items={[
              { value: "all", label: "全部", count: counts.all },
              { value: "active", label: "正常", count: counts.active },
              { value: "quota_exceeded", label: "超额", count: counts.quota_exceeded },
              { value: "expired", label: "到期", count: counts.expired },
              { value: "disabled", label: "停用", count: counts.disabled },
            ]}
          />
          <div className="search-box">
            <Search size={15} />
            <input
              value={search}
              placeholder="搜索名称 / 订阅组 / 备注"
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
        </div>

        {items.length === 0 ? (
          <EmptyState
            icon={<Users size={26} />}
            title="还没有分发接收者"
            description="为每个使用的人创建一条独立订阅链接，设置流量额度和到期时间。所有拉取与超额都会记录。"
            action={
              <button className="btn btn-primary" onClick={openCreate} disabled={profiles.length === 0}>
                <UserPlus size={16} />
                新增接收者
              </button>
            }
          />
        ) : filtered.length === 0 ? (
          <div className="soft-empty">没有匹配的接收者</div>
        ) : (
          <div className="table-wrap">
            <table className="table recipient-table">
              <thead>
                <tr>
                  <th>接收者</th>
                  <th>状态</th>
                  <th>流量</th>
                  <th>到期</th>
                  <th>最近访问</th>
                  <th className="right">操作</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map((rec) => {
                  const left = daysLeft(rec.expires_at);
                  return (
                    <tr key={rec.id} onClick={() => openDetail(rec)} className="clickable">
                      <td data-label="接收者">
                        <div className="cell-identity">
                          <span className={`avatar-sm status-${rec.status}`}>{rec.name.slice(0, 1).toUpperCase()}</span>
                          <div>
                            <strong>{rec.name}</strong>
                            <span>{rec.profile_name || "未绑定订阅组"}</span>
                          </div>
                        </div>
                      </td>
                      <td data-label="状态">
                        <Badge tone={statusTone(rec.status)} dot>
                          {statusLabel(rec.status)}
                        </Badge>
                      </td>
                      <td data-label="流量">
                        <div className="usage-cell">
                          <div className="usage-top">
                            <span>{formatBytes(rec.used_bytes)}</span>
                            <span>{formatQuota(rec.quota_bytes)}</span>
                          </div>
                          <ProgressBar
                            percent={rec.usage_percent}
                            tone={
                              rec.status === "quota_exceeded"
                                ? "red"
                                : rec.usage_percent > 80
                                  ? "amber"
                                  : "blue"
                            }
                          />
                        </div>
                      </td>
                      <td data-label="到期">
                        {rec.expires_at ? (
                          <div className="date-cell">
                            <span>{new Date(rec.expires_at).toLocaleDateString("zh-CN")}</span>
                            <em className={left !== null && left <= 7 ? "warn" : ""}>
                              {left !== null && left >= 0 ? `剩 ${left} 天` : "已到期"}
                            </em>
                          </div>
                        ) : (
                          <span className="muted">长期有效</span>
                        )}
                      </td>
                      <td data-label="最近访问">
                        <div className="date-cell">
                          <span>{relativeTime(rec.last_access_at)}</span>
                          <em>{rec.last_ip || "—"}</em>
                        </div>
                      </td>
                      <td className="right" data-label="操作">
                        <div className="row-actions">
                          <CopyButton value={rec.sub_url} compact label="复制订阅链接" />
                          <button
                            className="icon-btn"
                            title="详情"
                            onClick={(e) => {
                              e.stopPropagation();
                              openDetail(rec);
                            }}
                          >
                            <Eye size={16} />
                          </button>
                          <button
                            className="icon-btn"
                            title="编辑"
                            onClick={(e) => {
                              e.stopPropagation();
                              openEdit(rec);
                            }}
                          >
                            <Pencil size={16} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="info-strip">
        <Gauge size={15} />
        <span>
          订阅拉取时校验额度与到期；代理流量需要由节点后端调用上报接口计量，详见「设置 → 流量上报」。
        </span>
      </div>

      <Modal
        open={formOpen}
        onClose={() => setFormOpen(false)}
        title={form.id ? "编辑接收者" : "新增接收者"}
        subtitle={form.id ? "修改额度、期限或绑定关系。" : "创建后立即生成独立订阅链接和上报密钥。"}
        width="lg"
        footer={
          <>
            <button className="btn btn-ghost" onClick={() => setFormOpen(false)}>
              取消
            </button>
            <button className="btn btn-primary" onClick={save} disabled={saving}>
              {saving ? "保存中…" : form.id ? "保存修改" : "创建并生成链接"}
            </button>
          </>
        }
      >
        <div className="form-grid">
          <Field label="接收者名称" required>
            <input
              className="input"
              value={form.name}
              autoFocus
              placeholder="例如：Ethan-iPhone"
              onChange={(e) => set("name", e.target.value)}
            />
          </Field>
          <Field label="绑定订阅组" required>
            <select
              className="input"
              value={form.profileId || ""}
              onChange={(e) => set("profileId", Number(e.target.value))}
            >
              <option value="" disabled>
                选择订阅组
              </option>
              {profiles.map((p) => (
                <option value={p.id} key={p.id}>
                  {p.name} · {p.node_count} 节点
                </option>
              ))}
            </select>
          </Field>

          {!form.id ? (
            <Field
              label="开通套餐（可选）"
              wide
              hint="选择套餐会覆盖额度与期限，并生成一条已支付订单。不选择则手工设置。"
            >
              <select
                className="input"
                value={form.planId ?? ""}
                onChange={(e) => set("planId", e.target.value ? Number(e.target.value) : null)}
              >
                <option value="">不绑定套餐</option>
                {plans
                  .filter((p) => p.enabled)
                  .map((p) => (
                    <option value={p.id} key={p.id}>
                      {p.name} · {currency(p.price_cents, p.currency)} · {formatQuota(p.quota_bytes)} ·{" "}
                      {p.duration_days} 天
                    </option>
                  ))}
              </select>
            </Field>
          ) : null}

          {selectedPlan ? (
            <div className="plan-summary field-wide">
              <CreditCard size={18} />
              <div>
                <strong>{selectedPlan.name}</strong>
                <span>
                  {formatQuota(selectedPlan.quota_bytes)} · {selectedPlan.duration_days} 天有效期 ·{" "}
                  {currency(selectedPlan.price_cents, selectedPlan.currency)}
                </span>
              </div>
            </div>
          ) : (
            <>
              <Field label="流量额度（GB）" hint="填 0 或留空表示不限流量。">
                <input
                  className="input"
                  type="number"
                  min={0}
                  step="0.1"
                  value={form.quotaGB}
                  placeholder="100"
                  onChange={(e) => set("quotaGB", e.target.value)}
                />
              </Field>
              <Field label="额度重置周期">
                <select
                  className="input"
                  value={form.resetPeriod}
                  onChange={(e) => set("resetPeriod", e.target.value)}
                >
                  <option value="none">不自动重置</option>
                  <option value="daily">每天</option>
                  <option value="weekly">每周（UTC 周一）</option>
                  <option value="monthly">每月（UTC 1 日）</option>
                </select>
              </Field>
              <Field label="到期时间" wide hint="留空表示长期有效；订阅拉取时与额度一起校验。">
                <input
                  className="input"
                  type="datetime-local"
                  value={form.expiresLocal}
                  onChange={(e) => set("expiresLocal", e.target.value)}
                />
              </Field>
            </>
          )}

          <Field label="备注" wide>
            <input
              className="input"
              value={form.note}
              placeholder="用途、联系方式或限制说明"
              onChange={(e) => set("note", e.target.value)}
            />
          </Field>
          <div className="field-inline field-wide">
            <Toggle checked={form.enabled} onChange={(v) => set("enabled", v)} label="启用该接收者" />
            <span className="field-hint">停用后订阅链接立即返回 403，但仍保留数据。</span>
          </div>
        </div>
      </Modal>

      <Modal
        open={Boolean(detail)}
        onClose={() => setDetail(null)}
        title={detail ? detail.name : "接收者详情"}
        subtitle={detail ? `${detail.profile_name} · ${statusLabel(detail.status)}` : undefined}
        width="lg"
        footer={
          <>
            <button className="btn btn-ghost" onClick={() => setDetail(null)}>
              关闭
            </button>
            {detail ? (
              <>
                <button className="btn btn-ghost" onClick={() => openEdit(detail)}>
                  <Pencil size={15} />
                  编辑
                </button>
                <button className="btn btn-danger" onClick={() => void remove(detail)}>
                  <Trash2 size={15} />
                  删除
                </button>
              </>
            ) : null}
          </>
        }
      >
        {detail ? (
          <div className="detail-stack">
            <div className="detail-head">
              <div className="det-stat">
                <span>已用流量</span>
                <strong>{formatBytes(detail.used_bytes)}</strong>
              </div>
              <div className="det-stat">
                <span>流量额度</span>
                <strong>{formatQuota(detail.quota_bytes)}</strong>
              </div>
              <div className="det-stat">
                <span>到期时间</span>
                <strong>{detail.expires_at ? formatDateTime(detail.expires_at) : "长期有效"}</strong>
              </div>
              <div className="det-stat">
                <span>拉取次数</span>
                <strong>{detail.access_count}</strong>
              </div>
            </div>
            <ProgressBar
              percent={detail.usage_percent}
              tone={detail.status === "quota_exceeded" ? "red" : detail.usage_percent > 80 ? "amber" : "blue"}
            />
            <div className="detail-actions">
              <button className="btn btn-sm btn-ghost" onClick={() => void resetTraffic(detail)}>
                <RefreshCw size={14} />
                重置已用流量
              </button>
              <button className="btn btn-sm btn-ghost" onClick={() => void rotate(detail)}>
                <RotateCw size={14} />
                更换订阅密钥
              </button>
              <span className="spacer" />
              <CopyButton value={detail.sub_url} label="复制订阅链接" />
            </div>

            <div className="copy-row">
              <span className="copy-label">订阅链接</span>
              <code>{detail.sub_url}</code>
              <QrCodeButton
                value={detail.sub_url}
                name={detail.name}
                label="显示订阅二维码"
                subtitle={`${detail.name} 的专属订阅链接`}
              />
              <CopyButton value={detail.sub_url} compact label="复制" />
            </div>
            <div className="copy-row">
              <span className="copy-label">上报密钥</span>
              <code>{detail.report_key}</code>
              <CopyButton value={detail.report_key} compact label="复制" />
            </div>

            <section className="detail-section">
              <div className="detail-section-head">
                <h4>开通 / 续费套餐</h4>
                <span>续费从当前到期时间顺延，额度重置为新套餐值。</span>
              </div>
              {plans.filter((p) => p.enabled).length === 0 ? (
                <div className="soft-empty small">还没有可用套餐，请先在「套餐与订单」创建。</div>
              ) : (
                <div className="apply-plan-row">
                  <select
                    className="input"
                    value={applyPlanId ?? ""}
                    onChange={(e) => setApplyPlanId(e.target.value ? Number(e.target.value) : null)}
                  >
                    <option value="">选择套餐</option>
                    {plans
                      .filter((p) => p.enabled)
                      .map((p) => (
                        <option value={p.id} key={p.id}>
                          {p.name} · {currency(p.price_cents, p.currency)} · {formatQuota(p.quota_bytes)} ·{" "}
                          {p.duration_days} 天
                        </option>
                      ))}
                  </select>
                  <button className="btn btn-primary" disabled={!applyPlanId || applying} onClick={applyPlan}>
                    <CreditCard size={15} />
                    {applying ? "开通中…" : "开通并记账"}
                  </button>
                </div>
              )}
            </section>

            <section className="detail-section">
              <div className="detail-section-head">
                <h4>最近 30 天用量</h4>
                <span>
                  上报流量 {formatBytes(usage.reduce((s, d) => s + d.traffic_bytes, 0))} · 拉取请求{" "}
                  {usage.reduce((s, d) => s + d.requests, 0)} 次
                </span>
              </div>
              {usageLoading ? (
                <LoadingBlock label="加载用量…" />
              ) : (
                <UsageChart data={usage} metric="traffic_bytes" height={170} />
              )}
            </section>

            <section className="detail-section">
              <div className="detail-section-head">
                <h4>客户端接入</h4>
                <span>把订阅链接填进客户端即可；流量由节点上报。</span>
              </div>
              <div className="meta-grid">
                <div>
                  <span>最近访问</span>
                  <strong>{formatDateTime(detail.last_access_at)}</strong>
                </div>
                <div>
                  <span>最近 IP</span>
                  <strong className="mono">{detail.last_ip || "—"}</strong>
                </div>
                <div>
                  <span>额度重置</span>
                  <strong>{resetPeriodLabel(detail.reset_period)}</strong>
                </div>
                <div>
                  <span>备注</span>
                  <strong>{detail.note || "—"}</strong>
                </div>
              </div>
            </section>

            <div className="detail-report">
              <KeyRound size={16} />
              <div>
                <strong>流量上报接口</strong>
                <code>POST {detail.report_url}</code>
                <span>
                  请求头 <code>X-Report-Key: {detail.report_key}</code>，JSON body{" "}
                  <code>{'{"upload": 123, "download": 456}'}</code>。详见设置页示例。
                </span>
              </div>
            </div>
          </div>
        ) : null}
      </Modal>
    </div>
  );
}

