use sha2::{Digest, Sha256};
use std::process::Command;

#[test]
fn removed_agents_fail_before_auth_install_or_network() {
    for tool in ["cline", "goose"] {
        for flags in [
            vec![],
            vec!["--check"],
            vec!["--model", "fixture/model"],
            vec!["--", "--help"],
        ] {
            let home = tempfile::tempdir().unwrap();
            let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
                .args(["launch", tool])
                .args(flags)
                .env("HOME", home.path())
                .env("USERPROFILE", home.path())
                .env("TOKEVO_API_KEY", "fixture-secret-never-print")
                .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
                .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
                .output()
                .unwrap();
            let text = format!(
                "{}{}",
                String::from_utf8_lossy(&output.stdout),
                String::from_utf8_lossy(&output.stderr)
            );
            assert!(!output.status.success(), "{text}");
            assert!(
                text.contains(&format!("{tool} is no longer supported by Tokevo")),
                "{text}"
            );
            assert!(!text.contains("fixture-secret-never-print"));
            assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 0);
        }
    }
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args(["launch", "--help"])
        .output()
        .unwrap();
    assert!(output.status.success());
    let help = String::from_utf8_lossy(&output.stdout).to_lowercase();
    assert!(!help.contains("cline"));
    assert!(!help.contains("goose"));
}

#[test]
fn an_unknown_word_fails_fast_with_the_hint_and_writes_nothing() {
    use std::net::TcpListener;
    for word in ["minimax", "minimaxai/minimax-m2.7", "foobar", "jan"] {
        for flags in [
            vec![],
            vec!["--check"],
            vec!["--model", "fixture/model"],
            vec!["--model"],
            vec!["--native"],
            vec!["--", "--help"],
        ] {
            let home = tempfile::tempdir().unwrap();
            let listener = TcpListener::bind("127.0.0.1:0").unwrap();
            listener.set_nonblocking(true).unwrap();
            let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
                .args(["launch", word])
                .args(&flags)
                .env("HOME", home.path())
                .env("USERPROFILE", home.path())
                .env("CODEX_HOME", home.path().join("codex"))
                .env("TOKEVO_CLAUDE_DESKTOP_DATA", home.path().join("desktop"))
                .env("TOKEVO_API_KEY", "fixture-secret-never-print")
                .env(
                    "TOKEVO_BASE_URL",
                    format!("http://{}", listener.local_addr().unwrap()),
                )
                .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
                .output()
                .unwrap();
            let text = format!(
                "{}{}",
                String::from_utf8_lossy(&output.stdout),
                String::from_utf8_lossy(&output.stderr)
            );
            assert_eq!(output.status.code(), Some(1), "{word} {flags:?}: {text}");
            assert!(
                text.contains(&format!("Unknown tool '{word}'. Tools: claude, codex, opencode, pi, copilot, deepseek-harness, droid, oh-my-pi, codex-app, claude-desktop, jan-agent.")),
                "{text}"
            );
            assert!(
                text.contains(
                    "To run Claude Code on a catalog model: tokevo launch claude --model <id>"
                ),
                "{text}"
            );
            assert_eq!(text.matches("Unknown tool").count(), 1, "{text}");
            assert!(!text.contains("fixture-secret-never-print"));
            assert_eq!(
                listener.accept().map(|_| ()).unwrap_err().kind(),
                std::io::ErrorKind::WouldBlock,
                "{word} {flags:?} reached the API"
            );
            assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 0);
        }
    }
}

#[test]
fn cowork_uses_discovery_and_rejects_model_flags_before_side_effects() {
    for flags in [
        vec!["--check"],
        vec!["--model", "fixture/model"],
        vec!["--model", "fixture/model", "--check"],
        vec!["--model"],
        vec!["--model", "--check"],
    ] {
        let home = tempfile::tempdir().unwrap();
        let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
            .args(["launch", "claude-desktop"])
            .args(&flags)
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env("TOKEVO_CLAUDE_DESKTOP_DATA", home.path())
            .env("TOKEVO_API_KEY", "fixture-secret-never-print")
            .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
            .output()
            .unwrap();
        let text = format!(
            "{}{}",
            String::from_utf8_lossy(&output.stdout),
            String::from_utf8_lossy(&output.stderr)
        );
        assert_eq!(output.status.success(), flags == ["--check"], "{text}");
        assert!(text.contains("/v1/models"), "{text}");
        if flags == ["--check"] {
            assert!(text.contains("Local configuration only"), "{text}");
        } else {
            assert!(text.contains("Omit --model"), "{text}");
        }
        assert!(!text.contains("fixture-secret-never-print"));
        assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 0);
    }
}

#[test]
fn launch_check_is_offline_and_does_not_write_agent_configuration() {
    for tool in [
        "claude",
        "codex",
        "opencode",
        "pi",
        "copilot",
        "deepseek-harness",
        "droid",
        "oh-my-pi",
        "codex-app",
        "jan-agent",
    ] {
        let home = tempfile::tempdir().unwrap();
        let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
            .args(["launch", tool, "--model", "fixture/model", "--check"])
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env("TOKEVO_API_KEY", "fixture-secret-never-print")
            .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
            .output()
            .unwrap();
        assert!(
            output.status.success(),
            "{}",
            String::from_utf8_lossy(&output.stderr)
        );
        let text = format!(
            "{}{}",
            String::from_utf8_lossy(&output.stdout),
            String::from_utf8_lossy(&output.stderr)
        );
        assert!(text.contains("Local configuration only"));
        assert!(!text.contains("fixture-secret-never-print"));
        assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 0);
    }
}

#[test]
fn native_check_rejects_conflicting_routed_options_offline() {
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args([
            "launch",
            "claude",
            "--native",
            "--model",
            "fixture/model",
            "--check",
        ])
        .output()
        .unwrap();
    assert!(!output.status.success());
    assert!(String::from_utf8_lossy(&output.stderr).contains("cannot be combined with --native"));
}

#[test]
fn desktop_helper_uses_persisted_band_without_terminal_environment() {
    let home = tempfile::tempdir().unwrap();
    let dir = home.path().join(".tokevo-dev");
    std::fs::create_dir(&dir).unwrap();
    std::fs::write(dir.join("config.json"),r#"{"api_key":"dev-fixture-key","api_endpoint":"https://dev.example.test","default_model":"m","email":"test@example.invalid","created_at":"2026-09-08"}"#).unwrap();
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args([
            "__provider-token",
            "https://dev.example.test",
            "dev",
            &format!("{:x}", Sha256::digest(b"dev-fixture-key")),
        ])
        .env("HOME", home.path())
        .env("USERPROFILE", home.path())
        .env_remove("TOKEVO_BAND")
        .output()
        .unwrap();
    assert!(
        output.status.success(),
        "{}",
        String::from_utf8_lossy(&output.stderr)
    );
    assert_eq!(
        String::from_utf8_lossy(&output.stdout).trim(),
        "dev-fixture-key"
    );
}

#[test]
fn desktop_helper_rejects_switched_credentials_and_invalid_invocations() {
    let home = tempfile::tempdir().unwrap();
    let dir = home.path().join(".tokevo-dev");
    std::fs::create_dir(&dir).unwrap();
    std::fs::write(
        dir.join("config.json"),
        r#"{"api_key":"replacement-secret","api_endpoint":"https://dev.example.test"}"#,
    )
    .unwrap();
    let previous = format!("{:x}", Sha256::digest(b"previous-secret"));
    for args in [
        vec!["__provider-token"],
        vec!["__provider-token", "https://dev.example.test", "dev"],
        vec![
            "__provider-token",
            "https://dev.example.test",
            "dev",
            &previous,
        ],
        vec![
            "__provider-token",
            "https://wrong.example.test",
            "dev",
            &previous,
        ],
        vec![
            "__provider-token",
            "https://dev.example.test",
            "invalid-band",
            &previous,
        ],
    ] {
        let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
            .args(args)
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env("TOKEVO_API_KEY", "previous-secret")
            .output()
            .unwrap();
        assert!(!output.status.success());
        assert!(output.stdout.is_empty());
        let error = String::from_utf8_lossy(&output.stderr);
        assert!(!error.contains("replacement-secret") && !error.contains("previous-secret"));
    }
}

#[test]
fn offline_check_rejects_invalid_inputs_and_honors_no_pin() {
    for args in [
        vec!["launch", "--check"],
        vec!["launch", "--native", "--check"],
        vec!["launch", "bogus", "--check"],
        vec!["launch", "claude", "--agent-type", "bogus", "--check"],
    ] {
        let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
            .args(args)
            .env("TOKEVO_API_KEY", "fixture")
            .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
            .output()
            .unwrap();
        assert!(!output.status.success());
    }
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args(["launch", "claude", "--native", "--no-pin-claude", "--check"])
        .output()
        .unwrap();
    assert!(output.status.success());
    assert!(!String::from_utf8_lossy(&output.stdout).contains("Claude local pin:"));
}

#[test]
fn claude_only_options_fail_consistently_before_check_or_launch_side_effects() {
    for tool in [
        "codex",
        "opencode",
        "pi",
        "copilot",
        "deepseek-harness",
        "droid",
        "oh-my-pi",
        "codex-app",
        "claude-desktop",
        "jan-agent",
    ] {
        for options in [
            vec!["--native"],
            vec!["--agent-type", "bogus"],
            vec!["--model-selection"],
            vec!["--advanced-mode"],
            vec!["--claude-version", "fixture-version"],
            vec!["--no-pin-claude"],
        ] {
            for check in [false, true] {
                let home = tempfile::tempdir().unwrap();
                let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
                command.args(["launch", tool]).args(&options);
                if check {
                    command.arg("--check");
                }
                let output = command
                    .env("HOME", home.path())
                    .env("USERPROFILE", home.path())
                    .env("TOKEVO_API_KEY", "fixture-secret-never-print")
                    .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
                    .output()
                    .unwrap();
                assert!(
                    !output.status.success(),
                    "{tool} {options:?}, check={check}"
                );
                let text = format!(
                    "{}{}",
                    String::from_utf8_lossy(&output.stdout),
                    String::from_utf8_lossy(&output.stderr)
                );
                assert!(
                    text.contains("Claude-specific options are not supported"),
                    "{text}"
                );
                assert!(!text.contains("fixture-secret-never-print"));
                assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 0);
            }
        }
    }
}

#[test]
fn desktop_restore_is_offline_and_invalid_flags_fail_before_side_effects() {
    let home = tempfile::tempdir().unwrap();
    let codex = home.path().join("custom-codex-home");
    std::fs::create_dir(&codex).unwrap();
    std::fs::write(codex.join("config.toml"), "# managed\n").unwrap();
    std::fs::write(
        codex.join("tokevo-app-state.json"),
        r##"{"original":"# original\n","applied":"# managed\n"}"##,
    )
    .unwrap();
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args(["launch", "codex-app", "--restore"])
        .env("HOME", home.path())
        .env("USERPROFILE", home.path())
        .env("CODEX_HOME", &codex)
        .env_remove("TOKEVO_API_KEY")
        .env_remove("TOKEVO_BASE_URL")
        .output()
        .unwrap();
    assert!(
        output.status.success(),
        "{}",
        String::from_utf8_lossy(&output.stderr)
    );
    assert_eq!(
        std::fs::read_to_string(codex.join("config.toml")).unwrap(),
        "# original\n"
    );
    assert!(!codex.join("tokevo-app-state.json").exists());
    for check in [false, true] {
        let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
        command.args(["launch", "codex-app", "--unsupported"]);
        if check {
            command.arg("--check");
        }
        let result = command
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env("CODEX_HOME", &codex)
            .env("TOKEVO_API_KEY", "fixture-secret")
            .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
            .output()
            .unwrap();
        assert!(!result.status.success());
        assert!(String::from_utf8_lossy(&result.stderr).contains("other flags belong to Codex CLI"));
        assert_eq!(
            std::fs::read_to_string(codex.join("config.toml")).unwrap(),
            "# original\n"
        );
    }
    assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 1);
}

#[test]
fn the_former_claude_cowork_name_still_launches_claude_desktop() {
    let home = tempfile::tempdir().unwrap();
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args(["launch", "claude-cowork", "--check"])
        .env("HOME", home.path())
        .env("USERPROFILE", home.path())
        .env("TOKEVO_CLAUDE_DESKTOP_DATA", home.path())
        .env("TOKEVO_API_KEY", "fixture-secret-never-print")
        .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
        .output()
        .unwrap();
    let text = format!(
        "{}{}",
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    );
    assert!(output.status.success(), "{text}");
    assert!(
        text.contains("`tokevo launch claude-cowork` is now `tokevo launch claude-desktop`"),
        "{text}"
    );
    assert!(text.contains("Local configuration only"), "{text}");
    assert!(!text.contains("Unknown tool"), "{text}");
}

#[test]
fn cowork_restore_is_offline_and_rejects_native_flags_early() {
    let home = tempfile::tempdir().unwrap();
    let data = home.path().join("desktop-data");
    let third = data.join("Claude-3p");
    let paths = [
        third.join("configLibrary/tokevo.json"),
        third.join("configLibrary/_meta.json"),
        third.join("claude_desktop_config.json"),
        data.join("Claude/claude_desktop_config.json"),
    ];
    for path in &paths {
        std::fs::create_dir_all(path.parent().unwrap()).unwrap();
        std::fs::write(path, "{}").unwrap();
    }
    let state = serde_json::json!({"files": vec![serde_json::json!({"original":null,"before":null,"applied":"{}"}); 4]});
    std::fs::write(third.join("tokevo-restore.json"), state.to_string()).unwrap();
    let result = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args(["launch", "claude-desktop", "--restore"])
        .env("HOME", home.path())
        .env("USERPROFILE", home.path())
        .env("TOKEVO_CLAUDE_DESKTOP_DATA", &data)
        .env_remove("TOKEVO_API_KEY")
        .env_remove("TOKEVO_BASE_URL")
        .output()
        .unwrap();
    assert!(
        result.status.success(),
        "{}",
        String::from_utf8_lossy(&result.stderr)
    );
    for path in &paths {
        assert!(!path.exists());
    }
    assert!(!third.join("tokevo-restore.json").exists());
    for check in [false, true] {
        let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
        command.args(["launch", "claude-desktop", "--unsupported"]);
        if check {
            command.arg("--check");
        }
        let result = command
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env("TOKEVO_CLAUDE_DESKTOP_DATA", &data)
            .output()
            .unwrap();
        assert!(!result.status.success());
        assert!(String::from_utf8_lossy(&result.stderr)
            .contains("native CLI flags belong to Claude Code"));
    }
    assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 1);
}

#[test]
fn conflicting_claude_settings_fail_before_auth_or_configuration_writes() {
    for check in [false, true] {
        let home = tempfile::tempdir().unwrap();
        let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
        command.args(["launch", "claude"]);
        if check {
            command.arg("--check");
        }
        let output = command
            .args(["--", "--settings=custom.json"])
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env_remove("TOKEVO_API_KEY")
            .env_remove("TOKEVO_BASE_URL")
            .output()
            .unwrap();
        assert!(!output.status.success());
        assert!(
            String::from_utf8_lossy(&output.stderr).contains("Tokevo manages Claude --settings")
        );
        assert_eq!(std::fs::read_dir(home.path()).unwrap().count(), 0);
    }
}

#[test]
fn codex_app_unknown_model_has_one_strict_error_before_settings_writes() {
    use std::io::{Read, Write};
    use std::net::TcpListener;
    let home = tempfile::tempdir().unwrap();
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    listener.set_nonblocking(true).unwrap();
    let endpoint = format!("http://{}", listener.local_addr().unwrap());
    let server = std::thread::spawn(move || {
        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(10);
        loop {
            match listener.accept() {
                Ok((mut stream, _)) => {
                    stream.set_nonblocking(false).unwrap();
                    stream
                        .set_read_timeout(Some(std::time::Duration::from_secs(5)))
                        .unwrap();
                    let mut request = [0; 4096];
                    let n = stream.read(&mut request).unwrap();
                    if !String::from_utf8_lossy(&request[..n]).starts_with("GET /v1/models ") {
                        let _ = write!(stream, "HTTP/1.1 404 Not Found\r\nConnection: close\r\nContent-Length: 0\r\n\r\n");
                        continue;
                    }
                    let body = r#"{"data":[{"id":"fixture/available-model"}]}"#;
                    write!(stream, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: {}\r\n\r\n{}", body.len(), body).unwrap();
                    break;
                }
                Err(e) if e.kind() == std::io::ErrorKind::WouldBlock => {
                    assert!(
                        std::time::Instant::now() < deadline,
                        "catalog was never requested"
                    );
                    std::thread::sleep(std::time::Duration::from_millis(10));
                }
                Err(e) => panic!("{e}"),
            }
        }
    });
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args(["launch", "codex-app", "--model", "unknown-model"])
        .env("HOME", home.path())
        .env("USERPROFILE", home.path())
        .env("CODEX_HOME", home.path().join("codex"))
        .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
        .env("TOKEVO_API_KEY", "fixture-secret-never-print")
        .env("TOKEVO_BASE_URL", endpoint)
        .output()
        .unwrap();
    server.join().unwrap();
    let text = format!(
        "{}{}",
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    );
    assert!(!output.status.success());
    assert_eq!(
        text.matches("Unknown model 'unknown-model'").count(),
        1,
        "{text}"
    );
    assert!(text.contains("Models:"), "{text}");
    assert!(text.contains("fixture/available-model"), "{text}");
    assert!(!text.contains("Unknown tool"), "{text}");
    assert!(!text.contains("Tools:"), "{text}");
    assert!(!text.contains("using it as-is"), "{text}");
    assert!(!text.contains("fixture-secret-never-print"));
    assert!(!home.path().join("codex").exists());
}

#[test]
fn tags_are_accepted_for_every_agent_and_shown_by_the_check() {
    for tool in ["claude", "codex", "opencode", "droid", "jan-agent"] {
        for (flags, env_tag, expected) in [
            (
                vec!["--tag", "Exp-42", "--tag=team:ml,bad tag"],
                None,
                "Tags:      exp-42, team:ml",
            ),
            (vec![], Some("env-1,env-2"), "Tags:      env-1, env-2"),
            (vec!["--tag", "flag"], Some("env"), "Tags:      flag"),
        ] {
            let home = tempfile::tempdir().unwrap();
            let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
            command
                .args(["launch", tool, "--check", "--model", "fixture/model"])
                .args(&flags)
                .env("HOME", home.path())
                .env("USERPROFILE", home.path())
                .env("TOKEVO_API_KEY", "fixture-secret-never-print")
                .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
                .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
                .current_dir(home.path())
                .env_remove("TOKEVO_TAG")
                .env_remove("TOKEVO_REPO_TAG")
                .env_remove("TOKEVO_CAPTURE");
            if let Some(tag) = env_tag {
                command.env("TOKEVO_TAG", tag);
            }
            let output = command.output().unwrap();
            let stdout = String::from_utf8_lossy(&output.stdout);
            let stderr = String::from_utf8_lossy(&output.stderr);
            assert!(output.status.success(), "{tool}: {stdout}{stderr}");
            assert!(stdout.contains(expected), "{tool} {flags:?}: {stdout}");
            if flags.contains(&"--tag=team:ml,bad tag") {
                assert!(stderr.contains("bad tag"), "{tool}: {stderr}");
            }
        }
    }
}

#[test]
fn a_launch_from_a_repository_names_it_without_its_credentials() {
    let home = tempfile::tempdir().unwrap();
    for args in [
        vec!["init"],
        vec![
            "remote",
            "add",
            "origin",
            "https://someone:hunter2@git.invalid/Acme/Web.git",
        ],
    ] {
        assert!(Command::new("git")
            .args(args)
            .current_dir(home.path())
            .output()
            .unwrap()
            .status
            .success());
    }
    let check = |flags: &[&str], switch: Option<&str>| {
        let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
        command
            .args(["launch", "codex", "--check", "--model", "fixture/model"])
            .args(flags)
            .current_dir(home.path())
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env("TOKEVO_API_KEY", "fixture-secret-never-print")
            .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
            .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
            .env_remove("TOKEVO_TAG")
            .env_remove("TOKEVO_REPO_TAG")
            .env_remove("TOKEVO_CAPTURE");
        if let Some(value) = switch {
            command.env("TOKEVO_REPO_TAG", value);
        }
        let output = command.output().unwrap();
        assert!(output.status.success());
        let text = String::from_utf8_lossy(&output.stdout).to_string()
            + &String::from_utf8_lossy(&output.stderr);
        assert!(
            !text.contains("hunter2") && !text.contains("git.invalid"),
            "{text}"
        );
        text
    };
    assert!(check(&[], None).contains("Tags:      repo:acme/web\n"));
    assert!(check(&["--tag", "exp-42"], None).contains("Tags:      exp-42, repo:acme/web\n"));
    assert!(check(&["--tag", "repo:mine"], None).contains("Tags:      repo:mine\n"));
    assert!(!check(&[], Some("off")).contains("Tags:"));
}

#[test]
fn capture_flags_parse_for_any_agent_and_a_bad_mode_fails_fast() {
    for flags in [vec!["--no-capture"], vec!["--capture=metadata"]] {
        let home = tempfile::tempdir().unwrap();
        let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
            .args(["launch", "codex", "--check", "--model", "fixture/model"])
            .args(&flags)
            .env("HOME", home.path())
            .env("USERPROFILE", home.path())
            .env("TOKEVO_API_KEY", "fixture-secret-never-print")
            .env("TOKEVO_BASE_URL", "http://127.0.0.1:1")
            .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
            .output()
            .unwrap();
        assert!(output.status.success(), "{flags:?}");
    }
    let output = Command::new(env!("CARGO_BIN_EXE_tokevo"))
        .args(["launch", "codex", "--capture=everything"])
        .env("TOKEVO_DISABLE_AUTO_UPDATE", "1")
        .output()
        .unwrap();
    assert!(!output.status.success());
    assert!(String::from_utf8_lossy(&output.stderr).contains("off or metadata"));
}
