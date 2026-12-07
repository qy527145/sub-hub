import { join } from "node:path";
import { existsSync } from "node:fs";
import { loadConfig, root } from "./config.ts";

const isWindows = process.platform === "win32";
const binary = join(root, "bin", isWindows ? "sub-hub.exe" : "sub-hub");
const passthrough = process.argv.slice(2);

// Same precedence as dev: env > subhub.config.json > built-in defaults.
// Explicit -addr / -db on the command line still win inside main.go.
const config = loadConfig();
const cmd = existsSync(binary) ? [binary] : ["go", "run", "."];
const defaultArgs: string[] = [];
if (!passthrough.includes("-addr") && !passthrough.includes("--addr")) {
  defaultArgs.push("-addr", config.addr);
}
if (!passthrough.includes("-db") && !passthrough.includes("--db")) {
  defaultArgs.push("-db", config.db);
}
const fullCmd = [...cmd, ...defaultArgs, ...passthrough];

console.log(`\x1b[36m[start]\x1b[0m ${fullCmd.join(" ")}`);
const proc = Bun.spawn(fullCmd, {
  cwd: root,
  stdout: "inherit",
  stderr: "inherit",
  env: process.env,
});
const code = await proc.exited;
process.exit(code ?? 0);
