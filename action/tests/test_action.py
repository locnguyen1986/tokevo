import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

ACTION = Path(__file__).resolve().parents[1]
RUN = "448a1b96-e742-4ffc-91fd-d9811333743f"
OTHER = "7c1f0a52-1111-4222-8333-944455556666"
NOW = "2099-01-01T00:00:00Z"

GH = """#!/usr/bin/env python3
import json, os, sys
state = os.environ["STUB"]
args, method, path, body = sys.argv[2:], "GET", None, None
i = 0
while i < len(args):
    if args[i] == "-X": method = args[i + 1]; i += 1
    elif args[i] == "--input": body = json.load(sys.stdin)
    elif args[i] == "--jq": i += 1
    elif path is None: path = args[i]
    i += 1
data = json.load(open(state))
data["calls"].append([method, path, body, os.environ.get("GH_TOKEN")])
out = None
if path == "user": sys.exit(1)
if "/pulls?" in path: out = data["pulls"]
elif method == "GET": out = data["comments"] if "page=1" in path.split("per_page=100&")[1] else []
elif method == "POST": data["comments"].append({"id": 9, "user": {"login": "github-actions[bot]"}, "body": body["body"]})
elif method == "PATCH":
    for c in data["comments"]:
        if path.endswith("/" + str(c["id"])): c["body"] = body["body"]
json.dump(data, open(state, "w"))
print(json.dumps(out))
"""

TOKEVO = """#!/usr/bin/env python3
import json, os, subprocess, sys
args = sys.argv[1:]
split = args.index("--")
json.dump({"args": args[:split], "leaked": "INPUT_GITHUB_TOKEN" in os.environ}, open(os.environ["STUB"] + ".cli", "w"))
code = subprocess.run(args[split + 1:]).returncode
if os.environ.get("REPORT"): open(args[args.index("--report") + 1], "w").write(os.environ["REPORT"])
sys.exit(code)
"""

CURL = """#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
json.dump({"config": sys.stdin.read(), "body": json.loads(args[args.index("--data-binary") + 1]), "url": args[-1], "args": args}, open(os.environ["STUB"] + ".curl", "w"))
open(args[args.index("-o") + 1], "w").write("no such run")
print(os.environ.get("STATUS", "201"), end="")
"""


def report(**over):
    return json.dumps({"run_id": RUN, "state": "completed", "exit_code": 0, "requests": 12, "tokens": 900, "cost_usd": "4.2", "budget_usd": "5", "budget_reached": False} | over)


def pull(number, ref="feature", created=NOW, repo="acme/shop"):
    return {"number": number, "created_at": created, "head": {"ref": ref, "repo": {"full_name": repo}}}


class Action(unittest.TestCase):
    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())
        for name, text in {"gh": GH, "tokevo": TOKEVO, "curl": CURL}.items():
            (self.dir / name).write_text(text)
            (self.dir / name).chmod(0o755)
        self.state = self.dir / "state.json"
        self.start(pulls=[], comments=[])

    def start(self, **data):
        self.state.write_text(json.dumps({"calls": [], "pulls": [], "comments": []} | data))

    def go(self, event=None, **env):
        (self.dir / "event.json").write_text(json.dumps(event or {}))
        (self.dir / "output").write_text("")
        base = {
            "PATH": f"{self.dir}:{os.environ['PATH']}", "HOME": str(self.dir), "STUB": str(self.state), "GITHUB_REPOSITORY": "acme/shop", "GITHUB_RUN_ID": "77", "GITHUB_RUN_ATTEMPT": "1",
            "GITHUB_JOB": "build", "GITHUB_ACTION": "tokevo", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_EVENT_PATH": str(self.dir / "event.json"), "GITHUB_OUTPUT": str(self.dir / "output"),
            "GITHUB_ACTION_PATH": str(ACTION), "TOKEVO_API_KEY": "tk-secret", "TOKEVO_BASE_URL": "https://tokevo.example/", "INPUT_RUN": "", "INPUT_BUDGET": "", "INPUT_MODEL": "", "INPUT_NAME": "factory",
            "INPUT_PULL_REQUEST": "", "INPUT_COMMENT": "true", "INPUT_GITHUB_TOKEN": "gh-secret", "INPUT_VERSION": "latest", "REPORT": report(),
        }
        done = subprocess.run(["bash", str(ACTION / "tokevo.sh")], cwd=self.dir, env=base | env, capture_output=True, text=True)
        self.outputs = dict(line.split("=", 1) for line in (self.dir / "output").read_text().splitlines())
        return done

    def data(self):
        return json.loads(self.state.read_text())

    def test_a_run_gets_its_options_and_its_cost_goes_on_the_pull_request(self):
        self.start(pulls=[pull(4)])
        done = self.go(INPUT_RUN="echo 'it runs'", INPUT_BUDGET="5", INPUT_MODEL="glm-5")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        self.assertIn("it runs", done.stdout)
        cli = json.loads(Path(f"{self.state}.cli").read_text())
        for pair in (["--budget", "5"], ["--model", "glm-5"], ["--id", "github:acme/shop:77:1:build:tokevo"]):
            self.assertEqual(cli["args"][cli["args"].index(pair[0]) + 1], pair[1])
        self.assertFalse(cli["leaked"], "the factory does not get the token that writes the comment")
        self.assertEqual(self.outputs, {"run-id": RUN, "cost": "4.2", "budget-reached": "false", "pull-request": "4"})
        [comment] = self.data()["comments"]
        self.assertIn("cost $4.20**, in 1 run.", comment["body"])
        self.assertIn("| [factory](https://github.com/acme/shop/actions/runs/77) | completed | $4.20 | $5.00 | 12 |", comment["body"])
        self.assertEqual({c[3] for c in self.data()["calls"]}, {"gh-secret"})

    def test_a_second_run_joins_the_same_comment(self):
        event = {"pull_request": {"number": 4}}
        self.go(event, INPUT_RUN="true")
        self.go(event, INPUT_RUN="true", REPORT=report(run_id=OTHER, cost_usd="0.004", budget_usd=None, budget_reached=True))
        [comment] = self.data()["comments"]
        self.assertIn("cost $4.20**, in 2 runs.", comment["body"])
        self.assertIn("| stopped at its budget | less than $0.01 | none | 12 |", comment["body"])
        self.assertEqual(comment["body"].count("<!-- tokevo-run: "), 2)

    def test_the_command_keeps_its_exit_code_and_a_failed_comment_does_not_change_it(self):
        self.assertEqual(self.go(INPUT_RUN="exit 9").returncode, 9)
        (self.dir / "gh").write_text("#!/bin/sh\nexit 1\n")
        done = self.go({"pull_request": {"number": 4}}, INPUT_RUN="true")
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        self.assertIn("pull-requests: write", done.stdout)

    def test_no_report_is_a_failure(self):
        self.assertEqual(self.go(INPUT_RUN="true", REPORT="").returncode, 1)

    def test_a_run_without_requests_says_so_and_writes_nothing(self):
        done = self.go({"pull_request": {"number": 4}}, INPUT_RUN="true", REPORT=report(requests=0, cost_usd="0"))
        self.assertIn("login of their own", done.stdout)
        self.assertEqual(self.data()["calls"], [])

    def test_which_pull_request(self):
        old = "2020-01-01T00:00:00Z"
        for pulls, given, want in (
            ([pull(4), pull(5, created=old)], "", "4"),
            ([pull(5, created=old)], "", None),
            ([pull(4), pull(6)], "", None),
            ([pull(4), pull(6)], "6", "6"),
            ([pull(4)], "4; rm -rf /", None),
        ):
            with self.subTest(pulls=len(pulls), given=given):
                self.start(pulls=pulls)
                self.assertEqual(self.go(INPUT_RUN="true", INPUT_PULL_REQUEST=given).returncode, 0)
                self.assertEqual(self.outputs.get("pull-request"), want)
                self.assertEqual(len(self.data()["comments"]), 1 if want else 0)

    def merged(self, **over):
        return {"action": "closed", "pull_request": {"number": 4, "merged": True, "merge_commit_sha": "abc", "title": "Add $(checkout)", "html_url": "https://github.com/acme/shop/pull/4", "merged_at": "2026-12-30T10:00:00Z", "additions": 10, "deletions": 2, "changed_files": 3} | over}

    def test_a_merge_reports_the_runs_of_its_own_comment_only(self):
        self.go({"pull_request": {"number": 4}}, INPUT_RUN="true")
        data = self.data()
        data["comments"].insert(0, {"id": 1, "user": {"login": "stranger"}, "body": f"<!-- tokevo:cost -->\n<!-- tokevo-run: {OTHER} {{}} -->"})
        self.start(comments=data["comments"])
        done = self.go(self.merged())
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        sent = json.loads(Path(f"{self.state}.curl").read_text())
        self.assertEqual(sent["url"], "https://tokevo.example/v1/outcomes")
        self.assertEqual(sent["body"]["run_ids"], [RUN])
        self.assertEqual(sent["body"] | {"run_ids": 0}, {"kind": "pr_merged", "source": "github_action", "external_id": "github:acme/shop#4", "repo": "acme/shop", "ref": "abc", "title": "Add $(checkout)", "url": "https://github.com/acme/shop/pull/4", "occurred_at": "2026-12-30T10:00:00Z", "run_ids": 0, "metrics": {"loc_added": 10, "loc_deleted": 2, "files_changed": 3}})
        self.assertIn("Bearer tk-secret", sent["config"])
        self.assertNotIn("tk-secret", " ".join(sent["args"]))
        self.assertEqual(self.go(self.merged(), STATUS="409").returncode, 1)

    def test_nothing_to_report(self):
        for event, env, says in (
            (self.merged(merged=False), {}, "without a merge"),
            (self.merged(), {}, "No Tokevo run"),
            (self.merged(), {"TOKEVO_API_KEY": ""}, "forks get no secrets"),
        ):
            done = self.go(event, **env)
            self.assertEqual(done.returncode, 0, done.stderr)
            self.assertIn(says, done.stdout)
        self.assertEqual(self.go({"action": "opened"}).returncode, 1)
        self.assertEqual(self.go(INPUT_RUN="true", TOKEVO_API_KEY="").returncode, 1)


if __name__ == "__main__":
    unittest.main()
