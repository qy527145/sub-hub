import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";

// Single source of local runtime settings. scripts/dev.ts hands the result to
// both the Go API and Vite, so changing the port here is the only edit needed.
// Environment variables still win, which keeps one-off overrides working.

const root = join(import.meta.dir, "..");
const configPath = join(root, "subhub.config.json");

export type LocalConfig = {
  addr: string;
  apiPort: number;
  webPort: number;
  db: string;
};

const defaults = {
  addr: "127.0.0.1:8080",
  webPort: 5173,
  db: "data/subhub.db",
};

function parsePort(addr: string): number {
  const idx = addr.lastIndexOf(":");
  const port = idx >= 0 ? Number(addr.slice(idx + 1)) : NaN;
  if (!Number.isInteger(port) || port <= 0 || port > 65535) {
    throw new Error(`subhub.config.json: "addr" 需要是 host:port 形式，当前为 ${JSON.stringify(addr)}`);
  }
  return port;
}

export function loadConfig(): LocalConfig {
  let file: Partial<typeof defaults> = {};
  if (existsSync(configPath)) {
    try {
      file = JSON.parse(readFileSync(configPath, "utf8"));
    } catch (err) {
      throw new Error(`无法解析 ${configPath}: ${(err as Error).message}`);
    }
  } else {
    console.warn(`\x1b[33m[config]\x1b[0m 未找到 subhub.config.json，使用内置默认值`);
  }

  const addr = process.env.SUBHUB_ADDR || file.addr || defaults.addr;
  const db = process.env.SUBHUB_DB || file.db || defaults.db;
  const webPort = Number(process.env.SUBHUB_WEB_PORT || file.webPort || defaults.webPort);
  if (!Number.isInteger(webPort) || webPort <= 0 || webPort > 65535) {
    throw new Error(`subhub.config.json: "webPort" 不是合法端口`);
  }
  const apiPort = parsePort(addr);
  if (webPort === apiPort) {
    throw new Error(`subhub.config.json: "webPort" (${webPort}) 不能与 API 端口相同`);
  }
  return { addr, apiPort, webPort, db };
}

export { root };
