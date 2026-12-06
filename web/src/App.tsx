import { Navigate, Route, Routes } from "react-router-dom";
import { useAuth } from "./context/AuthContext";
import { Layout } from "./components/Layout";
import { LoginPage } from "./pages/Login";
import { DashboardPage } from "./pages/Dashboard";
import { UpstreamsPage } from "./pages/Upstreams";
import { ProfilesPage } from "./pages/Profiles";
import { RecipientsPage } from "./pages/Recipients";
import { AdaptersPage } from "./pages/Adapters";
import { PlansPage } from "./pages/Plans";
import { LogsPage } from "./pages/Logs";
import { SettingsPage } from "./pages/Settings";

export default function App() {
  const { user, loading, siteName } = useAuth();

  if (loading) {
    return (
      <div className="boot-screen">
        <div className="boot-mark">
          <svg viewBox="0 0 64 64" width="38" height="38" aria-hidden>
            <path
              d="M18 22h22a8 8 0 0 1 0 16H24a6 6 0 0 0 0 12h22"
              fill="none"
              stroke="currentColor"
              strokeWidth="7"
              strokeLinecap="round"
            />
          </svg>
        </div>
        <strong>{siteName}</strong>
        <span>正在连接控制台…</span>
        <div className="boot-bar">
          <i />
        </div>
      </div>
    );
  }

  if (!user) {
    return (
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="*" element={<Navigate to="/login" replace />} />
      </Routes>
    );
  }

  return (
    <Layout>
      <Routes>
        <Route path="/" element={<DashboardPage />} />
        <Route path="/upstreams" element={<UpstreamsPage />} />
        <Route path="/profiles" element={<ProfilesPage />} />
        <Route path="/recipients" element={<RecipientsPage />} />
        <Route path="/adapters" element={<AdaptersPage />} />
        <Route path="/plans" element={<PlansPage />} />
        <Route path="/logs" element={<LogsPage />} />
        <Route path="/settings" element={<SettingsPage />} />
        <Route path="/login" element={<Navigate to="/" replace />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Layout>
  );
}
