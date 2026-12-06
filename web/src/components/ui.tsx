import {
  createContext,
  useContext,
  useEffect,
  useId,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { Check, Copy, Loader2, QrCode, X } from "lucide-react";
import { QRCodeSVG } from "qrcode.react";
import type { DailyUsage } from "../lib/types";
import { formatBytes, relativeDay } from "../lib/format";

/* ------------------------------------------------------------------ Modal */

interface ModalProps {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  subtitle?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  width?: "sm" | "md" | "lg" | "xl" | "full";
  dismissible?: boolean;
}

export function Modal({
  open,
  onClose,
  title,
  subtitle,
  children,
  footer,
  width = "md",
  dismissible = true,
}: ModalProps) {
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && dismissible) onClose();
    };
    document.addEventListener("keydown", onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = prev;
    };
  }, [open, onClose, dismissible]);

  if (!open) return null;
  return createPortal(
    <div
      className="modal-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && dismissible) onClose();
      }}
    >
      <div className={`modal modal-${width}`} role="dialog" aria-modal="true">
        <div className="modal-head">
          <div>
            <h2>{title}</h2>
            {subtitle ? <p className="modal-subtitle">{subtitle}</p> : null}
          </div>
          {dismissible ? (
            <button className="icon-btn" onClick={onClose} aria-label="关闭">
              <X size={18} />
            </button>
          ) : null}
        </div>
        <div className="modal-body">{children}</div>
        {footer ? <div className="modal-foot">{footer}</div> : null}
      </div>
    </div>,
    document.body,
  );
}

/* -------------------------------------------------------------- CopyButton */

async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const textarea = document.createElement("textarea");
    textarea.value = text;
    textarea.style.position = "fixed";
    textarea.style.opacity = "0";
    document.body.appendChild(textarea);
    textarea.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch {
      ok = false;
    }
    document.body.removeChild(textarea);
    return ok;
  }
}

export function CopyButton({
  value,
  label = "复制",
  compact = false,
  className = "",
}: {
  value: string;
  label?: string;
  compact?: boolean;
  className?: string;
}) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      className={`btn btn-ghost ${compact ? "btn-icon" : ""} ${className}`}
      title={label}
      onClick={async (e) => {
        e.stopPropagation();
        const ok = await copyText(value);
        if (ok) {
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1600);
        }
      }}
    >
      {copied ? <Check size={15} /> : <Copy size={15} />}
      {compact ? null : <span>{copied ? "已复制" : label}</span>}
    </button>
  );
}

/* ---------------------------------------------------------------- QrCode */

function utf8Base64(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary);
}

function clientImportLinks(url: string, name: string) {
  const encoded = encodeURIComponent(url);
  const remark = encodeURIComponent(name);
  return [
    { label: "Clash", hint: "Clash Verge / Clash Meta", href: `clash://install-config?url=${encoded}` },
    { label: "Stash", hint: "Stash", href: `stash://install-config?url=${encoded}` },
    {
      label: "Shadowrocket",
      hint: "小火箭",
      href: `shadowrocket://add/sub://${utf8Base64(url)}?remark=${remark}`,
    },
    {
      label: "sing-box",
      hint: "SFI / SFA",
      href: `sing-box://import-remote-profile?url=${encoded}#${remark}`,
    },
    { label: "Surge", hint: "Surge", href: `surge:///install-config?url=${encoded}` },
  ];
}

export function QrCodeButton({
  value,
  name = "SubHub 订阅",
  label = "二维码",
  title = "扫码添加订阅",
  subtitle,
  compact = true,
  className = "",
}: {
  value: string;
  name?: string;
  label?: string;
  title?: string;
  subtitle?: ReactNode;
  compact?: boolean;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        className={`btn btn-ghost ${compact ? "btn-icon" : ""} ${className}`}
        title={label}
        onClick={(e) => {
          e.stopPropagation();
          setOpen(true);
        }}
      >
        <QrCode size={15} />
        {compact ? null : <span>{label}</span>}
      </button>
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={title}
        subtitle={subtitle}
        width="sm"
        footer={
          <>
            <div className="spacer" />
            <button className="btn btn-ghost" onClick={() => setOpen(false)}>
              关闭
            </button>
          </>
        }
      >
        <div className="qr-panel">
          <div className="qr-frame">
            <QRCodeSVG
              value={value}
              size={224}
              level="M"
              marginSize={2}
              bgColor="#ffffff"
              fgColor="#0b1424"
            />
          </div>
          <p className="qr-hint">
            用 Clash Verge / sing-box / v2rayN / Shadowrocket 等客户端扫描二维码即可添加订阅。
          </p>
          <div className="qr-import">
            <span className="qr-import-title">手机快捷导入</span>
            <div className="qr-import-grid">
              {clientImportLinks(value, name).map((item) => (
                <a className="btn btn-sm btn-ghost" href={item.href} key={item.label} title={item.hint}>
                  {item.label}
                </a>
              ))}
            </div>
          </div>
          <div className="copy-row qr-link-row">
            <span className="copy-label">订阅链接</span>
            <code>{value}</code>
            <CopyButton value={value} compact label="复制订阅链接" />
          </div>
        </div>
      </Modal>
    </>
  );
}

/* ------------------------------------------------------------------ Badge */

type BadgeTone = "green" | "red" | "amber" | "blue" | "gray" | "purple" | "cyan";

export function Badge({
  children,
  tone = "gray",
  dot = false,
}: {
  children: ReactNode;
  tone?: BadgeTone;
  dot?: boolean;
}) {
  return (
    <span className={`badge badge-${tone}`}>
      {dot ? <i className="badge-dot" /> : null}
      {children}
    </span>
  );
}

/* ----------------------------------------------------------------- Toggle */

export function Toggle({
  checked,
  onChange,
  label,
  disabled,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label?: string;
  disabled?: boolean;
}) {
  return (
    <label className={`toggle-row ${disabled ? "is-disabled" : ""}`}>
      <button
        type="button"
        className={`toggle ${checked ? "is-on" : ""}`}
        role="switch"
        aria-checked={checked}
        disabled={disabled}
        onClick={() => onChange(!checked)}
      >
        <span />
      </button>
      {label ? <span className="toggle-label">{label}</span> : null}
    </label>
  );
}

/* ------------------------------------------------------------------ Field */

export function Field({
  label,
  hint,
  children,
  required,
  wide,
}: {
  label: string;
  hint?: ReactNode;
  children: ReactNode;
  required?: boolean;
  wide?: boolean;
}) {
  return (
    <label className={`field ${wide ? "field-wide" : ""}`}>
      <span className="field-label">
        {label}
        {required ? <em>*</em> : null}
      </span>
      {children}
      {hint ? <span className="field-hint">{hint}</span> : null}
    </label>
  );
}

/* ------------------------------------------------------------- PageHeader */

export function PageHeader({
  title,
  subtitle,
  actions,
}: {
  title: string;
  subtitle?: string;
  actions?: ReactNode;
}) {
  return (
    <div className="page-header">
      <div>
        <h1>{title}</h1>
        {subtitle ? <p>{subtitle}</p> : null}
      </div>
      {actions ? <div className="page-actions">{actions}</div> : null}
    </div>
  );
}

/* -------------------------------------------------------------- EmptyState */

export function EmptyState({
  icon,
  title,
  description,
  action,
}: {
  icon: ReactNode;
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="empty-state">
      <div className="empty-icon">{icon}</div>
      <h3>{title}</h3>
      <p>{description}</p>
      {action ? <div className="empty-action">{action}</div> : null}
    </div>
  );
}

/* ------------------------------------------------------------ LoadingBlock */

export function LoadingBlock({ label = "加载中…" }: { label?: string }) {
  return (
    <div className="loading-block">
      <Loader2 className="spin" size={20} />
      <span>{label}</span>
    </div>
  );
}

export function SkeletonRows({ rows = 4 }: { rows?: number }) {
  return (
    <div className="skeleton-list">
      {Array.from({ length: rows }).map((_, i) => (
        <div className="skeleton-row" key={i}>
          <div className="skeleton skeleton-avatar" />
          <div className="skeleton-lines">
            <div className="skeleton" style={{ width: `${40 + ((i * 13) % 35)}%` }} />
            <div className="skeleton skeleton-sm" style={{ width: `${20 + ((i * 9) % 25)}%` }} />
          </div>
        </div>
      ))}
    </div>
  );
}

/* ------------------------------------------------------------------- Tabs */

export function Tabs<T extends string>({
  value,
  onChange,
  items,
}: {
  value: T;
  onChange: (value: T) => void;
  items: { value: T; label: string; count?: number }[];
}) {
  return (
    <div className="tabs">
      {items.map((item) => (
        <button
          key={item.value}
          type="button"
          className={`tab ${item.value === value ? "is-active" : ""}`}
          onClick={() => onChange(item.value)}
        >
          {item.label}
          {typeof item.count === "number" ? <span className="tab-count">{item.count}</span> : null}
        </button>
      ))}
    </div>
  );
}

/* ---------------------------------------------------------------- Progress */

export function ProgressBar({
  percent,
  tone = "blue",
  className = "",
}: {
  percent: number;
  tone?: "blue" | "green" | "amber" | "red";
  className?: string;
}) {
  const width = Math.max(0, Math.min(100, percent));
  return (
    <div className={`progress ${className}`}>
      <div className={`progress-fill tone-${tone}`} style={{ width: `${width}%` }} />
    </div>
  );
}

/* -------------------------------------------------------------- AreaChart */

export function UsageChart({
  data,
  metric = "traffic_bytes",
  height = 190,
  tone = "blue",
}: {
  data: DailyUsage[];
  metric?: "traffic_bytes" | "delivered_bytes" | "requests";
  height?: number;
  tone?: "blue" | "violet";
}) {
  const gradientId = useId().replace(/:/g, "");
  const width = 760;
  const padding = { top: 18, right: 14, bottom: 28, left: 14 };
  const innerW = width - padding.left - padding.right;
  const innerH = height - padding.top - padding.bottom;
  const values = data.map((d) => Number(d[metric] || 0));
  const max = Math.max(1, ...values);
  const points = useMemo(() => {
    if (data.length === 0) return [];
    return data.map((d, i) => {
      const x =
        data.length === 1
          ? padding.left + innerW / 2
          : padding.left + (i / (data.length - 1)) * innerW;
      const v = Number(d[metric] || 0);
      const y = padding.top + innerH - (v / max) * innerH;
      return { x, y, value: v, day: d.day };
    });
  }, [data, metric, max, innerH, innerW]);

  if (data.length === 0) {
    return <div className="chart-empty">暂无数据</div>;
  }
  const line = points.map((p, i) => `${i === 0 ? "M" : "L"}${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(" ");
  const area = `${line} L${points[points.length - 1].x.toFixed(1)},${padding.top + innerH} L${points[0].x.toFixed(1)},${padding.top + innerH} Z`;
  const gridCount = 4;
  const labels = [0, Math.floor((data.length - 1) / 2), data.length - 1].filter(
    (v, i, arr) => arr.indexOf(v) === i,
  );
  const color = tone === "violet" ? "#a78bfa" : "#38bdf8";

  return (
    <div className="chart-wrap">
      <svg viewBox={`0 0 ${width} ${height}`} className="chart" style={{ height }} role="img">
        <defs>
          <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={color} stopOpacity="0.35" />
            <stop offset="100%" stopColor={color} stopOpacity="0.01" />
          </linearGradient>
        </defs>
        {Array.from({ length: gridCount + 1 }).map((_, i) => {
          const y = padding.top + (innerH / gridCount) * i;
          return (
            <line
              key={i}
              x1={padding.left}
              x2={width - padding.right}
              y1={y}
              y2={y}
              stroke="rgba(255,255,255,0.055)"
              strokeDasharray="3 5"
            />
          );
        })}
        <path d={area} fill={`url(#${gradientId})`} />
        <path d={line} fill="none" stroke={color} strokeWidth="2.2" strokeLinejoin="round" />
        {points.map((p) => (
          <g key={p.day}>
            <circle cx={p.x} cy={p.y} r="7" fill="transparent">
              <title>{`${p.day} · ${metric === "requests" ? `${p.value} 次` : formatBytes(p.value)}`}</title>
            </circle>
            <circle cx={p.x} cy={p.y} r="2.6" fill={color} opacity="0.9" />
          </g>
        ))}
        {labels.map((idx) => (
          <text
            key={idx}
            x={points[idx].x}
            y={height - 8}
            fill="rgba(148,163,184,0.8)"
            fontSize="10.5"
            textAnchor={idx === 0 ? "start" : idx === data.length - 1 ? "end" : "middle"}
          >
            {relativeDay(data[idx].day)}
          </text>
        ))}
      </svg>
      <div className="chart-summary">
        <span>峰值 {metric === "requests" ? `${max} 次` : formatBytes(max)}</span>
        <span>
          合计{" "}
          {metric === "requests"
            ? `${values.reduce((a, b) => a + b, 0)} 次`
            : formatBytes(values.reduce((a, b) => a + b, 0))}
        </span>
      </div>
    </div>
  );
}

/* ------------------------------------------------------------- ErrorBanner */

export function ErrorBanner({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div className="error-banner">
      <div>
        <strong>加载失败</strong>
        <p>{message}</p>
      </div>
      {onRetry ? (
        <button className="btn btn-ghost" onClick={onRetry}>
          重试
        </button>
      ) : null}
    </div>
  );
}

/* --------------------------------------------------------- ConfirmContext */

interface ConfirmOptions {
  title: string;
  message: string;
  confirmLabel?: string;
  danger?: boolean;
}

const ConfirmContext = createContext<((opts: ConfirmOptions) => Promise<boolean>) | null>(null);

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<
    (ConfirmOptions & { resolve: (value: boolean) => void }) | null
  >(null);

  const confirm = (opts: ConfirmOptions) =>
    new Promise<boolean>((resolve) => setState({ ...opts, resolve }));

  const close = (value: boolean) => {
    state?.resolve(value);
    setState(null);
  };

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      <Modal
        open={Boolean(state)}
        onClose={() => close(false)}
        title={state?.title || "确认操作"}
        width="sm"
        footer={
          <>
            <button className="btn btn-ghost" onClick={() => close(false)}>
              取消
            </button>
            <button
              className={`btn ${state?.danger ? "btn-danger" : "btn-primary"}`}
              onClick={() => close(true)}
            >
              {state?.confirmLabel || "确认"}
            </button>
          </>
        }
      >
        <p className="confirm-message">{state?.message}</p>
      </Modal>
    </ConfirmContext.Provider>
  );
}

export function useConfirm() {
  const ctx = useContext(ConfirmContext);
  if (!ctx) throw new Error("useConfirm must be used inside ConfirmProvider");
  return ctx;
}
