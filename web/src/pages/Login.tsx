import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { ArrowRight, Eye, EyeOff, GitBranch, Layers, LockKeyhole, ShieldCheck, User } from "lucide-react";
import { useAuth } from "../context/AuthContext";

export function LoginPage() {
  const { user, siteName, login } = useAuth();
  const navigate = useNavigate();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (user) navigate("/", { replace: true });
  }, [user, navigate]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    if (!username || !password) {
      setError("请输入用户名和密码");
      return;
    }
    setBusy(true);
    try {
      await login(username, password);
      navigate("/", { replace: true });
    } catch (err) {
      setError(err instanceof Error ? err.message : "登录失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="login-page">
      <div className="login-visual">
        <div className="orb orb-a" />
        <div className="orb orb-b" />
        <div className="grid-overlay" />
        <div className="login-brand">
          <div className="brand-mark large">
            <svg viewBox="0 0 64 64" width="30" height="30" aria-hidden>
              <path
                d="M18 22h22a8 8 0 0 1 0 16H24a6 6 0 0 0 0 12h22"
                fill="none"
                stroke="currentColor"
                strokeWidth="7"
                strokeLinecap="round"
              />
            </svg>
          </div>
          <span>{siteName}</span>
        </div>
        <div className="login-copy">
          <span className="eyebrow">SUBSCRIPTION HUB</span>
          <h1>
            把杂乱的机场订阅，
            <br />
            收束成一个<span>可控的分发入口</span>。
          </h1>
          <p>
            抓取、转换、缓存、分发。一个面板管理所有上游，给每个接收者单独额度和期限。
          </p>
          <div className="login-features">
            <div>
              <Layers size={18} />
              <div>
                <strong>多格式转换</strong>
                <span>Clash / sing-box / Base64 / Surge</span>
              </div>
            </div>
            <div>
              <GitBranch size={18} />
              <div>
                <strong>自定义适配器</strong>
                <span>JavaScript 兼容非标准机场</span>
              </div>
            </div>
            <div>
              <ShieldCheck size={18} />
              <div>
                <strong>分发与计量</strong>
                <span>独立 token、流量额度与到期</span>
              </div>
            </div>
          </div>
        </div>
        <div className="login-foot">
          <span>SubHub · self-hosted</span>
          <span>SQLite · Go · React</span>
        </div>
      </div>

      <div className="login-panel">
        <form className="login-card" onSubmit={submit}>
          <div className="login-card-head">
            <span className="eyebrow">管理员登录</span>
            <h2>欢迎回来</h2>
            <p>使用你的 SubHub 管理账号继续。</p>
          </div>
          {error ? <div className="form-error">{error}</div> : null}
          <label className="login-field">
            <span>用户名</span>
            <div className="input-with-icon">
              <User size={16} />
              <input
                value={username}
                autoFocus
                autoComplete="username"
                placeholder="admin"
                onChange={(e) => setUsername(e.target.value)}
              />
            </div>
          </label>
          <label className="login-field">
            <span>密码</span>
            <div className="input-with-icon">
              <LockKeyhole size={16} />
              <input
                value={password}
                type={showPassword ? "text" : "password"}
                autoComplete="current-password"
                placeholder="••••••••"
                onChange={(e) => setPassword(e.target.value)}
              />
              <button
                type="button"
                className="input-icon-btn"
                onClick={() => setShowPassword((v) => !v)}
                aria-label={showPassword ? "隐藏密码" : "显示密码"}
              >
                {showPassword ? <EyeOff size={16} /> : <Eye size={16} />}
              </button>
            </div>
          </label>
          <button className="btn btn-primary login-submit" disabled={busy} type="submit">
            {busy ? "登录中…" : "进入控制台"}
            {busy ? null : <ArrowRight size={16} />}
          </button>
          <p className="login-hint">
            首次部署请使用初始化账号登录，并在登录后立即修改密码。
          </p>
        </form>
      </div>
    </div>
  );
}
