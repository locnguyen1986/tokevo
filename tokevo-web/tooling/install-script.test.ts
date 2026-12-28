import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { afterEach, expect, it } from "vitest";

const dirs: string[] = [];
afterEach(() => dirs.splice(0).forEach((dir) => rmSync(dir, { recursive: true, force: true })));

function installOn(os: string, arch: string) {
  const dir = mkdtempSync(join(tmpdir(), "install-script-"));
  dirs.push(dir);
  writeFileSync(join(dir, "uname"), `#!/bin/sh\n[ "$1" = "-s" ] && echo ${os} || echo ${arch}\n`);
  chmodSync(join(dir, "uname"), 0o755);
  return spawnSync("bash", [resolve(process.cwd(), "public/install.sh")], {
    encoding: "utf8",
    env: { ...process.env, HOME: dir, PATH: `${dir}:${process.env.PATH}` },
  });
}

it.each([
  ["FreeBSD", "x86_64", "Unsupported OS: freebsd"],
  ["Linux", "riscv64", "Unsupported architecture: riscv64"],
])("says why it stops on %s %s", (os, arch, message) => {
  const run = installOn(os, arch);
  expect(run.status).toBe(1);
  expect(run.stderr).toContain(message);
  expect(run.stderr).toContain("Supported:");
});

function installRelease(args: string[], env: Record<string, string> = {}, aliasExit = 0) {
  const dir = mkdtempSync(join(tmpdir(), "install-script-"));
  dirs.push(dir);
  const releases = join(dir, "releases");
  mkdirSync(releases);
  writeFileSync(join(dir, "uname"), `#!/bin/sh\n[ "$1" = "-s" ] && echo Linux || echo x86_64\n`);
  writeFileSync(join(dir, "id"), "#!/bin/sh\necho 1000\n");
  for (const tool of ["uname", "id"]) chmodSync(join(dir, tool), 0o755);
  const binary = `#!/bin/sh\necho "$@" >> '${dir}/calls'\n[ "$1" != alias ] || exit ${aliasExit}\n`;
  writeFileSync(join(releases, "tokevo-linux-x64"), binary);
  writeFileSync(join(releases, "manifest.json"), JSON.stringify({ "sha256_tokevo-linux-x64": createHash("sha256").update(binary).digest("hex") }));
  const run = spawnSync("bash", [resolve(process.cwd(), "public/install.sh"), "--releases-url", `file://${releases}`, ...args], {
    encoding: "utf8",
    env: { ...process.env, HOME: dir, PATH: `${dir}:${process.env.PATH}`, TOKEVO_SKIP_AUTH: "1", ...env },
  });
  let calls = "";
  try { calls = readFileSync(join(dir, "calls"), "utf8"); } catch { calls = ""; }
  return { run, calls };
}

it("adds the name it was given, from an option or the environment", () => {
  const option = installRelease(["--command-name", "acme"]);
  expect(option.run.status, option.run.stderr).toBe(0);
  expect(option.calls).toBe("alias acme\n");
  expect(installRelease([], { TOKEVO_CLI_COMMAND: "acme" }).calls).toBe("alias acme\n");
  expect(installRelease([]).calls).toBe("");
});

it("keeps the install when the name is refused", () => {
  const { run } = installRelease(["--command-name", "git"], {}, 1);
  expect(run.status).toBe(0);
  expect(run.stdout).toContain("Use 'tokevo' instead of 'git'.");
});
