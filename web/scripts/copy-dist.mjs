// Copies the Vite build into internal/web/dist so `go build` embeds it.
// Used for local builds; the Dockerfile does the same copy itself.
import { cpSync, readdirSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const webDir = join(dirname(fileURLToPath(import.meta.url)), "..");
const src = join(webDir, "dist");
const dest = join(webDir, "..", "internal", "web", "dist");

for (const entry of readdirSync(dest)) {
  if (entry !== ".gitkeep") rmSync(join(dest, entry), { recursive: true, force: true });
}
cpSync(src, dest, { recursive: true });
console.log(`copied ${src} -> ${dest}`);
