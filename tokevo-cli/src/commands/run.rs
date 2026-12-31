use std::io::Write;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::time::Duration;

use serde_json::{json, Map, Value};

use crate::commands::economics::{request, run_path};
use crate::config::{load_tokevo_config, TokevoConfig};
use crate::launch::agents::normalize_api_endpoint;
use crate::launch::telemetry::{anthropic_custom_headers, init_attribution, RUN_ENV};
use crate::platform::is_windows;
use crate::process;
use crate::ui::logger::{log_warning, say, send_to_stderr};

const SHIMS_ENV: &str = "_TOKEVO_RUN_AGENTS";
const MODEL_ENV: &str = "_TOKEVO_RUN_MODEL";
const SHARED_FILE: &str = ".run.json";
const FROM_THE_CALLER: [&str; 4] = [
    "TOKEVO_API_KEY",
    "TOKEVO_BASE_URL",
    "TOKEVO_BAND",
    "TOKEVO_CAPTURE",
];
const ACCEPTANCE: &str = "The command exits with 0";
const SETTLE_READS: usize = 40;
const SETTLE_PAUSE: Duration = Duration::from_millis(500);

const AGENTS: [(&str, &str); 4] = [
    ("claude", "claude"),
    ("codex", "codex"),
    ("opencode", "opencode"),
    ("dsh", "deepseek-harness"),
];

const NOT_IN_RUNS: [&str; 4] = ["copilot", "droid", "omp", "pi"];

const OWN_COMMANDS: [&str; 17] = [
    "--version",
    "-v",
    "-V",
    "--help",
    "-h",
    "auth",
    "completion",
    "config",
    "doctor",
    "install",
    "login",
    "logout",
    "mcp",
    "plugin",
    "setup-token",
    "update",
    "upgrade",
];

pub struct RunOptions {
    pub command: Vec<String>,
    pub budget: Option<String>,
    pub model: Option<String>,
    pub name: String,
    pub external_id: Option<String>,
    pub tags: Vec<String>,
    pub report: Option<PathBuf>,
}

pub fn valid_budget(raw: &str) -> Result<String, String> {
    let value = raw.trim().trim_start_matches('$');
    let (whole, cents) = value.split_once('.').unwrap_or((value, ""));
    let digits = |s: &str| s.bytes().all(|b| b.is_ascii_digit());
    let ok = !value.is_empty()
        && !whole.is_empty()
        && whole.len() <= 7
        && cents.len() <= 6
        && digits(whole)
        && digits(cents)
        && value.bytes().any(|b| (b'1'..=b'9').contains(&b));
    ok.then(|| value.to_string()).ok_or_else(|| {
        format!("'{raw}' is not a budget. Give an amount in US dollars, such as 5 or 2.50")
    })
}

pub fn run(options: RunOptions) -> Result<i32, String> {
    send_to_stderr();
    let config = load_tokevo_config()?;
    let (program, args) = options
        .command
        .split_first()
        .ok_or("Give a command after --, for example: tokevo run --budget 5 -- ./factory.sh")?;
    let run = begin(&config, &options)?;
    let id = run["id"].as_str().unwrap_or_default().to_string();
    init_attribution(&options.tags, None, Some(&config));

    let agents = tempfile::tempdir().map_err(|e| format!("Could not prepare the run: {e}"))?;
    let environment = environment(&config, &options, &id, agents.path());
    let wrapped = write_shims(agents.path(), &shared(&environment))?;
    say(&format!(
        "Tokevo run {id}{}",
        options
            .budget
            .as_ref()
            .map(|b| format!(", stops at ${b}"))
            .unwrap_or_default()
    ));
    say(&if wrapped.is_empty() {
        "  Agents:    none installed. Programs that read OPENAI_BASE_URL or ANTHROPIC_BASE_URL still use Tokevo".to_string()
    } else {
        format!("  Agents:    {}", wrapped.join(", "))
    });

    let outside: Vec<&str> = NOT_IN_RUNS
        .into_iter()
        .filter(|bin| process::resolve_command_path(bin).is_some())
        .collect();
    if !outside.is_empty() {
        log_warning(&format!(
            "{} cannot be in a run. If the command starts one, Tokevo neither counts nor stops it here.",
            outside.join(", ")
        ));
    }

    let mut child = Command::new(process::program_for(program));
    child.args(args);
    for (key, value) in environment {
        match value {
            Some(value) => child.env(key, value),
            None => child.env_remove(key),
        };
    }
    process::hold_terminal_signals();
    let code = match child.spawn() {
        Ok(mut child) => process::wait_forwarding_signals(&mut child)
            .map(process::exit_code_from_status)
            .unwrap_or(1),
        Err(err) => {
            let _ = end(&config, &id, false);
            return Err(format!("Could not start {program}: {err}"));
        }
    };

    let report = settle(&config, &id);
    if let Err(err) = end(&config, &id, code == 0) {
        log_warning(&format!(
            "The run could not be closed: {err}. Close it with: tokevo run end --id {id} --state {}",
            state(code == 0)
        ));
    }
    match report {
        Ok(report) => {
            let summary = summary(&report, code);
            for line in lines(&summary) {
                say(&line);
            }
            if let Some(path) = &options.report {
                std::fs::write(path, format!("{summary:#}\n"))
                    .map_err(|e| format!("Could not write {}: {e}", path.display()))?;
            }
        }
        Err(err) => log_warning(&format!(
            "The cost could not be read: {err}. Read it later with: tokevo run show --id {id}"
        )),
    }
    Ok(code)
}

fn begin(config: &TokevoConfig, options: &RunOptions) -> Result<Value, String> {
    let external_id = options.external_id.clone().unwrap_or_else(|| {
        let at = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|d| d.as_nanos())
            .unwrap_or_default();
        format!("run:{}:{at}", std::process::id())
    });
    let mut body =
        json!({"external_id": external_id, "workload": options.name, "acceptance": ACCEPTANCE});
    if let Some(budget) = &options.budget {
        body["budget_usd"] = json!(budget);
    }
    let run = request(config, "POST", "/v1/workload-runs", body)?;
    let id = run["id"].as_str().ok_or("The server returned no run id")?;
    run_path(id)?;
    if options.budget.is_some() && run["budget_usd"].is_null() {
        let _ = end(config, id, false);
        return Err(
            "This Tokevo server does not know run budgets. Update it to 3.9 or later, or leave --budget out"
                .into(),
        );
    }
    if run["state"] != "running" {
        return Err(format!(
            "The run {external_id} is already closed. Use another --id"
        ));
    }
    Ok(run)
}

fn state(success: bool) -> &'static str {
    if success {
        "completed"
    } else {
        "failed"
    }
}

fn end(config: &TokevoConfig, id: &str, success: bool) -> Result<Value, String> {
    request(
        config,
        "POST",
        &format!("{}/end", run_path(id)?),
        json!({"state": state(success)}),
    )
}

fn settle(config: &TokevoConfig, id: &str) -> Result<Value, String> {
    let path = run_path(id)?;
    let mut last = request(config, "GET", &path, Value::Null)?;
    let mut same = 0;
    for _ in 0..SETTLE_READS {
        let requests = last["executions"].as_i64().unwrap_or(0);
        if same >= if requests > 0 { 6 } else { 12 } {
            break;
        }
        std::thread::sleep(SETTLE_PAUSE);
        let next = request(config, "GET", &path, Value::Null)?;
        same = if next["executions"] == last["executions"] {
            same + 1
        } else {
            0
        };
        last = next;
    }
    Ok(last)
}

fn summary(report: &Value, code: i32) -> Value {
    json!({
        "run_id": report["run"]["id"],
        "state": state(code == 0),
        "exit_code": code,
        "requests": report["executions"],
        "tokens": report["tokens"],
        "cost_usd": report["cost_usd"],
        "budget_usd": report["run"]["budget_usd"],
        "budget_reached": report["budget_reached"].as_bool().unwrap_or(false),
    })
}

fn money(value: &Value) -> String {
    let amount = value
        .as_str()
        .and_then(|s| s.parse::<f64>().ok())
        .or_else(|| value.as_f64())
        .unwrap_or(0.0);
    if amount > 0.0 && amount < 0.01 {
        format!("${amount:.4}")
    } else {
        format!("${amount:.2}")
    }
}

fn lines(summary: &Value) -> Vec<String> {
    let requests = summary["requests"].as_i64().unwrap_or(0);
    let mut out = vec![String::new()];
    if requests == 0 {
        out.push("Tokevo run: no request was served by Tokevo".into());
        out.push("  The command made none, its agents used a login of their own, or Tokevo refused them all, for example because".into());
        out.push("  your catalog does not have the model they asked for. The command's own output says which.".into());
    } else {
        let of = if summary["budget_usd"].is_null() {
            String::new()
        } else {
            format!(" of {}", money(&summary["budget_usd"]))
        };
        out.push(format!(
            "Tokevo run: {}{of} for {requests} requests and {} tokens",
            money(&summary["cost_usd"]),
            summary["tokens"].as_i64().unwrap_or(0)
        ));
        if summary["budget_reached"] == json!(true) {
            out.push("  The budget was reached, so Tokevo refused further requests.".into());
        }
    }
    out.push(format!(
        "  Run id: {}",
        summary["run_id"].as_str().unwrap_or_default()
    ));
    out
}

fn environment(
    config: &TokevoConfig,
    options: &RunOptions,
    id: &str,
    agents: &Path,
) -> Vec<(String, Option<String>)> {
    let base = normalize_api_endpoint(&config.api_endpoint);
    std::env::set_var(RUN_ENV, id);
    let existing = std::env::var("ANTHROPIC_CUSTOM_HEADERS").ok();
    let set = |key: &str, value: String| (key.to_string(), Some(value));
    let mut env = vec![
        set("PATH", with_front(agents, std::env::var_os("PATH"))),
        set(SHIMS_ENV, agents.to_string_lossy().into_owned()),
        set(RUN_ENV, id.to_string()),
        set("TOKEVO_SKIP_AUTO_UPDATE", "1".into()),
        set("TOKEVO_SKIP_CLAUDE_PIN", "1".into()),
        set("ANTHROPIC_BASE_URL", base.clone()),
        set("ANTHROPIC_API_KEY", config.api_key.clone()),
        set(
            "ANTHROPIC_CUSTOM_HEADERS",
            anthropic_custom_headers("tokevo-run", existing.as_deref()),
        ),
        set("OPENAI_BASE_URL", format!("{base}/v1")),
        set("OPENAI_API_KEY", config.api_key.clone()),
        ("ANTHROPIC_AUTH_TOKEN".into(), None),
        ("CLAUDE_CODE_OAUTH_TOKEN".into(), None),
    ];
    if let Some(model) = &options.model {
        env.push(set(MODEL_ENV, model.clone()));
    }
    if !options.tags.is_empty() {
        env.push(set("TOKEVO_TAG", options.tags.join(",")));
    }
    env
}

fn shared(environment: &[(String, Option<String>)]) -> Map<String, Value> {
    let ours = environment
        .iter()
        .filter(|(key, _)| key.trim_start_matches('_').starts_with("TOKEVO_"))
        .filter_map(|(key, value)| Some((key.clone(), json!(value.as_ref()?))));
    let theirs = FROM_THE_CALLER
        .into_iter()
        .filter_map(|key| Some((key.to_string(), json!(std::env::var(key).ok()?))));
    ours.chain(theirs).collect()
}

fn missing(shared: &Value, has: impl Fn(&str) -> bool) -> Vec<(String, String)> {
    shared
        .as_object()
        .into_iter()
        .flatten()
        .filter(|(key, _)| !has(key))
        .filter_map(|(key, value)| Some((key.clone(), value.as_str()?.to_string())))
        .collect()
}

fn with_front(dir: &Path, path: Option<std::ffi::OsString>) -> String {
    let rest = path.unwrap_or_default();
    let all = std::iter::once(dir.to_path_buf()).chain(std::env::split_paths(&rest));
    std::env::join_paths(all)
        .map(|p| p.to_string_lossy().into_owned())
        .unwrap_or_else(|_| rest.to_string_lossy().into_owned())
}

fn without(dir: &Path, path: Option<std::ffi::OsString>) -> std::ffi::OsString {
    let rest = path.unwrap_or_default();
    let kept = std::env::split_paths(&rest).filter(|p| p != dir);
    std::env::join_paths(kept).unwrap_or(rest)
}

fn write_private(path: &Path, text: &str) -> std::io::Result<()> {
    let mut file = std::fs::OpenOptions::new();
    file.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        file.mode(0o600);
    }
    file.open(path)?.write_all(text.as_bytes())
}

fn write_shims(dir: &Path, shared: &Map<String, Value>) -> Result<Vec<&'static str>, String> {
    write_private(&dir.join(SHARED_FILE), &json!(shared).to_string()).map_err(|e| e.to_string())?;
    let this = std::env::current_exe().map_err(|e| e.to_string())?;
    let this = this.to_string_lossy();
    let mut wrapped = Vec::new();
    for (bin, _) in AGENTS {
        if process::resolve_command_path(bin).is_none() {
            continue;
        }
        let (file, text) = shim(&this, &dir.to_string_lossy(), bin, is_windows());
        let path = dir.join(file);
        std::fs::write(&path, text).map_err(|e| e.to_string())?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            std::fs::set_permissions(&path, std::fs::Permissions::from_mode(0o755))
                .map_err(|e| e.to_string())?;
        }
        wrapped.push(bin);
    }
    Ok(wrapped)
}

fn shim(this: &str, dir: &str, bin: &str, windows: bool) -> (String, String) {
    if windows {
        let word = |s: &str| format!("\"{}\"", s.replace('%', "%%"));
        (
            format!("{bin}.cmd"),
            format!("@{} __agent {} {bin} %*\r\n", word(this), word(dir)),
        )
    } else {
        let word = |s: &str| format!("'{}'", s.replace('\'', r"'\''"));
        (
            bin.to_string(),
            format!(
                "#!/bin/sh\nexec {} __agent {} {bin} \"$@\"\n",
                word(this),
                word(dir)
            ),
        )
    }
}

fn is_own_command(args: &[String]) -> bool {
    args.first()
        .is_some_and(|first| OWN_COMMANDS.contains(&first.as_str()))
}

fn launch_args(tool: &str, model: Option<&str>, args: &[String]) -> Vec<String> {
    let mut out = vec![tool.to_string(), "--no-install-skills".to_string()];
    let Some(model) = model else {
        out.push("--".into());
        out.extend_from_slice(args);
        return out;
    };
    out.extend(["--model".into(), model.to_string(), "--".into()]);
    let mut rest = args.iter();
    while let Some(arg) = rest.next() {
        if arg == "--" {
            out.push(arg.clone());
            out.extend(rest.cloned());
            break;
        }
        if arg == "--model" || (arg == "-m" && tool != "claude") {
            rest.next();
        } else if !arg.starts_with("--model=") {
            out.push(arg.clone());
        }
    }
    out
}

pub fn agent(argv: &[String]) -> ! {
    send_to_stderr();
    let [dir, bin, args @ ..] = argv else {
        eprintln!("This command is started by `tokevo run`");
        std::process::exit(2);
    };
    let dir = Path::new(dir);
    let shared = std::fs::read_to_string(dir.join(SHARED_FILE))
        .ok()
        .and_then(|text| serde_json::from_str::<Value>(&text).ok());
    let Some(shared) = shared else {
        eprintln!(
            "The run that started this agent is over. Start the command again with `tokevo run`."
        );
        std::process::exit(1);
    };
    for (key, value) in missing(&shared, |key| std::env::var_os(key).is_some()) {
        std::env::set_var(key, value);
    }
    std::env::set_var("PATH", without(dir, std::env::var_os("PATH")));
    let tool = AGENTS.iter().find(|(name, _)| name == bin).map(|(_, t)| *t);
    match tool {
        Some(tool) if !is_own_command(args) => {
            let model = std::env::var(MODEL_ENV).ok();
            crate::launch::run(&launch_args(tool, model.as_deref(), args))
        }
        _ => process::spawn_agent(bin, args, &[], &[], None),
    }
}

pub fn restore_agents(command: &mut Command) {
    if let Some(dir) = std::env::var_os(SHIMS_ENV) {
        command.env(
            "PATH",
            with_front(Path::new(&dir), std::env::var_os("PATH")),
        );
    }
}

pub fn inside() -> bool {
    std::env::var_os(SHIMS_ENV).is_some()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn words(line: &str) -> Vec<String> {
        line.split_whitespace().map(String::from).collect()
    }

    #[test]
    fn a_budget_is_a_plain_amount_above_zero() {
        for (raw, want) in [("5", "5"), ("$2.50", "2.50"), (" 0.000001 ", "0.000001")] {
            assert_eq!(valid_budget(raw).as_deref(), Ok(want));
        }
        for raw in [
            "",
            "0",
            "0.00",
            "-5",
            "1e3",
            "5 usd",
            ".5",
            "12345678",
            "1.1234567",
        ] {
            assert!(valid_budget(raw).is_err(), "{raw}");
        }
    }

    #[test]
    fn a_question_about_the_agent_goes_to_the_agent() {
        for line in ["--version", "auth status", "login", "mcp list", "--help"] {
            assert!(is_own_command(&words(line)), "{line}");
        }
        for line in ["-p fix", "exec --json fix", "run fix", ""] {
            assert!(!is_own_command(&words(line)), "{line}");
        }
    }

    #[test]
    fn one_model_for_the_run_replaces_the_one_a_factory_names() {
        assert_eq!(
            launch_args("claude", None, &words("-p --model opus hi")),
            words("claude --no-install-skills -- -p --model opus hi")
        );
        assert_eq!(
            launch_args("claude", Some("glm"), &words("-p --model opus -m x hi")),
            words("claude --no-install-skills --model glm -- -p -m x hi")
        );
        assert_eq!(
            launch_args(
                "codex",
                Some("glm"),
                &words("exec -m gpt --model=gpt hi -- --model stays")
            ),
            words("codex --no-install-skills --model glm -- exec hi -- --model stays")
        );
    }

    #[test]
    fn the_path_gets_the_agents_first_and_loses_them_again() {
        let dir = Path::new("/run/agents");
        let path = std::env::join_paths(["/usr/bin", "/bin"]).unwrap();
        let with = with_front(dir, Some(path.clone()));
        assert!(with.starts_with("/run/agents"));
        assert_eq!(without(dir, Some(with.into())), path);
    }

    #[test]
    fn an_agent_started_without_the_environment_gets_the_run_back() {
        let set = |key: &str, value: &str| (key.to_string(), Some(value.to_string()));
        let env = [
            set("PATH", "/usr/bin"),
            set("ANTHROPIC_API_KEY", "secret"),
            set(RUN_ENV, "r1"),
            set(MODEL_ENV, "glm"),
            ("TOKEVO_TAG".into(), None),
        ];
        let kept = shared(&env);
        assert_eq!(kept[RUN_ENV], "r1");
        assert_eq!(kept[MODEL_ENV], "glm");
        for key in ["PATH", "ANTHROPIC_API_KEY", "TOKEVO_TAG"] {
            assert!(!kept.contains_key(key), "{key}");
        }
        let kept = json!({RUN_ENV: "r1", MODEL_ENV: "glm"});
        assert_eq!(
            missing(&kept, |key| key == MODEL_ENV),
            [(RUN_ENV.to_string(), "r1".to_string())]
        );
    }

    #[cfg(unix)]
    #[test]
    fn only_the_owner_reads_what_the_agents_share() {
        use std::os::unix::fs::PermissionsExt;
        let dir = tempfile::tempdir().unwrap();
        write_shims(dir.path(), &Map::new()).unwrap();
        let mode = std::fs::metadata(dir.path().join(SHARED_FILE))
            .unwrap()
            .permissions()
            .mode();
        assert_eq!(mode & 0o777, 0o600);
    }

    #[test]
    fn a_path_with_a_quote_or_a_percent_cannot_break_out_of_the_script() {
        assert_eq!(
            shim("/home/o'neil/tokevo", "/tmp/a", "claude", false).1,
            "#!/bin/sh\nexec '/home/o'\\''neil/tokevo' __agent '/tmp/a' claude \"$@\"\n"
        );
        assert_eq!(
            shim("C:\\100%\\tokevo.exe", "C:\\a b", "codex", true),
            (
                "codex.cmd".into(),
                "@\"C:\\100%%\\tokevo.exe\" __agent \"C:\\a b\" codex %*\r\n".into()
            )
        );
    }

    #[test]
    fn the_summary_says_what_it_cost_and_when_nothing_was_seen() {
        let report = json!({"run": {"id": "r1", "budget_usd": "5"}, "executions": 41, "tokens": 9000, "cost_usd": "5.0123", "budget_reached": true});
        let text = lines(&summary(&report, 1)).join("\n");
        for part in [
            "$5.01 of $5.00 for 41 requests",
            "refused further requests",
            "r1",
        ] {
            assert!(text.contains(part), "{text}");
        }
        let none = json!({"run": {"id": "r2"}, "executions": 0, "cost_usd": "0"});
        assert!(lines(&summary(&none, 0))
            .join("\n")
            .contains("login of their own"));
        assert_eq!(money(&json!("0.0021")), "$0.0021");
    }
}
