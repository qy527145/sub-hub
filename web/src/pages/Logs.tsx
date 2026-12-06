import { useCallback, useEffect, useState } from "react";
import { ArrowDownToLine, ArrowLeft, ArrowRight, Clock, RefreshCw, ScrollText, Send } from "lucide-react";
import { api } from "../lib/api";
import type { AccessLog, Page, TrafficReport } from "../lib/types";
import { Badge, ErrorBanner, LoadingBlock, PageHeader, Tabs } from "../components/ui";
import { formatBytes, formatDateTime, relativeTime } from "../lib/format";

type LogTab = "access" | "traffic";
const PAGE_SIZE = 50;

export function LogsPage() {
  const [tab, setTab] = useState<LogTab>("access");
  const [offset, setOffset] = useState(0);
  const [accessLogs, setAccessLogs] = useState<AccessLog[]>([]);
  const [trafficLogs, setTrafficLogs] = useState<TrafficReport[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      if (tab === "access") {
        const page = await api.get<Page<AccessLog>>(`/logs/access?limit=${PAGE_SIZE}&offset=${offset}`);
        setAccessLogs(page.items);
        setTotal(page.total);
      } else {
        const page = await api.get<Page<TrafficReport>>(`/logs/traffic?limit=${PAGE_SIZE}&offset=${offset}`);
        setTrafficLogs(page.items);
        setTotal(page.total);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败");
    } finally {
      setLoading(false);
    }
  }, [tab, offset]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    setOffset(0);
  }, [tab]);

  const pageNo = Math.floor(offset / PAGE_SIZE) + 1;
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  return (
    <div className="page">
      <PageHeader
        title="访问日志"
        subtitle="订阅拉取与流量上报审计"
        actions={
          <button className="btn btn-ghost" onClick={() => void load()} disabled={loading}>
            <RefreshCw size={15} />
            刷新
          </button>
        }
      />

      <div className="mini-stats">
        <div>
          <ScrollText size={16} />
          <span>{total} 条记录</span>
        </div>
        <div>
          <Clock size={16} />
          <span>日志保留 90 天</span>
        </div>
        <div>
          <Send size={16} />
          <span>访问记录包含状态、格式与 UA</span>
        </div>
      </div>

      <div className="panel">
        <div className="panel-head logs-toolbar">
          <Tabs
            value={tab}
            onChange={setTab}
            items={[
              { value: "access", label: "订阅访问" },
              { value: "traffic", label: "流量上报" },
            ]}
          />
          <div className="pagination">
            <span>
              第 {pageNo} / {pages} 页
            </span>
            <button
              className="icon-btn"
              disabled={offset === 0}
              onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
            >
              <ArrowLeft size={16} />
            </button>
            <button
              className="icon-btn"
              disabled={offset + PAGE_SIZE >= total}
              onClick={() => setOffset(offset + PAGE_SIZE)}
            >
              <ArrowRight size={16} />
            </button>
          </div>
        </div>

        {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}
        {loading ? <LoadingBlock /> : null}

        {!loading && tab === "access" ? (
          accessLogs.length === 0 ? (
            <div className="soft-empty">还没有订阅访问记录</div>
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>时间</th>
                    <th>订阅组</th>
                    <th>接收者</th>
                    <th>格式</th>
                    <th>状态</th>
                    <th>IP</th>
                    <th>体积</th>
                    <th>User-Agent</th>
                  </tr>
                </thead>
                <tbody>
                  {accessLogs.map((log) => (
                    <tr key={log.id}>
                      <td>
                        <div className="date-cell">
                          <span>{formatDateTime(log.created_at)}</span>
                          <em>{relativeTime(log.created_at)}</em>
                        </div>
                      </td>
                      <td className="cell-strong">{log.profile_name || "—"}</td>
                      <td>{log.recipient_name || <span className="muted">所有者</span>}</td>
                      <td>
                        <Badge tone="blue">{log.format || "—"}</Badge>
                      </td>
                      <td>
                        <Badge tone={log.status >= 400 ? "red" : "green"} dot>
                          {log.status}
                        </Badge>
                      </td>
                      <td className="mono">{log.ip || "—"}</td>
                      <td>{log.bytes ? formatBytes(log.bytes) : "—"}</td>
                      <td className="ua-cell" title={log.user_agent}>
                        {log.user_agent || "—"}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )
        ) : null}

        {!loading && tab === "traffic" ? (
          trafficLogs.length === 0 ? (
            <div className="soft-empty">还没有流量上报记录</div>
          ) : (
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th>时间</th>
                    <th>接收者</th>
                    <th>上行</th>
                    <th>下行</th>
                    <th>合计</th>
                    <th>来源</th>
                  </tr>
                </thead>
                <tbody>
                  {trafficLogs.map((log) => (
                    <tr key={log.id}>
                      <td>
                        <div className="date-cell">
                          <span>{formatDateTime(log.created_at)}</span>
                          <em>{relativeTime(log.created_at)}</em>
                        </div>
                      </td>
                      <td className="cell-strong">{log.recipient_name || `#${log.recipient_id}`}</td>
                      <td>
                        <span className="traffic-up">
                          <ArrowDownToLine size={13} className="up-icon" />
                          {formatBytes(log.upload_bytes)}
                        </span>
                      </td>
                      <td>
                        <span className="traffic-down">
                          <ArrowDownToLine size={13} />
                          {formatBytes(log.download_bytes)}
                        </span>
                      </td>
                      <td className="cell-strong">{formatBytes(log.upload_bytes + log.download_bytes)}</td>
                      <td>
                        <Badge tone="purple">{log.source || "api"}</Badge>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )
        ) : null}
      </div>

      <div className="info-strip">
        <ScrollText size={15} />
        <span>
          订阅访问日志会记录 IP 与 UA，用于排查泄露；流量上报通过接收者的独立上报密钥认证。日志超过 90 天会自动清理。
        </span>
      </div>
    </div>
  );
}
