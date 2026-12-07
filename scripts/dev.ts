import { readdirSync, watch } from "node:fs";
import { join } from "node:path";
import { loadConfig, root } from "./config.ts";

// Ports come from subhub.config.json (env overrides allowed); see scripts/config.ts.
const config = loadConfig();
const isWindows = process.platform === "win32";

type Proc = ReturnType<typeof Bun.spawn>;

function killTree(proc: Proc | null) {
  if (!proc) return;
  try {
    if (isWindows) {
      Bun.spawnSync(["taskkill", "/pid", String(proc.pid), "/T", "/F"], {
        stdout: "ignore",
        stderr: "ignore",
      });
    } else {
      proc.kill("SIGTERM");
    }
  } catch {
    // process already gone
  }
}

let api: Proc | null = null;
let restartTimer: ReturnType<typeof setTimeout> | null = null;
let shuttingDown = false;

function startApi() {
  console.log(`\x1b[36m[api]\x1b[0m go run .  (http://${config.addr})`);
  api = Bun.spawn(["go", "run", "."], {
    cwd: root,
    env: {
      ...process.env,
      SUBHUB_ADDR: config.addr,
      SUBHUB_DB: config.db,
      SUBHUB_WEB_DIR: process.env.SUBHUB_WEB_DIR ?? "web/dist",
    },
    stdout: "inherit",
    stderr: "inherit",
  });
}

function restartApi(reason: string) {
  if (restartTimer) clearTimeout(restartTimer);
  restartTimer = setTimeout(() => {
    if (shuttingDown) return;
    console.log(`\x1b[33m[api]\x1b[0m restarting (${reason})`);
    killTree(api);
    startApi();
  }, 350);
}

startApi();

// Vite reads these in web/vite.config.ts for its port and API proxy target.
console.log(`\x1b[36m[web]\x1b[0m vite on port ${config.webPort} -> ${config.addr}`);
const web = Bun.spawn(["bun", "run", "dev"], {
  cwd: join(root, "web"),
  env: {
    ...process.env,
    SUBHUB_DEV_WEB_PORT: String(config.webPort),
    SUBHUB_DEV_API_TARGET: `http://${config.addr}`,
  },
  stdout: "inherit",
  stderr: "inherit",
});

// Watch backend Go sources. Vite handles frontend HMR itself.
const watched = new Set<string>();
function watchDir(dir: string) {
  if (watched.has(dir)) return;
  watched.add(dir);
  try {
    watch(dir, (event, filename) => {
      if (!filename || !filename.endsWith(".go")) return;
      restartApi(`${filename} changed`);
    });
  } catch {
    return;
  }
  try {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory() && !entry.name.startsWith(".") && entry.name !== "node_modules") {
        watchDir(join(dir, entry.name));
      }
    }
  } catch {
    // ignore unreadable dirs
  }
}

watch(root, (event, filename) => {
  if (filename && filename.endsWith(".go")) restartApi(`${filename} changed`);
});
watchDir(join(root, "internal"));

function shutdown(code = 0) {
  if (shuttingDown) return;
  shuttingDown = true;
  if (restartTimer) clearTimeout(restartTimer);
  killTree(api);
  web.kill();
  setTimeout(() => process.exit(code), 200);
}

process.on("SIGINT", () => shutdown(0));
process.on("SIGTERM", () => shutdown(0));

const code = await web.exited;
shutdown(code ?? 0);
