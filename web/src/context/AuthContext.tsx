import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { api, getHealth } from "../lib/api";
import type { AuthPayload, User } from "../lib/types";

interface AuthContextValue {
  user: User | null;
  siteName: string;
  version: string;
  loading: boolean;
  login: (username: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
  changePassword: (current: string, next: string) => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [siteName, setSiteName] = useState("SubHub");
  const [version, setVersion] = useState("dev");
  const [loading, setLoading] = useState(true);

  const loadMe = useCallback(async () => {
    try {
      const payload = await api.get<AuthPayload>("/auth/me");
      setUser(payload.user);
      setSiteName(payload.site_name || "SubHub");
      if (payload.version) setVersion(payload.version);
    } catch {
      setUser(null);
    }
  }, []);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const health = await getHealth();
        if (alive) {
          setSiteName(health.site_name || "SubHub");
          setVersion(health.version || "dev");
        }
      } catch {
        // server may still be starting
      }
      await loadMe();
      if (alive) setLoading(false);
    })();
    const onUnauthorized = () => setUser(null);
    window.addEventListener("subhub:unauthorized", onUnauthorized);
    return () => {
      alive = false;
      window.removeEventListener("subhub:unauthorized", onUnauthorized);
    };
  }, [loadMe]);

  const login = useCallback(async (username: string, password: string) => {
    const payload = await api.post<AuthPayload>("/auth/login", { username, password });
    setUser(payload.user);
    setSiteName(payload.site_name || "SubHub");
  }, []);

  const logout = useCallback(async () => {
    try {
      await api.post("/auth/logout");
    } finally {
      setUser(null);
    }
  }, []);

  const changePassword = useCallback(async (current: string, next: string) => {
    await api.post("/auth/password", { current_password: current, new_password: next });
    setUser((prev) => (prev ? { ...prev, must_change_password: false } : prev));
  }, []);

  const value = useMemo(
    () => ({
      user,
      siteName,
      version,
      loading,
      login,
      logout,
      refresh: loadMe,
      changePassword,
    }),
    [user, siteName, version, loading, login, logout, loadMe, changePassword],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used inside AuthProvider");
  return ctx;
}
