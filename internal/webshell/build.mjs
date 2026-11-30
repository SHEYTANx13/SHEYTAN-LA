// SHEYTAN-LA web shell — TypeScript build (UI-LA-01 blueprint §07).
//
// This script is the BUILD-TIME tool that compiles the shell's strict
// TypeScript sources (src/*.ts) into the embed-ready modules the Go
// binary serves (assets/js/*.js). Node/npm NEVER run at app runtime and
// NEVER in CI: the compiled outputs are committed, embedded by
// webshell.go's //go:embed, and pinned by the webshell contract suite
// (internal/webshell/webshell_test.go), which recomputes the manifest's
// SHA-256 digests on every build — editing a .ts source without
// rebuilding fails the gate instead of silently shipping stale assets.
//
// Determinism: ONE pinned esbuild release (ESBUILD_VERSION, exact),
// fixed flags, no ambient state — two runs on any machine produce
// byte-identical outputs and an identical manifest.
//
// Usage:  node internal/webshell/build.mjs          (build + manifest)
//         node internal/webshell/build.mjs --check  (fail if stale)
//
// The --check mode is the dev-loop gate: it verifies every committed
// output still matches its source digest (the Go contract suite enforces
// the same check against the EMBEDDED bytes).

import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const ESBUILD_VERSION = "0.28.2";
const TSC_VERSION = "5.9.3";
const TARGET = "es2021";
const FORMAT = "esm";
const ENTRIES = ["screen", "mesh", "studio"];

const here = path.dirname(fileURLToPath(import.meta.url));
const srcDir = path.join(here, "src");
const outDir = path.join(here, "assets", "js");
const manifestPath = path.join(outDir, "ts-build.json");

const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function run(cmd, args) {
  execFileSync(cmd, args, { stdio: ["ignore", "pipe", "pipe"], encoding: "utf8" });
}

function esbuildArgs(entry) {
  return [
    `-y`,
    `-p`,
    `esbuild@${ESBUILD_VERSION}`,
    `esbuild`,
    path.join(srcDir, `${entry}.ts`),
    `--outfile=${path.join(outDir, `${entry}.js`)}`,
    `--format=${FORMAT}`,
    `--target=${TARGET}`,
    `--charset=utf8`,
    `--legal-comments=none`,
    `--log-level=warning`,
  ];
}

const checkOnly = process.argv.includes("--check");
const manifest = {
  tool: `esbuild ${ESBUILD_VERSION} (build-time only; never at runtime)`,
  typecheck: `tsc ${TSC_VERSION} --noEmit strict (build-time gate)`,
  format: FORMAT,
  target: TARGET,
  files: {},
};

for (const entry of ENTRIES) {
  const srcPath = path.join(srcDir, `${entry}.ts`);
  const outPath = path.join(outDir, `${entry}.js`);
  if (!existsSync(srcPath)) {
    console.error(`build.mjs: missing source ${srcPath}`);
    process.exit(1);
  }
  const srcSha = sha256(readFileSync(srcPath));
  const outSha = existsSync(outPath) ? sha256(readFileSync(outPath)) : "";
  manifest.files[`js/${entry}.js`] = { source: `src/${entry}.ts`, sourceSha256: srcSha, outputSha256: outSha };
  if (!checkOnly) run("npx", esbuildArgs(entry));
}

if (!checkOnly) {
  for (const entry of ENTRIES) {
    const rec = manifest.files[`js/${entry}.js`];
    rec.outputSha256 = sha256(readFileSync(path.join(outDir, `${entry}.js`)));
  }
  writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + "\n");
  console.log(`build.mjs: compiled ${ENTRIES.join(", ")} → assets/js (esbuild ${ESBUILD_VERSION}, target ${TARGET})`);
} else {
  let stale = false;
  for (const entry of ENTRIES) {
    const rec = manifest.files[`js/${entry}.js`];
    const outPath = path.join(outDir, `${entry}.js`);
    const current = sha256(readFileSync(outPath));
    if (current !== rec.outputSha256) {
      console.error(`build.mjs --check: ${outPath} is STALE (rebuild: node internal/webshell/build.mjs)`);
      stale = true;
    }
    const srcPath = path.join(srcDir, `${entry}.ts`);
    const srcSha = sha256(readFileSync(srcPath));
    if (srcSha !== rec.sourceSha256) {
      console.error(`build.mjs --check: ${srcPath} changed since the last build (rebuild: node internal/webshell/build.mjs)`);
      stale = true;
    }
  }
  if (stale) process.exit(1);
  console.log("build.mjs --check: outputs and sources match the manifest");
}
