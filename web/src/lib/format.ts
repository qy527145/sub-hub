export const GB = 1024 ** 3;
export const MB = 1024 ** 2;

export function formatBytes(n: number, digits = 2): string {
  if (!Number.isFinite(n) || n < 0) return "—";
  if (n < 1024) return `${Math.round(n)} B`;
  const units = ["KB", "MB", "GB", "TB", "PB"];
  let value = n / 1024;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx++;
  }
  return `${value.toFixed(value >= 100 ? 0 : value >= 10 ? 1 : digits)} ${units[idx]}`;
}

export function formatQuota(n: number): string {
  if (n <= 0) return "不限";
  return formatBytes(n);
}

export function formatGB(bytes: number): string {
  if (bytes <= 0) return "";
  return String(Math.round((bytes / GB) * 100) / 100);
}

export function gbToBytes(gb: number): number {
  if (!Number.isFinite(gb) || gb <= 0) return 0;
  return Math.round(gb * GB);
}

export function formatDateTime(value?: string | null): string {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  }).format(d);
}

export function formatDate(value?: string | null): string {
  if (!value) return "—";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(d);
}

export function relativeTime(value?: string | null): string {
  if (!value) return "从未";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return "—";
  const diff = Date.now() - d.getTime();
  const abs = Math.abs(diff);
  const suffix = diff >= 0 ? "前" : "后";
  if (abs < 45_000) return diff >= 0 ? "刚刚" : "即将";
  if (abs < 3_600_000) return `${Math.round(abs / 60_000)} 分钟${suffix}`;
  if (abs < 86_400_000) return `${Math.round(abs / 3_600_000)} 小时${suffix}`;
  if (abs < 2_592_000_000) return `${Math.round(abs / 86_400_000)} 天${suffix}`;
  return formatDate(value);
}

export function daysLeft(value?: string | null): number | null {
  if (!value) return null;
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return null;
  return Math.ceil((d.getTime() - Date.now()) / 86_400_000);
}

export function currency(cents: number, code = "CNY"): string {
  try {
    return new Intl.NumberFormat("zh-CN", {
      style: "currency",
      currency: code || "CNY",
      maximumFractionDigits: 2,
    }).format((cents || 0) / 100);
  } catch {
    return `${((cents || 0) / 100).toFixed(2)} ${code}`;
  }
}

export function toDateTimeLocal(value?: string | null): string {
  const d = value ? new Date(value) : null;
  if (!d || Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function localInputToISO(value: string): string {
  if (!value) return "";
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return "";
  return d.toISOString();
}

export function formatLabel(format?: string): string {
  const map: Record<string, string> = {
    auto: "自动识别",
    clash: "Clash YAML",
    "clash-meta": "Clash Meta",
    base64: "Base64 订阅",
    uri: "URI 列表",
    singbox: "sing-box",
    "sing-box": "sing-box",
    v2ray: "V2Ray JSON",
    surge: "Surge",
    ssd: "SSD",
    sip008: "SIP008",
    custom: "自定义 JS",
    "clash-provider": "Clash Provider",
  };
  return map[format || ""] || format || "—";
}

export function statusLabel(status: string): string {
  return (
    {
      active: "正常",
      disabled: "已停用",
      expired: "已到期",
      quota_exceeded: "流量超额",
      paid: "已支付",
      refunded: "已退款",
      pending: "待支付",
    }[status] || status
  );
}

export function resetPeriodLabel(period: string): string {
  return (
    { none: "不重置", daily: "每天", weekly: "每周", monthly: "每月" }[period] || period
  );
}

export function truncateMiddle(value: string, head = 10, tail = 6): string {
  if (!value) return "";
  if (value.length <= head + tail + 3) return value;
  return `${value.slice(0, head)}…${value.slice(-tail)}`;
}

export function relativeDay(day: string): string {
  const d = new Date(`${day}T00:00:00Z`);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}
