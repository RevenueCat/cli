#!/usr/bin/env node
// Launcher for the RevenueCat CLI: resolves the prebuilt Go binary for this
// platform (shipped in a sibling @revenuecat/cli-<platform>-<arch> package)
// and hands over execution.
"use strict";
const { execFileSync } = require("child_process");
const { randomUUID } = require("crypto");
const fs = require("fs");
const os = require("os");
const path = require("path");

// True when launched via npx (npm's ephemeral `_npx` cache), not a real install.
function runViaNpx() {
  return __dirname.includes(`${path.sep}_npx${path.sep}`) || process.env.npm_command === "exec";
}

function binaryPath() {
  const key = `${process.platform}-${process.arch}`;
  const name = process.platform === "win32" ? "rc.exe" : "rc";
  try {
    return require.resolve(`@revenuecat/cli-${key}/bin/${name}`);
  } catch (err) {
    console.error(`@revenuecat/cli: no prebuilt binary available for ${key}.`);
    console.error(
      "Supported platforms: darwin-arm64, darwin-x64, linux-arm64, linux-x64, win32-arm64, win32-x64."
    );
    console.error(
      "If your platform is listed, your package manager may have skipped optional dependencies (e.g. --no-optional)."
    );
    console.error(
      "Other install options: `brew install RevenueCat/tap/rc` or https://github.com/RevenueCat/cli/releases"
    );
    process.exit(1);
  }
}

function runBinary(executable, args, env) {
  try {
    execFileSync(executable, args, { stdio: "inherit", env });
    return 0;
  } catch (err) {
    if (typeof err.status === "number") return err.status;
    throw err;
  }
}

function runWindows(executable, args, env) {
  const request = path.join(os.tmpdir(), `rc-update-${randomUUID()}.json`);
  try {
    const status = runBinary(executable, args, { ...env, RC_INTERNAL_UPDATE_REQUEST: request });
    if (status !== 0 || !fs.existsSync(request)) return status;

    // npm can replace the installed executable once it exits. Running the
    // update from a temporary copy keeps the exit status and JSON synchronous.
    const { args: upgradeArgs, version } = JSON.parse(fs.readFileSync(request, "utf8"));
    const temp = fs.mkdtempSync(path.join(os.tmpdir(), "rc-upgrade-"));
    try {
      const copy = path.join(temp, "rc.exe");
      fs.copyFileSync(executable, copy);
      return runBinary(copy, upgradeArgs, {
        ...env,
        RC_INTERNAL_UPDATE_EXECUTABLE: executable,
        RC_INTERNAL_UPDATE_VERSION: version,
      });
    } finally {
      fs.rmSync(temp, { recursive: true, force: true });
    }
  } finally {
    fs.rmSync(request, { force: true });
  }
}

const env = runViaNpx() ? { ...process.env, RC_GUIDED: "1" } : process.env;
const args = process.argv.slice(2);
const executable = binaryPath();
process.exitCode = process.platform === "win32"
  ? runWindows(executable, args, env)
  : runBinary(executable, args, env);
