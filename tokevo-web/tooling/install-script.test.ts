import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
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
