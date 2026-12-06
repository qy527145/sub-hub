import { join } from "node:path";
import { existsSync } from "node:fs";

const root = join(import.meta.dir, "..");
const isWindows = process.platform === "win32";
const binary = join(root, "bin", isWindows ? "sub-hub.exe" : "sub-hub");
const args = process.argv.slice(2);

const cmd = existsSync(binary) ? [binary, ...args] : ["go", "run", ".", ...args];
console.log(`\x1b[36m[start]\x1b[0m ${cmd.join(" ")}`);
const proc = Bun.spawn(cmd, {
  cwd: root,
  stdout: "inherit",
  stderr: "inherit",
  env: process.env,
});
const code = await proc.exited;
process.exit(code ?? 0);
