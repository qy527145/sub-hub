import { useEffect, useState, type ReactNode } from "react";
import { NavLink, useLocation } from "react-router-dom";
import {
  Braces,
  CreditCard,
  Database,
  LayoutDashboard,
  LogOut,
  Menu,
  RadioTower,
  ScrollText,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Users,
  X,
  type LucideIcon,
} from "lucide-react";
import { useAuth } from "../context/AuthContext";
import { useToast } from "../context/ToastContext";
import { Field, Modal } from "./ui";

interface NavItem {
  to: string;
  label: string;
  icon: LucideIcon;
}

const groups: { title: string; items: NavItem[] }[] = [
  {
    title: "概览",
    items: [{ to: "/", label: "仪表盘", icon: LayoutDashboard }],
  },
  {
    title: "资源",
    items: [
      { to: "/upstreams", label: "上游订阅", icon: RadioTower },
      { to: "/profiles", label: "订阅转换", icon: SlidersHorizontal },
      { to: "/recipients", label: "分发与计量", icon: Users },
    ],
  },
  {
    title: "运营",
    items: [
      { to: "/adapters", label: "格式适配器", icon: Braces },
      { to: "/plans", label: "套餐与订单", icon: CreditCard },
      { to: "/logs", label: "访问日志", icon: ScrollText },
    ],
  },
  {
    title: "系统",
    items: [{ to: "/settings", label: "设置", icon: Settings }],
  },
];

const pageMeta: Record<string, { title: string; subtitle: string }> = {
  "/": { title: "仪表盘", subtitle: "订阅健康、流量与分发概况" },
  "/upstreams": { title: "上游订阅", subtitle: "抓取、解析并缓存你购买的机场订阅" },
  "/profiles": { title: "订阅转换", subtitle: "组合上游、过滤节点并生成多格式订阅" },
  "/recipients": { title: "分发与计量", subtitle: "把订阅安全地分给他人，控制流量与期限" },
  "/adapters": { title: "格式适配器", subtitle: "用 JavaScript 兼容千奇百怪的非标准机场格式" },
  "/plans": { title: "套餐与订单", subtitle: "定义额度、时长与价格，记录开通流水" },
  "/logs": { title: "访问日志", subtitle: "订阅拉取与流量上报审计" },
  "/settings": { title: "设置", subtitle: "站点、网络、刷新与安全配置" },
};

export function Layout({ children }: { children: ReactNode }) {
  const { user, siteName, version, logout } = useAuth();
  const toast = useToast();
  const location = useLocation();
  const [mobileOpen, setMobileOpen] = useState(false);
  const meta = pageMeta[location.pathname] || pageMeta["/"];

  useEffect(() => {
    setMobileOpen(false);
  }, [location.pathname]);

  return (
    <div className="app-shell">
      <aside className={`sidebar ${mobileOpen ? "is-open" : ""}`}>
        <div className="brand">
          <div className="brand-mark">
            <svg viewBox="0 0 64 64" width="24" height="24" aria-hidden>
              <path
                d="M18 22h22a8 8 0 0 1 0 16H24a6 6 0 0 0 0 12h22"
                fill="none"
                stroke="currentColor"
                strokeWidth="7"
                strokeLinecap="round"
              />
            </svg>
          </div>
          <div className="brand-text">
            <strong>{siteName}</strong>
            <span>SubHub Console</span>
          </div>
          <button
            className="icon-btn sidebar-close"
            onClick={() => setMobileOpen(false)}
            aria-label="关闭菜单"
          >
            <X size={18} />
          </button>
        </div>

        <nav className="nav">
          {groups.map((group) => (
            <div className="nav-group" key={group.title}>
              <span className="nav-title">{group.title}</span>
              {group.items.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.to === "/"}
                  className={({ isActive }) => `nav-link ${isActive ? "is-active" : ""}`}
                >
                  <item.icon size={17} strokeWidth={1.9} />
                  <span>{item.label}</span>
                </NavLink>
              ))}
            </div>
          ))}
        </nav>

        <div className="sidebar-foot">
          <div className="user-card">
            <div className="avatar">{user?.username?.slice(0, 1).toUpperCase() || "A"}</div>
            <div className="user-meta">
              <strong>{user?.username}</strong>
              <span>管理员 · v{version}</span>
            </div>
            <button
              className="icon-btn"
              title="退出登录"
              onClick={async () => {
                await logout();
                toast.info("已退出登录");
              }}
            >
              <LogOut size={17} />
            </button>
          </div>
          <div className="sidebar-note">
            <ShieldCheck size={14} />
            <span>订阅密钥仅通过你的链接分发</span>
          </div>
        </div>
      </aside>

      {mobileOpen ? <div className="sidebar-overlay" onClick={() => setMobileOpen(false)} /> : null}

      <div className="main">
        <header className="topbar">
          <button className="icon-btn mobile-menu" onClick={() => setMobileOpen(true)} aria-label="菜单">
            <Menu size={20} />
          </button>
          <div className="topbar-title">
            <div className="breadcrumb">
              <Database size={12} />
              <span>{siteName}</span>
              <span className="sep">/</span>
              <span>{meta.title}</span>
            </div>
          </div>
          <div className="topbar-actions">
            <div className="live-pill">
              <i />
              服务运行中
            </div>
          </div>
        </header>
        <main className="content">{children}</main>
      </div>

      <ForcePasswordModal />
    </div>
  );
}

function ForcePasswordModal() {
  const { user, changePassword } = useAuth();
  const toast = useToast();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);

  if (!user?.must_change_password) return null;

  return (
    <Modal
      open
      onClose={() => undefined}
      dismissible={false}
      title="先修改默认密码"
      subtitle="当前账号仍在使用初始化密码，修改后才能继续使用面板。"
      width="sm"
      footer={
        <button
          className="btn btn-primary"
          disabled={busy}
          onClick={async () => {
            if (!current || !next) {
              toast.error("请填写当前密码与新密码");
              return;
            }
            if (next.length < 8) {
              toast.error("新密码至少 8 位");
              return;
            }
            if (next !== confirm) {
              toast.error("两次输入的新密码不一致");
              return;
            }
            setBusy(true);
            try {
              await changePassword(current, next);
              toast.success("密码已更新");
            } catch (err) {
              toast.error(err instanceof Error ? err.message : "修改失败");
            } finally {
              setBusy(false);
            }
          }}
        >
          {busy ? "保存中…" : "更新密码"}
        </button>
      }
    >
      <div className="form-stack">
        <Field label="当前密码" required>
          <input
            className="input"
            type="password"
            value={current}
            autoFocus
            onChange={(e) => setCurrent(e.target.value)}
          />
        </Field>
        <Field label="新密码" hint="至少 8 位，建议使用随机生成的长密码。" required>
          <input className="input" type="password" value={next} onChange={(e) => setNext(e.target.value)} />
        </Field>
        <Field label="确认新密码" required>
          <input
            className="input"
            type="password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </Field>
      </div>
    </Modal>
  );
}
