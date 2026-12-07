import { join } from "node:path";
import { mkdirSync } from "node:fs";

const root = join(import.meta.dir, "..");
const isWindows = process.platform === "win32";
const out = join(root, "bin", isWindows ? "sub-hub.exe" : "sub-hub");

mkdirSync(join(root, "bin"), { recursive: true });

console.log("\x1b[36m[build]\x1b[0m building frontend (web/dist)");
const web = Bun.spawnSync(["bun", "run", "build"], {
  cwd: join(root, "web"),
  stdout: "inherit",
  stderr: "inherit",
  env: process.env,
});
if (web.exitCode !== 0) {
  console.error("\x1b[31m[build]\x1b[0m frontend build failed");
  process.exit(web.exitCode || 1);
}

let version = "dev";
try {
  const proc = Bun.spawnSync(["git", "rev-parse", "--short", "HEAD"], {
    cwd: root,
    stdout: "pipe",
    stderr: "ignore",
  });
  const text = proc.stdout.toString().trim();
  if (text) version = text;
} catch {
  // not a git checkout
}

console.log(`\x1b[36m[build]\x1b[0m building Go binary (${version})`);
const go = Bun.spawnSync(
  [
    "go",
    "build",
    "-trimpath",
    "-ldflags",
    `-s -w -X main.version=${version}`,
    "-o",
    out,
    ".",
  ],
  { cwd: root, stdout: "inherit", stderr: "inherit" },
);
if (go.exitCode !== 0) {
  console.error("\x1b[31m[build]\x1b[0m Go build failed");
  process.exit(go.exitCode || 1);
}

console.log(`\x1b[32m[build]\x1b[0m done → ${out}`);
console.log(`\x1b[90mrun: bun run start  (address and db from subhub.config.json)\x1b[0m`);
