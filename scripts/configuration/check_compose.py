"""Render local Compose with synthetic inputs and validate service key sets.

No real environment files are loaded. Output contains only service/key names.
"""
import argparse
import json
import os
import pathlib
import re
import secrets
import subprocess
import tempfile

from catalog import ROOT, build


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--validator", required=True, help="built contract/cmd/configcheck binary")
    args = parser.parse_args()
    directory = ROOT / "ee/infra/docker"
    catalog = build()
    inputs = dict(os.environ)
    # Remove inherited application settings, including local credential inputs.
    keys = set()
    for path in directory.glob("*.yml"):
        keys.update(re.findall(r'\$\{([A-Z][A-Z0-9_]*)', path.read_text(encoding="utf-8")))
    for key in keys:
        inputs.pop(key, None)
    inputs["TOKEVO_ENVIRONMENT"] = "dev"
    inputs["TOKEVO_GATEWAY_HTTP_PORT"] = "18180"
    inputs["JWT_SIGNING_SECRET"] = secrets.token_hex(32)
    for path in directory.glob("*.yml"):
        for key in re.findall(r'\$\{([A-Z][A-Z0-9_]*):\?', path.read_text(encoding="utf-8")):
            inputs[key] = secrets.token_hex(32)
    with tempfile.TemporaryDirectory() as temp:
        env_file = pathlib.Path(temp) / "empty.env"
        env_file.write_text("")
        for overlays in [[], ["compose.preview.yml", "compose.billing-dev.yml"],
                         ["compose.dev-full.yml"],
                         ["compose.preview.yml", "compose.billing-dev.yml", "compose.customer-ux.yml"],
                         ["compose.preview.yml", "compose.keycloak.yml"],
                         ["compose.mcp.local.json"], ["compose.isolated.local.yml"]]:
            inputs["TOKEVO_GATEWAY_HTTP_PORT"] = "38080" if "compose.customer-ux.yml" in overlays else "18180"
            inputs["GATEWAY_HTTP_PORT"] = inputs["TOKEVO_GATEWAY_HTTP_PORT"]
            command = ["docker", "compose", "--env-file", str(env_file), "-f", "compose.yml"]
            for overlay in overlays:
                command += ["-f", overlay]
            command += ["--profile", "full", "config", "--format", "json"]
            result = subprocess.run(command, cwd=directory, env=inputs, capture_output=True, text=True)
            if result.returncode:
                raise SystemExit("Compose render failed (details suppressed)")
            rendered = json.loads(result.stdout)
            for service in ["gateway", "auth", "core", "billing"]:
                workload = rendered["services"]["tokevo-" + service]
                values = workload["environment"]
                allowed = {e["runtime"] for e in catalog["entries"] if e["service"] == service}
                unknown = set(values) - allowed
                if unknown:
                    raise SystemExit("Misplaced Compose keys: " + ",".join(sorted(unknown)))
                checked = subprocess.run([args.validator, "-service", service, "-stdin-json"], input=json.dumps(values), capture_output=True, text=True)
                if checked.returncode:
                    # Validator contract guarantees name-only diagnostics.
                    raise SystemExit(service + ": " + checked.stderr.strip())
            # Only the gateway and the web apps may publish on every interface by default.
            for name, definition in rendered["services"].items():
                if name in {"tokevo-gateway", "web", "admin", "docs"}:
                    continue
                for port in definition.get("ports", []):
                    if port.get("host_ip") != "127.0.0.1":
                        raise SystemExit(name + " publishes a host port beyond loopback by default")
            gateway = rendered["services"]["tokevo-gateway"]
            if not any(p["target"] == int(inputs["TOKEVO_GATEWAY_HTTP_PORT"]) for p in gateway["ports"]):
                raise SystemExit("Canonical gateway port did not reach port bindings")
            if inputs["TOKEVO_GATEWAY_HTTP_PORT"] not in json.dumps(gateway["healthcheck"]):
                raise SystemExit("Canonical gateway port did not reach healthcheck")
    print("All seven Compose combinations: scoped keys, startup validation and loopback-only backing services passed")


if __name__ == "__main__":
    main()
