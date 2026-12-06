export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

type RequestOptions = Omit<RequestInit, "body"> & {
  body?: BodyInit | null;
  json?: unknown;
};

async function request<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const headers = new Headers(options.headers);
  headers.set("X-Requested-With", "subhub");
  headers.set("Accept", "application/json");
  let body = options.body;
  if ("json" in options) {
    headers.set("Content-Type", "application/json");
    body = JSON.stringify(options.json ?? {});
  }
  const res = await fetch(`/api${path}`, {
    ...options,
    headers,
    body,
    credentials: "include",
  });
  if (res.status === 401) {
    window.dispatchEvent(new Event("subhub:unauthorized"));
  }
  const contentType = res.headers.get("content-type") || "";
  let payload: unknown = null;
  if (contentType.includes("application/json")) {
    payload = await res.json().catch(() => null);
  } else {
    payload = await res.text().catch(() => "");
  }
  if (!res.ok) {
    let message = `请求失败 (${res.status})`;
    if (payload && typeof payload === "object" && "error" in payload) {
      message = String((payload as { error: unknown }).error);
    } else if (typeof payload === "string" && payload.trim()) {
      message = payload.trim();
    }
    throw new ApiError(message, res.status);
  }
  return payload as T;
}

export const api = {
  get: <T>(path: string) => request<T>(path),
  post: <T>(path: string, json?: unknown) => request<T>(path, { method: "POST", json }),
  put: <T>(path: string, json?: unknown) => request<T>(path, { method: "PUT", json }),
  patch: <T>(path: string, json?: unknown) => request<T>(path, { method: "PATCH", json }),
  del: <T>(path: string) => request<T>(path, { method: "DELETE" }),
};

export async function getHealth(): Promise<{ ok: boolean; version: string; site_name: string }> {
  const res = await fetch("/api/health", { headers: { Accept: "application/json" } });
  if (!res.ok) throw new Error("health check failed");
  return res.json();
}
