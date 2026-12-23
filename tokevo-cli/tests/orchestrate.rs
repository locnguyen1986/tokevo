//! `tokevo orchestrate` end to end, with a shell script in place of Claude
//! Code: what is reported as verified, what a stop keeps, and that no agent
//! work is thrown away.
#![cfg(unix)]

use std::os::unix::fs::PermissionsExt;
use std::path::{Path, PathBuf};
use std::process::{Command, Output, Stdio};
use std::time::{Duration, Instant};

struct Stack {
    _dir: tempfile::TempDir,
    home: PathBuf,
    repo: PathBuf,
    session: PathBuf,
    bin: PathBuf,
}

fn git(dir: &Path, args: &[&str]) -> String {
    let out = Command::new("git")
        .args(args)
        .current_dir(dir)
        .output()
        .unwrap();
    assert!(
        out.status.success(),
        "git {args:?}: {}",
        String::from_utf8_lossy(&out.stderr)
    );
    String::from_utf8_lossy(&out.stdout).trim().to_string()
}

/// `agent` is a shell script body run in the agent's work directory with the
/// prompt in `$PROMPT` and the task id in `$TASK`. `batches` gives each task's
/// batch number: task `1.<n>` is the n-th.
fn stack(agent: &str, batches: &[u32], validators: serde_json::Value) -> Stack {
    let dir = tempfile::tempdir().unwrap();
    let root = std::fs::canonicalize(dir.path()).unwrap();
    let [home, repo, session, bin] = ["home", "repo", "session", "bin"].map(|n| root.join(n));
    for path in [&home, &repo, &session.join("runs"), &bin] {
        std::fs::create_dir_all(path).unwrap();
    }
    git(&repo, &["init", "-q", "-b", "main"]);
    for (key, value) in [
        ("user.email", "t@t.t"),
        ("user.name", "t"),
        ("commit.gpgsign", "false"),
    ] {
        git(&repo, &["config", key, value]);
    }
    std::fs::write(repo.join("f.js"), "base\n").unwrap();
    git(&repo, &["add", "."]);
    git(&repo, &["commit", "-qm", "base"]);

    let script = bin.join("claude");
    std::fs::write(
        &script,
        format!(
            "#!/bin/sh\nPROMPT=$(cat)\nTASK=$(printf '%s' \"$PROMPT\" | sed -n 's/^## Task \\([^:]*\\):.*/\\1/p' | head -1)\necho \"$TASK\" >> \"$HOME/calls\"\n{agent}\n"
        ),
    )
    .unwrap();
    std::fs::set_permissions(&script, std::fs::Permissions::from_mode(0o755)).unwrap();

    std::fs::write(session.join("PLAN.md"), "# Plan\n").unwrap();
    let tasks: Vec<_> = batches
        .iter()
        .enumerate()
        .map(|(n, batch)| {
            serde_json::json!({
                "id": format!("1.{}", n + 1), "description": "work", "status": "pending",
                "acceptance_criteria": [], "batch": batch,
            })
        })
        .collect();
    let checklist = serde_json::json!({
        "project_name": "demo",
        "cycle_config": {"validators": validators, "shell_checks": []},
        "phases": [{"id": "phase-1", "name": "Build", "status": "pending", "tasks": tasks}],
    });
    std::fs::write(session.join("runs/CHECKLIST.json"), checklist.to_string()).unwrap();
    Stack {
        _dir: dir,
        home,
        repo,
        session,
        bin,
    }
}

impl Stack {
    fn command(&self, args: &[&str]) -> Command {
        let path = format!(
            "{}:{}",
            self.bin.display(),
            std::env::var("PATH").unwrap_or_default()
        );
        let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
        command
            .args(["orchestrate", "--default-claude", "--session"])
            .arg(&self.session)
            .args(args)
            .current_dir(&self.repo)
            .env("HOME", &self.home)
            .env("PATH", path)
            .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
            .stdin(Stdio::null());
        command
    }

    fn run(&self, args: &[&str]) -> (Output, String) {
        let output = self.command(args).output().unwrap();
        let text = text(&output);
        (output, text)
    }

    fn json(&self, file: &str) -> serde_json::Value {
        let text = std::fs::read_to_string(self.session.join("runs").join(file)).unwrap();
        serde_json::from_str(&text).unwrap()
    }

    fn statuses(&self) -> Vec<String> {
        self.json("CHECKLIST.json")["phases"][0]["tasks"]
            .as_array()
            .unwrap()
            .iter()
            .map(|t| t["status"].as_str().unwrap().to_string())
            .collect()
    }

    fn calls(&self) -> Vec<String> {
        std::fs::read_to_string(self.home.join("calls"))
            .unwrap_or_default()
            .lines()
            .map(str::to_string)
            .collect()
    }
}

fn text(output: &Output) -> String {
    format!(
        "{}{}",
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    )
}

const DONE: &str = r#"echo '{"result":"done"}'"#;
const COMMITS: &str = r#"echo "$TASK" > "t$TASK.js"; git add . >/dev/null; git commit -qm "$TASK" >/dev/null; echo '{"result":"done"}'"#;

#[test]
fn a_stop_leaves_unrun_tasks_pending_and_the_session_resumes() {
    let agent = format!("[ -e \"$HOME/slow\" ] && sleep 2\n{DONE}");
    let stack = stack(&agent, &[1, 2, 3], serde_json::json!([]));
    std::fs::write(stack.home.join("slow"), "").unwrap();
    let child = stack
        .command(&[])
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    let start = Instant::now();
    while stack.calls().is_empty() {
        assert!(start.elapsed() < Duration::from_secs(30), "no agent ran");
        std::thread::sleep(Duration::from_millis(50));
    }
    unsafe { libc::kill(child.id() as i32, libc::SIGINT) };
    let output = child.wait_with_output().unwrap();
    let out = text(&output);
    assert!(!output.status.success(), "{out}");
    assert!(out.contains("--session"), "{out}");
    assert_eq!(stack.json("checkpoint.json")["completed"], false, "{out}");
    assert_eq!(stack.statuses()[1..], ["pending", "pending"], "{out}");
    assert_eq!(stack.calls(), ["1.1"]);

    std::fs::remove_file(stack.home.join("slow")).unwrap();
    let (output, out) = stack.run(&[]);
    assert!(output.status.success(), "{out}");
    assert_eq!(stack.calls(), ["1.1", "1.2", "1.3"]);
    assert_eq!(stack.statuses(), ["verified"; 3]);
    assert_eq!(stack.json("checkpoint.json")["completed"], true);
}

#[test]
fn a_time_limit_leaves_the_session_resumable() {
    let stack = stack(DONE, &[1], serde_json::json!([]));
    let (output, out) = stack.run(&["--max-hours", "0"]);
    assert!(!output.status.success(), "{out}");
    assert_eq!(stack.json("checkpoint.json")["completed"], false, "{out}");
    assert_eq!(stack.statuses(), ["pending"]);
}

#[test]
fn failing_agents_leave_failed_tasks_and_a_failing_exit_status() {
    let stack = stack("echo broken >&2; exit 1", &[1, 2], serde_json::json!([]));
    let (output, out) = stack.run(&[]);
    assert!(!output.status.success(), "{out}");
    assert!(out.contains("0/2 tasks verified"), "{out}");
    assert_eq!(stack.statuses(), ["failed", "failed"]);
    assert_eq!(stack.json("checkpoint.json")["completed"], false);
}

#[test]
fn a_check_that_keeps_failing_fails_its_task_and_fixes_do_not_pile_up() {
    let stack = stack(DONE, &[1], serde_json::json!([]));
    let path = stack.session.join("runs/CHECKLIST.json");
    let mut checklist = stack.json("CHECKLIST.json");
    checklist["cycle_config"]["shell_checks"] =
        serde_json::json!([{"command": "test -e ok", "name": "ok", "frequency": "every_batch"}]);
    std::fs::write(&path, checklist.to_string()).unwrap();
    let mut tasks = Vec::new();
    for _ in 0..2 {
        let (output, out) = stack.run(&[]);
        assert!(!output.status.success(), "{out}");
        assert_eq!(stack.statuses()[0], "failed", "{out}");
        tasks.push(stack.statuses().len());
    }
    assert_eq!(tasks[0], tasks[1], "old fix tasks are replaced");
    // Once the check passes, the task is verified and its old fixes are gone.
    std::fs::write(stack.repo.join("ok"), "").unwrap();
    let (output, out) = stack.run(&[]);
    assert!(output.status.success(), "{out}");
    assert_eq!(stack.statuses(), ["verified"]);
}

#[test]
fn parallel_work_merges_and_leaves_nothing_behind() {
    let stack = stack(COMMITS, &[1, 1], serde_json::json!([]));
    let (output, out) = stack.run(&[]);
    assert!(output.status.success(), "{out}");
    assert!(out.contains("[parallel]"), "{out}");
    for file in ["t1.1.js", "t1.2.js"] {
        assert!(stack.repo.join(file).exists(), "{file}: {out}");
    }
    assert_eq!(
        git(&stack.repo, &["branch", "--format=%(refname:short)"]),
        "main"
    );
}

#[test]
fn local_changes_in_the_checkout_do_not_cost_the_agents_work() {
    let agent = r#"echo "$TASK" >> f.js; git commit -qam "$TASK"; echo '{"result":"done"}'"#;
    let stack = stack(agent, &[1, 1], serde_json::json!([]));
    std::fs::write(stack.repo.join("f.js"), "mine\n").unwrap();
    let (output, out) = stack.run(&[]);
    assert!(output.status.success(), "{out}");
    assert!(out.contains("one task at a time"), "{out}");
    let content = std::fs::read_to_string(stack.repo.join("f.js")).unwrap();
    assert_eq!(content, "mine\n1.1\n1.2\n", "{out}");
}

#[test]
fn files_a_parallel_worker_did_not_commit_are_kept_and_named() {
    let agent = format!(
        "echo 'a{{}}' > style.css; {}",
        COMMITS.replace("git add .", "git add '*.js'")
    );
    let stack = stack(&agent, &[1, 1], serde_json::json!([]));
    let (_, out) = stack.run(&[]);
    assert!(out.contains("Kept worktree"), "{out}");
    let kept: Vec<_> = std::fs::read_dir(stack.repo.join(".tokevo/worktrees"))
        .unwrap()
        .flatten()
        .filter(|entry| entry.path().join("style.css").exists())
        .collect();
    assert_eq!(kept.len(), 2, "{out}");
}

#[test]
fn no_validators_runs_no_validator_and_no_setup_needs_a_checklist() {
    let validators = serde_json::json!([{"template": "reviewer", "frequency": "end_of_phase"}]);
    let stack = stack(DONE, &[1], validators);
    let (output, out) = stack.run(&["--no-validators", "--worker-turns", "3", "-v"]);
    assert!(output.status.success(), "{out}");
    assert!(!out.contains("Validator:"), "{out}");
    assert!(out.contains("--worker-turns has no effect"), "{out}");
    assert!(out.contains("--verbose has no effect"), "{out}");
    assert_eq!(stack.calls(), ["1.1"]);

    std::fs::remove_file(stack.session.join("runs/CHECKLIST.json")).unwrap();
    std::fs::remove_file(stack.session.join("runs/checkpoint.json")).unwrap();
    let (output, out) = stack.run(&["--no-setup"]);
    assert!(!output.status.success(), "{out}");
    assert!(out.contains("--no-setup"), "{out}");
    assert_eq!(stack.calls(), ["1.1"], "no planner ran");
}

#[test]
fn a_missing_plan_or_session_is_named() {
    let stack = stack(DONE, &[1], serde_json::json!([]));
    for args in [
        vec!["--plan", "/no/such/PLAN.md"],
        vec!["--session", "/no/such/session"],
        vec!["status", "--session", "/no/such/session"],
    ] {
        let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
            .args(["orchestrate"])
            .args(&args)
            .current_dir(&stack.repo)
            .env("HOME", &stack.home)
            .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
            .output()
            .unwrap();
        let out = text(&output);
        assert!(!output.status.success(), "{out}");
        assert!(out.contains(args[args.len() - 1]), "{out}");
    }
}
