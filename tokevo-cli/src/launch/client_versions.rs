use std::cmp::Ordering;

pub struct ReviewedClient {
    pub label: &'static str,
    pub reviewed: &'static str,
    pub floor: &'static str,
}

pub const CODEX_CLI: ReviewedClient = ReviewedClient {
    label: "Codex CLI",
    reviewed: "0.167.0",
    floor: "0.150.0",
};

pub const CODEX_CLI_PINNED_VERSION: &str = CODEX_CLI.reviewed;

pub const CODEX_APP: ReviewedClient = ReviewedClient {
    label: "Codex app",
    reviewed: "26.1103.7773.0",
    floor: "26.901.6511.0",
};

pub const CLAUDE_DESKTOP: ReviewedClient = ReviewedClient {
    label: "Claude Desktop",
    reviewed: "5.11492.5",
    floor: "2.7032.0",
};

#[derive(Debug, PartialEq, Eq)]
pub enum Drift {
    Supported,
    Newer,
    BelowFloor,
    Unknown,
}

fn compare(a: &str, b: &str) -> Option<Ordering> {
    crate::commands::update::compare_versions(a, b)
}

pub fn assess(client: &ReviewedClient, installed: Option<&str>) -> Drift {
    let Some(installed) = installed.map(str::trim).filter(|v| !v.is_empty()) else {
        return Drift::Unknown;
    };
    match (
        compare(installed, client.floor),
        compare(installed, client.reviewed),
    ) {
        (Some(Ordering::Less), _) => Drift::BelowFloor,
        (Some(_), Some(Ordering::Greater)) => Drift::Newer,
        (Some(_), Some(_)) => Drift::Supported,
        _ => Drift::Unknown,
    }
}

pub fn message(client: &ReviewedClient, installed: Option<&str>) -> Option<(bool, String)> {
    let installed = installed.map(str::trim).unwrap_or_default();
    match assess(client, Some(installed)) {
        Drift::Supported | Drift::Unknown => None,
        Drift::Newer => Some((
            false,
            format!(
                "{} {installed} is newer than the {} Tokevo was last reviewed against; report anything that misbehaves.",
                client.label, client.reviewed
            ),
        )),
        Drift::BelowFloor => Some((
            true,
            format!(
                "{} {installed} is older than {}, the oldest version Tokevo's settings support; update it before relying on this launch.",
                client.label, client.floor
            ),
        )),
    }
}

pub fn check_line(client: &ReviewedClient) -> String {
    format!(
        "{} reviewed at {} (supported from {}); the installed version is compared at launch.",
        client.label, client.reviewed, client.floor
    )
}

pub fn log(client: &ReviewedClient, installed: Option<&str>) {
    match message(client, installed) {
        Some((true, text)) => crate::ui::logger::log_warning(&text),
        Some((false, text)) => crate::ui::logger::log_dim(&text),
        None => {}
    }
}

pub fn codex_cli_version(command: &str) -> Option<String> {
    let raw = crate::process::get_installed_command_version(&quote_command(command))?;
    parse_codex_cli_version(&raw)
}

pub fn parse_codex_cli_version(raw: &str) -> Option<String> {
    crate::claude::pin::parse_claude_version(Some(raw))
}

fn quote_command(command: &str) -> String {
    if command.contains(' ') && !command.starts_with('"') {
        format!("\"{command}\"")
    } else {
        command.to_string()
    }
}

pub fn desktop_version(package: &str, bundle_id: &str, mac_apps: &[&str]) -> Option<String> {
    match std::env::consts::OS {
        "windows" => {
            let output = std::process::Command::new("powershell.exe")
                .args([
                    "-NoProfile",
                    "-NonInteractive",
                    "-Command",
                    &format!(
                        "(Get-AppxPackage -Name '{package}' | Sort-Object Version -Descending | Select-Object -First 1).Version"
                    ),
                ])
                .stdin(std::process::Stdio::null())
                .stderr(std::process::Stdio::null())
                .output()
                .ok()?;
            parse_package_version(&String::from_utf8_lossy(&output.stdout))
        }
        "macos" => mac_apps.iter().find_map(|app| {
            let plist = format!("{app}/Contents/Info.plist");
            let output = std::process::Command::new("/usr/bin/plutil")
                .args(["-convert", "json", "-o", "-", &plist])
                .stdin(std::process::Stdio::null())
                .stderr(std::process::Stdio::null())
                .output()
                .ok()?;
            bundle_version(&String::from_utf8_lossy(&output.stdout), bundle_id)
        }),
        _ => None,
    }
}

fn parse_package_version(raw: &str) -> Option<String> {
    let version = raw.trim();
    (!version.is_empty() && version.chars().all(|c| c.is_ascii_digit() || c == '.'))
        .then(|| version.to_string())
}

fn bundle_version(json: &str, bundle_id: &str) -> Option<String> {
    let doc: serde_json::Value = serde_json::from_str(json).ok()?;
    (doc["CFBundleIdentifier"].as_str() == Some(bundle_id))
        .then(|| {
            doc["CFBundleShortVersionString"]
                .as_str()
                .map(str::to_string)
        })
        .flatten()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_the_version_from_captured_codex_output() {
        assert_eq!(
            parse_codex_cli_version("codex-cli 0.162.1").as_deref(),
            Some("0.162.1")
        );
        assert_eq!(parse_codex_cli_version("not a version"), None);
    }

    #[test]
    fn drift_is_relative_to_floor_and_review() {
        assert_eq!(assess(&CODEX_CLI, Some("0.160.0")), Drift::Supported);
        assert_eq!(
            assess(&CODEX_CLI, Some("0.155.0-alpha.9.2")),
            Drift::Supported
        );
        assert_eq!(assess(&CODEX_CLI, Some("0.167.0")), Drift::Supported);
        assert_eq!(assess(&CODEX_CLI, Some("0.168.0")), Drift::Newer);
        assert_eq!(assess(&CODEX_CLI, Some("0.140.2")), Drift::BelowFloor);
        assert_eq!(assess(&CODEX_CLI, None), Drift::Unknown);
        assert_eq!(assess(&CODEX_CLI, Some("garbage")), Drift::Unknown);
        assert_eq!(
            assess(&CLAUDE_DESKTOP, Some("1.46388.4")),
            Drift::BelowFloor
        );
        assert_eq!(assess(&CLAUDE_DESKTOP, Some("2.9939.4")), Drift::Supported);
        assert_eq!(assess(&CODEX_APP, Some("26.915.4065.0")), Drift::Supported);
        assert_eq!(assess(&CODEX_APP, Some("26.1201.1.0")), Drift::Newer);
    }

    #[test]
    fn only_a_version_below_the_floor_is_a_warning() {
        assert!(message(&CODEX_CLI, Some("0.160.0")).is_none());
        assert!(message(&CODEX_CLI, None).is_none());
        let (warn, text) = message(&CODEX_CLI, Some("0.170.0")).unwrap();
        assert!(!warn && text.contains("0.170.0") && text.contains(CODEX_CLI.reviewed));
        let (warn, text) = message(&CLAUDE_DESKTOP, Some("1.46388.4")).unwrap();
        assert!(warn && text.contains("2.7032.0"));
    }

    #[test]
    fn check_line_never_claims_an_installed_version() {
        let line = check_line(&CODEX_APP);
        assert!(line.contains(CODEX_APP.reviewed) && line.contains("at launch"));
    }

    #[test]
    fn package_and_bundle_versions_parse_strictly() {
        assert_eq!(
            parse_package_version("26.915.4065.0\r\n").as_deref(),
            Some("26.915.4065.0")
        );
        assert_eq!(parse_package_version(""), None);
        assert_eq!(parse_package_version("Get-AppxPackage: error"), None);
        let codex = r#"{"CFBundleIdentifier":"com.openai.codex","CFBundleShortVersionString":"26.928.40906"}"#;
        let classic =
            r#"{"CFBundleIdentifier":"com.openai.chat","CFBundleShortVersionString":"1.2026.1"}"#;
        assert_eq!(
            bundle_version(codex, "com.openai.codex").as_deref(),
            Some("26.928.40906")
        );
        assert_eq!(bundle_version(classic, "com.openai.codex"), None);
    }

    #[test]
    fn reviewed_literals_stay_parseable_for_the_watch_workflow() {
        let source = include_str!("client_versions.rs");
        for client in [&CODEX_CLI, &CODEX_APP, &CLAUDE_DESKTOP] {
            for value in [client.reviewed, client.floor] {
                assert!(source.contains(&format!("\"{value}\",")), "{value}");
                assert!(compare(value, value).is_some(), "{value}");
            }
        }
    }
}
