import { useCallback, useEffect, useState } from "react";
import {
  BadgeCheck,
  CalendarDays,
  CreditCard,
  Gauge,
  Pencil,
  Plus,
  ReceiptText,
  RefreshCcw,
  Trash2,
  Wallet,
} from "lucide-react";
import { api } from "../lib/api";
import type { Order, Page, Plan, SettingsPayload } from "../lib/types";
import {
  Badge,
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
  currency,
  formatDateTime,
  formatQuota,
  gbToBytes,
  resetPeriodLabel,
  statusLabel,
} from "../lib/format";
import { useToast } from "../context/ToastContext";

interface FormState {
  id?: number;
  name: string;
  priceYuan: string;
  currency: string;
  quotaGB: string;
  durationDays: number;
  resetPeriod: string;
  description: string;
  enabled: boolean;
}

const emptyForm: FormState = {
  name: "",
  priceYuan: "",
  currency: "CNY",
  quotaGB: "",
  durationDays: 30,
  resetPeriod: "none",
  description: "",
  enabled: true,
};

function formFromPlan(p: Plan): FormState {
  return {
    id: p.id,
    name: p.name,
    priceYuan: (p.price_cents / 100).toString(),
    currency: p.currency,
    quotaGB: p.quota_bytes ? String(Math.round((p.quota_bytes / 1024 ** 3) * 100) / 100) : "",
    durationDays: p.duration_days,
    resetPeriod: p.reset_period,
    description: p.description,
    enabled: p.enabled,
  };
}

export function PlansPage() {
  const [plans, setPlans] = useState<Plan[]>([]);
  const [orders, setOrders] = useState<Order[]>([]);
  const [orderTotal, setOrderTotal] = useState(0);
  const [settings, setSettings] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<FormState>(emptyForm);
  const [saving, setSaving] = useState(false);
  const toast = useToast();
  const confirm = useConfirm();

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [planList, orderPage, cfg] = await Promise.all([
        api.get<{ items: Plan[] }>("/plans"),
        api.get<Page<Order>>("/orders?limit=50"),
        api.get<SettingsPayload>("/settings"),
      ]);
      setPlans(planList.items);
      setOrders(orderPage.items);
      setOrderTotal(orderPage.total);
      setSettings(cfg.settings);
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
    setForm({ ...emptyForm, currency: settings.currency || "CNY" });
    setOpen(true);
  };

  const openEdit = (p: Plan) => {
    setForm(formFromPlan(p));
    setOpen(true);
  };

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const save = async () => {
    if (!form.name.trim()) {
      toast.error("请填写套餐名称");
      return;
    }
    setSaving(true);
    try {
      const payload = {
        name: form.name.trim(),
        price_cents: Math.round((Number(form.priceYuan) || 0) * 100),
        currency: form.currency || "CNY",
        quota_bytes: gbToBytes(Number(form.quotaGB) || 0),
        duration_days: Number(form.durationDays) || 0,
        reset_period: form.resetPeriod,
        description: form.description,
        enabled: form.enabled,
      };
      if (form.id) {
        await api.put(`/plans/${form.id}`, payload);
        toast.success("套餐已更新");
      } else {
        await api.post("/plans", payload);
        toast.success("套餐已创建");
      }
      setOpen(false);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  const remove = async (p: Plan) => {
    if (
      !(await confirm({
        title: "删除套餐？",
        message: `将删除「${p.name}」。历史订单会保留，但不再关联这个套餐。`,
        confirmLabel: "删除",
        danger: true,
      }))
    )
      return;
    try {
      await api.del(`/plans/${p.id}`);
      toast.success("已删除");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败");
    }
  };

  const refund = async (o: Order) => {
    if (
      !(await confirm({
        title: "标记退款？",
        message: `订单 #${o.id}（${o.recipient_name} · ${o.plan_name}）将标记为已退款。该操作不会自动收回接收者额度或订阅。`,
        confirmLabel: "标记退款",
        danger: true,
      }))
    )
      return;
    try {
      await api.patch(`/orders/${o.id}`, { status: "refunded" });
      toast.success("订单已标记退款");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败");
    }
  };

  const markPaid = async (o: Order) => {
    try {
      await api.patch(`/orders/${o.id}`, { status: "paid" });
      toast.success("订单已标记支付");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "操作失败");
    }
  };

  const revenue = orders
    .filter((o) => o.status === "paid")
    .reduce((sum, o) => sum + o.amount_cents, 0);
  const planCurrency = settings.currency || "CNY";

  if (loading && plans.length === 0) {
    return (
      <>
        <PageHeader title="套餐与订单" />
        <LoadingBlock label="正在加载套餐…" />
      </>
    );
  }

  return (
    <div className="page">
      <PageHeader
        title="套餐与订单"
        subtitle="定义额度、时长与价格，记录开通流水"
        actions={
          <button className="btn btn-primary" onClick={openCreate}>
            <Plus size={16} />
            新建套餐
          </button>
        }
      />

      <div className="mini-stats">
        <div>
          <CreditCard size={16} />
          <span>{plans.length} 个套餐</span>
        </div>
        <div>
          <ReceiptText size={16} />
          <span>{orderTotal} 笔订单</span>
        </div>
        <div>
          <Wallet size={16} />
          <span>近期收入 {currency(revenue, planCurrency)}</span>
        </div>
        <div>
          <RefreshCcw size={16} />
          <span>续费自动顺延到期时间</span>
        </div>
      </div>

      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {plans.length === 0 ? (
        <div className="panel">
          <EmptyState
            icon={<CreditCard size={26} />}
            title="还没有套餐"
            description="套餐把额度、有效期和价格打包。给接收者开通套餐时，会自动更新额度/到期日并生成一条已支付订单，方便对账。"
            action={
              <button className="btn btn-primary" onClick={openCreate}>
                <Plus size={16} />
                新建套餐
              </button>
            }
          />
        </div>
      ) : (
        <div className="plan-grid">
          {plans.map((p) => (
            <article className={`plan-card ${p.enabled ? "" : "is-disabled"}`} key={p.id}>
              <div className="plan-top">
                <div className="plan-icon">
                  <BadgeCheck size={18} />
                </div>
                <div>
                  <h3>{p.name}</h3>
                  <p>{p.description || "未填写描述"}</p>
                </div>
                {p.enabled ? <Badge tone="green">在售</Badge> : <Badge tone="gray">停用</Badge>}
              </div>
              <div className="plan-price">
                {currency(p.price_cents, p.currency)}
                <span>/ {p.duration_days > 0 ? `${p.duration_days} 天` : "长期"}</span>
              </div>
              <div className="plan-specs">
                <div>
                  <Gauge size={15} />
                  <span>
                    <strong>{formatQuota(p.quota_bytes)}</strong> 流量
                  </span>
                </div>
                <div>
                  <CalendarDays size={15} />
                  <span>
                    <strong>{p.duration_days}</strong> 天有效期
                  </span>
                </div>
                <div>
                  <RefreshCcw size={15} />
                  <span>{resetPeriodLabel(p.reset_period)}</span>
                </div>
              </div>
              <div className="plan-actions">
                <button className="btn btn-sm btn-ghost" onClick={() => openEdit(p)}>
                  <Pencil size={14} />
                  编辑
                </button>
                <div className="spacer" />
                <button className="icon-btn danger" title="删除" onClick={() => void remove(p)}>
                  <Trash2 size={16} />
                </button>
              </div>
            </article>
          ))}
        </div>
      )}

      <section className="panel">
        <div className="panel-head">
          <div>
            <h3 className="panel-title">订单流水</h3>
            <p className="panel-subtitle">套餐开通与续费记录；退款仅改变账单状态</p>
          </div>
          <span className="muted">共 {orderTotal} 笔</span>
        </div>
        {orders.length === 0 ? (
          <div className="soft-empty">还没有订单。给接收者开通套餐后会在这里生成记录。</div>
        ) : (
          <div className="table-wrap">
            <table className="table">
              <thead>
                <tr>
                  <th>订单</th>
                  <th>接收者</th>
                  <th>套餐</th>
                  <th>金额</th>
                  <th>状态</th>
                  <th>时间</th>
                  <th className="right">操作</th>
                </tr>
              </thead>
              <tbody>
                {orders.map((o) => (
                  <tr key={o.id}>
                    <td className="mono muted">#{o.id}</td>
                    <td className="cell-strong">{o.recipient_name || "已删除接收者"}</td>
                    <td>{o.plan_name || "已删除套餐"}</td>
                    <td className="cell-strong">{currency(o.amount_cents, o.currency)}</td>
                    <td>
                      <Badge
                        tone={o.status === "paid" ? "green" : o.status === "refunded" ? "red" : "amber"}
                        dot
                      >
                        {statusLabel(o.status)}
                      </Badge>
                    </td>
                    <td className="muted">{formatDateTime(o.paid_at || o.created_at)}</td>
                    <td className="right">
                      {o.status === "paid" ? (
                        <button className="btn btn-sm btn-ghost" onClick={() => void refund(o)}>
                          退款
                        </button>
                      ) : o.status === "pending" ? (
                        <button className="btn btn-sm btn-ghost" onClick={() => void markPaid(o)}>
                          标记支付
                        </button>
                      ) : (
                        <span className="muted">—</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <div className="info-strip">
        <Wallet size={15} />
        <span>
          金额统一以「分」存储。套餐开通采用「续费从当前到期时间顺延、额度重置为套餐值」的规则，不累加剩余流量。
        </span>
      </div>

      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={form.id ? "编辑套餐" : "新建套餐"}
        subtitle="额度、有效期与价格会在开通时写进接收者。"
        width="lg"
        footer={
          <>
            <button className="btn btn-ghost" onClick={() => setOpen(false)}>
              取消
            </button>
            <button className="btn btn-primary" onClick={save} disabled={saving}>
              {saving ? "保存中…" : "保存套餐"}
            </button>
          </>
        }
      >
        <div className="form-grid">
          <Field label="套餐名称" required>
            <input
              className="input"
              value={form.name}
              autoFocus
              placeholder="例如：标准月付"
              onChange={(e) => set("name", e.target.value)}
            />
          </Field>
          <Field label="价格" hint="以元填写，保存为分。">
            <div className="input-affix">
              <input
                className="input"
                type="number"
                min={0}
                step="0.01"
                value={form.priceYuan}
                placeholder="29.90"
                onChange={(e) => set("priceYuan", e.target.value)}
              />
              <select
                className="input affix-select"
                value={form.currency}
                onChange={(e) => set("currency", e.target.value)}
              >
                <option value="CNY">CNY</option>
                <option value="USD">USD</option>
                <option value="EUR">EUR</option>
                <option value="JPY">JPY</option>
                <option value="HKD">HKD</option>
              </select>
            </div>
          </Field>
          <Field label="流量额度（GB）" hint="0 表示不限流量。">
            <input
              className="input"
              type="number"
              min={0}
              step="0.1"
              value={form.quotaGB}
              placeholder="200"
              onChange={(e) => set("quotaGB", e.target.value)}
            />
          </Field>
          <Field label="有效期（天）" hint="0 表示长期有效。">
            <input
              className="input"
              type="number"
              min={0}
              max={3650}
              value={form.durationDays}
              onChange={(e) => set("durationDays", Number(e.target.value))}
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
              <option value="weekly">每周</option>
              <option value="monthly">每月</option>
            </select>
          </Field>
          <Field label="描述" wide>
            <textarea
              className="input textarea"
              rows={3}
              value={form.description}
              placeholder="面向谁、包含什么、注意事项"
              onChange={(e) => set("description", e.target.value)}
            />
          </Field>
          <div className="field-inline field-wide">
            <Toggle checked={form.enabled} onChange={(v) => set("enabled", v)} label="套餐在售" />
            <span className="field-hint">
              当前额度预览：{formatQuota(gbToBytes(Number(form.quotaGB) || 0))}
            </span>
          </div>
        </div>
      </Modal>
    </div>
  );
}
