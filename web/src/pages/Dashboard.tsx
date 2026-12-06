import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import {
  Activity,
  ArrowDownToLine,
  ArrowUpRight,
  CircleAlert,
  Database,
  Plus,
  RadioTower,
  RefreshCw,
  Users,
  Wallet,
  Zap,
} from "lucide-react";
import { api } from "../lib/api";
import type { Dashboard, SettingsPayload } from "../lib/types";
import {
  Badge,
  ErrorBanner,
  LoadingBlock,
  PageHeader,
  ProgressBar,
  UsageChart,
  useConfirm,
} from "../components/ui";
import {
  currency,
  formatBytes,
  formatDateTime,
  formatQuota,
  relativeTime,
} from "../lib/format";
import { useToast } from "../context/ToastContext";

export function DashboardPage() {
  const [data, setData] = useState<Dashboard | null>(null);
  const [settings, setSettings] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [metric, setMetric] = useState<"traffic_bytes" | "requests">("traffic_bytes");
  const [refreshing, setRefreshing] = useState(false);
  const toast = useToast();
  const confirm = useConfirm();

  const load = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError("");
    try {
      const [dash, cfg] = await Promise.all([
        api.get<Dashboard>("/dashboard"),
        api.get<SettingsPayload>("/settings"),
      ]);
      setData(dash);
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

  const refreshAll = async () => {
    if (!(await confirm({ title: "刷新全部上游？", message: "将按顺序抓取所有已启用的上游订阅，可能需要一些时间。" })))
      return;
    setRefreshing(true);
    try {
      const result = await api.post<{ errors: { upstream_id: number; error: string }[] }>("/refresh-all");
      if (result.errors.length === 0) toast.success("全部上游刷新完成");
      else toast.error(`${result.errors.length} 个上游刷新失败`);
      await load(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "刷新失败");
    } finally {
      setRefreshing(false);
    }
  };

  if (loading && !data) {
    return (
      <>
        <PageHeader title="仪表盘" subtitle="订阅健康、流量与分发概况" />
        <LoadingBlock label="正在汇总订阅状态…" />
      </>
    );
  }
  if (error && !data) {
    return (
      <>
        <PageHeader title="仪表盘" />
        <ErrorBanner message={error} onRetry={() => void load()} />
      </>
    );
  }
  if (!data) return null;

  const { stats } = data;
  const cur = settings.currency || "CNY";
  const hasUpstreams = stats.upstreams > 0;

  return (
    <div className="page">
      <PageHeader
        title="仪表盘"
        subtitle="订阅健康、流量与分发概况"
        actions={
          <>
            <button className="btn btn-ghost" onClick={() => void load(true)}>
              <RefreshCw size={15} />
              刷新
            </button>
            <button className="btn btn-primary" onClick={refreshAll} disabled={refreshing || !hasUpstreams}>
              <Zap size={15} />
              {refreshing ? "刷新上游中…" : "刷新全部上游"}
            </button>
          </>
        }
      />

      {!hasUpstreams ? (
        <div className="onboarding panel">
          <div className="onboarding-copy">
            <span className="eyebrow">QUICK START</span>
            <h2>先接一个上游订阅，剩下的交给 SubHub。</h2>
            <p>
              上游下载失败、格式不兼容、机场订阅无法分享，都可以在这里统一处理。整个过程只需要三步。
            </p>
            <Link className="btn btn-primary" to="/upstreams">
              <Plus size={16} />
              添加第一个上游
            </Link>
          </div>
          <div className="onboarding-steps">
            {[
              { n: "01", title: "接入上游", text: "填订阅地址或粘贴内容，自动识别格式并缓存节点。" },
              { n: "02", title: "创建转换组", text: "选择上游，过滤节点，预览 Clash / sing-box 输出。" },
              { n: "03", title: "分发计量", text: "生成独立订阅链接，设置流量额度和到期时间。" },
            ].map((step) => (
              <div className="onboarding-step" key={step.n}>
                <span>{step.n}</span>
                <div>
                  <strong>{step.title}</strong>
                  <p>{step.text}</p>
                </div>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      <div className="stat-grid">
        <StatCard
          icon={<RadioTower size={18} />}
          label="上游健康"
          value={`${stats.upstreams_healthy}/${stats.upstreams}`}
          hint={`${stats.nodes} 个节点已缓存`}
          tone="blue"
          to="/upstreams"
        />
        <StatCard
          icon={<Users size={18} />}
          label="分发接收者"
          value={String(stats.recipients_active)}
          hint={`${stats.recipients} 个总计 · ${stats.recipients_blocked} 个受限`}
          tone="violet"
          to="/recipients"
        />
        <StatCard
          icon={<ArrowDownToLine size={18} />}
          label="今日流量"
          value={formatBytes(stats.traffic_today)}
          hint={`累计 ${formatBytes(stats.traffic_total)}`}
          tone="green"
        />
        <StatCard
          icon={<Activity size={18} />}
          label="订阅下发量"
          value={formatBytes(stats.delivered_total)}
          hint={`${stats.profiles} 个转换订阅组`}
          tone="cyan"
          to="/profiles"
        />
        <StatCard
          icon={<Wallet size={18} />}
          label="累计收入"
          value={currency(stats.revenue_cents, cur)}
          hint="已支付订单合计"
          tone="amber"
          to="/plans"
        />
      </div>

      <div className="dash-grid">
        <section className="panel chart-panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">最近 14 天</h3>
              <p className="panel-subtitle">上报流量与订阅拉取请求</p>
            </div>
            <div className="segmented">
              <button
                className={metric === "traffic_bytes" ? "is-active" : ""}
                onClick={() => setMetric("traffic_bytes")}
              >
                流量
              </button>
              <button
                className={metric === "requests" ? "is-active" : ""}
                onClick={() => setMetric("requests")}
              >
                请求
              </button>
            </div>
          </div>
          <UsageChart data={data.daily} metric={metric} height={230} />
        </section>

        <section className="panel side-panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">额度预警</h3>
              <p className="panel-subtitle">已达到 90% 的接收者</p>
            </div>
            <CircleAlert size={18} className="muted-icon" />
          </div>
          {data.quota_alerts.length === 0 ? (
            <div className="soft-empty">暂时没有额度预警</div>
          ) : (
            <div className="alert-list">
              {data.quota_alerts.slice(0, 5).map((rec) => (
                <Link to="/recipients" className="alert-item" key={rec.id}>
                  <div className="alert-top">
                    <strong>{rec.name}</strong>
                    <span>{Math.round((rec.used_bytes / Math.max(1, rec.quota_bytes)) * 100)}%</span>
                  </div>
                  <ProgressBar
                    percent={(rec.used_bytes / Math.max(1, rec.quota_bytes)) * 100}
                    tone={rec.used_bytes >= rec.quota_bytes ? "red" : "amber"}
                  />
                  <span className="alert-sub">
                    {formatBytes(rec.used_bytes)} / {formatQuota(rec.quota_bytes)}
                  </span>
                </Link>
              ))}
            </div>
          )}
          <div className="panel-divider" />
          <div className="panel-head compact">
            <div>
              <h3 className="panel-title">流量 Top 5</h3>
              <p className="panel-subtitle">当前计费周期</p>
            </div>
          </div>
          {data.top_recipients.length === 0 ? (
            <div className="soft-empty">还没有流量上报</div>
          ) : (
            <div className="rank-list">
              {data.top_recipients.map((item, idx) => (
                <div className="rank-item" key={item.id}>
                  <span className={`rank-no rank-${idx + 1}`}>{idx + 1}</span>
                  <div className="rank-meta">
                    <strong>{item.name}</strong>
                    <span>{item.profile_name || "未绑定订阅组"}</span>
                  </div>
                  <span className="rank-value">{formatBytes(item.used_bytes)}</span>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      <div className="dash-grid lower">
        <section className="panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">上游状态</h3>
              <p className="panel-subtitle">最近抓取结果与节点缓存</p>
            </div>
            <Link to="/upstreams" className="text-link">
              管理 <ArrowUpRight size={13} />
            </Link>
          </div>
          {data.upstreams.length === 0 ? (
            <div className="soft-empty">还没有上游</div>
          ) : (
            <div className="health-list">
              {data.upstreams.slice(0, 6).map((u) => {
                const healthy = u.enabled && !u.last_error;
                return (
                  <div className="health-row" key={u.id}>
                    <span className={`status-dot ${healthy ? "ok" : u.enabled ? "warn" : "off"}`} />
                    <div className="health-meta">
                      <strong>{u.name}</strong>
                      <span>
                        {u.node_count} 节点 · {relativeTime(u.last_fetched_at)}
                      </span>
                    </div>
                    <span className="health-status">
                      {!u.enabled ? "已停用" : u.last_error ? "抓取异常" : "正常"}
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        <section className="panel recent-panel">
          <div className="panel-head">
            <div>
              <h3 className="panel-title">最近订阅访问</h3>
              <p className="panel-subtitle">来自客户端与测速探针</p>
            </div>
            <Link to="/logs" className="text-link">
              全部日志 <ArrowUpRight size={13} />
            </Link>
          </div>
          {data.recent_access.length === 0 ? (
            <div className="soft-empty">还没有访问记录</div>
          ) : (
            <div className="recent-list">
              {data.recent_access.map((log) => (
                <div className="recent-row" key={log.id}>
                  <div className={`recent-status ${log.status >= 400 ? "bad" : "ok"}`}>
                    {log.status}
                  </div>
                  <div className="recent-meta">
                    <strong>{log.recipient_name || "所有者链接"}</strong>
                    <span>
                      {log.profile_name || "未知订阅组"} · {log.format || "—"}
                    </span>
                  </div>
                  <div className="recent-right">
                    <Badge tone={log.status >= 400 ? "red" : "green"}>{log.status >= 400 ? "拒绝" : "成功"}</Badge>
                    <span>{relativeTime(log.created_at)}</span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      <div className="dash-footnote">
        <Database size={13} />
        数据保存在本地 SQLite，最近刷新 {formatDateTime(new Date().toISOString())}。
      </div>
    </div>
  );
}

function StatCard({
  icon,
  label,
  value,
  hint,
  tone,
  to,
}: {
  icon: React.ReactNode;
  label: string;
  value: string;
  hint: string;
  tone: string;
  to?: string;
}) {
  const content = (
    <>
      <div className={`stat-icon tone-${tone}`}>{icon}</div>
      <div className="stat-body">
        <span>{label}</span>
        <strong>{value}</strong>
        <em>{hint}</em>
      </div>
    </>
  );
  if (to) {
    return (
      <Link to={to} className="stat-card hoverable">
        {content}
      </Link>
    );
  }
  return <div className="stat-card">{content}</div>;
}

