import { useCallback, useEffect, useState } from "react";
import {
  Activity,
  Braces,
  CheckCircle2,
  Globe2,
  KeyRound,
  Network,
  Save,
  ServerCog,
  ShieldCheck,
  TerminalSquare,
  TimerReset,
  Users,
} from "lucide-react";
import { api } from "../lib/api";
import type { SettingsPayload } from "../lib/types";
import {
  Badge,
  CopyButton,
  ErrorBanner,
  Field,
  LoadingBlock,
  PageHeader,
  Toggle,
} from "../components/ui";
import { useToast } from "../context/ToastContext";
import { useAuth } from "../context/AuthContext";

interface FormState {
  site_name: string;
  public_base_url: string;
  default_user_agent: string;
  upstream_timeout: string;
  http_proxy: string;
  auto_refresh: boolean;
  refresh_interval: string;
  sub_update_interval: string;
  currency: string;
}

const empty: FormState = {
  site_name: "SubHub",
  public_base_url: "",
  default_user_agent: "clash-verge/v2.0.0",
  upstream_timeout: "20",
  http_proxy: "",
  auto_refresh: true,
  refresh_interval: "3600",
  sub_update_interval: "24",
  currency: "CNY",
};

export function SettingsPage() {
  const [form, setForm] = useState<FormState>(empty);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [version, setVersion] = useState("dev");
  const [subBase, setSubBase] = useState("");
  const [password, setPassword] = useState({ current: "", next: "", confirm: "" });
  const [changing, setChanging] = useState(false);
  const { changePassword } = useAuth();
  const toast = useToast();

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const payload = await api.get<SettingsPayload>("/settings");
      const s = payload.settings;
      setForm({
        site_name: s.site_name || "SubHub",
        public_base_url: s.public_base_url || "",
        default_user_agent: s.default_user_agent || "clash-verge/v2.0.0",
        upstream_timeout: s.upstream_timeout || "20",
        http_proxy: s.http_proxy || "",
        auto_refresh: s.auto_refresh !== "0",
        refresh_interval: s.refresh_interval || "3600",
        sub_update_interval: s.sub_update_interval || "24",
        currency: s.currency || "CNY",
      });
      setVersion(payload.version || "dev");
      setSubBase(payload.sub_base || window.location.origin);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const save = async () => {
    setSaving(true);
    try {
      await api.put("/settings", {
        site_name: form.site_name,
        public_base_url: form.public_base_url,
        default_user_agent: form.default_user_agent,
        upstream_timeout: form.upstream_timeout,
        http_proxy: form.http_proxy,
        auto_refresh: form.auto_refresh ? "1" : "0",
        refresh_interval: form.refresh_interval,
        sub_update_interval: form.sub_update_interval,
        currency: form.currency,
      });
      toast.success("设置已保存");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  const updatePassword = async () => {
    if (!password.current || !password.next) {
      toast.error("请填写当前密码与新密码");
      return;
    }
    if (password.next.length < 8) {
      toast.error("新密码至少 8 位");
      return;
    }
    if (password.next !== password.confirm) {
      toast.error("两次输入的新密码不一致");
      return;
    }
    setChanging(true);
    try {
      await changePassword(password.current, password.next);
      setPassword({ current: "", next: "", confirm: "" });
      toast.success("密码已更新，其他会话已注销");
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "修改失败");
    } finally {
      setChanging(false);
    }
  };

  if (loading) {
    return (
      <>
        <PageHeader title="设置" />
        <LoadingBlock label="正在加载设置…" />
      </>
    );
  }
  if (error) {
    return (
      <>
        <PageHeader title="设置" />
        <ErrorBanner message={error} onRetry={() => void load()} />
      </>
    );
  }

  const reportURL = `${subBase}/api/v1/traffic/report`;
  const curlExample = `curl -X POST '${reportURL}' \\
  -H 'X-Report-Key: YOUR_REPORT_KEY' \\
  -H 'Content-Type: application/json' \\
  -d '{"upload": 12345, "download": 67890}'`;

  return (
    <div className="page">
      <PageHeader
        title="设置"
        subtitle="站点、网络、刷新与安全配置"
        actions={
          <button className="btn btn-primary" onClick={save} disabled={saving}>
            <Save size={15} />
            {saving ? "保存中…" : "保存设置"}
          </button>
        }
      />

      <div className="settings-grid">
        <section className="panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">站点</h3>
              <p className="panel-subtitle">展示名称与订阅链接的公开地址</p>
            </div>
            <Globe2 size={18} className="muted-icon" />
          </div>
          <div className="form-stack">
            <Field label="站点名称">
              <input className="input" value={form.site_name} onChange={(e) => set("site_name", e.target.value)} />
            </Field>
            <Field
              label="公开访问地址"
              hint="用于生成订阅链接。留空则按当前请求的协议与 Host 推断；反向代理或自定义域名时建议填写，例如 https://sub.example.com。"
            >
              <input
                className="input mono"
                value={form.public_base_url}
                placeholder="https://sub.example.com"
                onChange={(e) => set("public_base_url", e.target.value)}
              />
            </Field>
            <Field label="默认币种" hint="套餐与收入展示的默认货币。">
              <select className="input" value={form.currency} onChange={(e) => set("currency", e.target.value)}>
                <option value="CNY">CNY</option>
                <option value="USD">USD</option>
                <option value="EUR">EUR</option>
                <option value="JPY">JPY</option>
                <option value="HKD">HKD</option>
              </select>
            </Field>
          </div>
        </section>

        <section className="panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">抓取网络</h3>
              <p className="panel-subtitle">上游请求的 UA、超时与代理</p>
            </div>
            <Network size={18} className="muted-icon" />
          </div>
          <div className="form-stack">
            <Field
              label="默认 User-Agent"
              hint="部分机场按 UA 返回 Clash / Base64 等不同内容。上游可单独覆盖。"
            >
              <input
                className="input mono"
                value={form.default_user_agent}
                onChange={(e) => set("default_user_agent", e.target.value)}
              />
            </Field>
            <Field label="抓取超时（秒）">
              <input
                className="input"
                type="number"
                min={1}
                max={120}
                value={form.upstream_timeout}
                onChange={(e) => set("upstream_timeout", e.target.value)}
              />
            </Field>
            <Field label="全局抓取代理" hint="例如 http://127.0.0.1:7890；上游可单独指定覆盖。">
              <input
                className="input mono"
                value={form.http_proxy}
                placeholder="留空直连"
                onChange={(e) => set("http_proxy", e.target.value)}
              />
            </Field>
            <div className="field-inline">
              <Toggle
                checked={form.auto_refresh}
                onChange={(v) => set("auto_refresh", v)}
                label="后台按间隔自动刷新上游"
              />
            </div>
            <Field label="兜底刷新间隔（秒）" hint="创建上游时若未单独填写，使用该默认值。">
              <input
                className="input"
                type="number"
                min={60}
                value={form.refresh_interval}
                onChange={(e) => set("refresh_interval", e.target.value)}
              />
            </Field>
            <Field label="客户端更新间隔（小时）" hint="写入订阅响应头 Profile-Update-Interval。">
              <input
                className="input"
                type="number"
                min={1}
                max={168}
                value={form.sub_update_interval}
                onChange={(e) => set("sub_update_interval", e.target.value)}
              />
            </Field>
          </div>
        </section>

        <section className="panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">修改管理员密码</h3>
              <p className="panel-subtitle">更新后其他设备的会话会失效</p>
            </div>
            <KeyRound size={18} className="muted-icon" />
          </div>
          <div className="form-stack">
            <Field label="当前密码">
              <input
                className="input"
                type="password"
                value={password.current}
                onChange={(e) => setPassword({ ...password, current: e.target.value })}
              />
            </Field>
            <Field label="新密码" hint="至少 8 位。">
              <input
                className="input"
                type="password"
                value={password.next}
                onChange={(e) => setPassword({ ...password, next: e.target.value })}
              />
            </Field>
            <Field label="确认新密码">
              <input
                className="input"
                type="password"
                value={password.confirm}
                onChange={(e) => setPassword({ ...password, confirm: e.target.value })}
              />
            </Field>
            <button className="btn btn-ghost" onClick={updatePassword} disabled={changing}>
              <ShieldCheck size={15} />
              {changing ? "更新中…" : "更新密码"}
            </button>
          </div>
        </section>

        <section className="panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">系统信息</h3>
              <p className="panel-subtitle">运行状态与数据说明</p>
            </div>
            <ServerCog size={18} className="muted-icon" />
          </div>
          <div className="system-info">
            <div>
              <span>SubHub 版本</span>
              <strong>v{version}</strong>
            </div>
            <div>
              <span>后端</span>
              <strong>Go · SQLite (WAL)</strong>
            </div>
            <div>
              <span>订阅根地址</span>
              <strong className="mono">{subBase}</strong>
            </div>
            <div>
              <span>管理端安全</span>
              <strong>HttpOnly Cookie · 同源校验</strong>
            </div>
            <div>
              <span>日志保留</span>
              <strong>90 天（自动清理）</strong>
            </div>
            <div>
              <span>默认数据路径</span>
              <strong className="mono">data/subhub.db</strong>
            </div>
          </div>
          <div className="info-strip inline">
            <Braces size={15} />
            <span>自定义上游解析在「格式适配器」中维护，支持受限 JS 沙箱。</span>
          </div>
        </section>
      </div>

      <section className="panel report-panel">
        <div className="panel-head">
          <div>
            <h3 className="panel-title">流量上报</h3>
            <p className="panel-subtitle">节点后端或自建脚本把实际流量写入对应接收者</p>
          </div>
          <Badge tone="purple" dot>
            POST
          </Badge>
        </div>
        <div className="report-grid">
          <div className="report-copy">
            <p>
              SubHub 本身只分发订阅，无法看到代理连接。要执行流量额度，需要由节点后端在连接结束时调用此接口，以
              <strong>增量</strong>方式上报该接收者的上下行字节数。
            </p>
            <div className="copy-row">
              <span className="copy-label">接口</span>
              <code>{reportURL}</code>
              <CopyButton value={reportURL} compact label="复制" />
            </div>
            <div className="report-list">
              <div>
                <Users size={15} />
                <span>每个接收者在详情页有独立 report_key，不要使用订阅 token 上报。</span>
              </div>
              <div>
                <Activity size={15} />
                <span>JSON 字段：upload / download（字节），可选 source 标注来源。</span>
              </div>
              <div>
                <TimerReset size={15} />
                <span>上报会自动滚动流量周期；超额后订阅接口会拒绝新的拉取。</span>
              </div>
              <div>
                <CheckCircle2 size={15} />
                <span>周期重置按 UTC 计算：daily / weekly / monthly。</span>
              </div>
            </div>
          </div>
          <div className="code-block">
            <div className="code-block-head">
              <span>
                <TerminalSquare size={14} /> 示例
              </span>
              <CopyButton value={curlExample} compact label="复制" />
            </div>
            <pre>{curlExample}</pre>
          </div>
        </div>
      </section>
    </div>
  );
}
