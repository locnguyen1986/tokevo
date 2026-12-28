use std::path::{Path, PathBuf};
use std::process::Command;

use serde_json::Value;

use crate::band::Band;
use crate::config::config_dir;
use crate::http::http_get;
use crate::platform::{home_dir, is_windows};
use crate::ui::logger::{log_error, log_info, log_success, log_warning};
use crate::version::CLI_VERSION;

pub mod windows_layout;
pub use windows_layout::Layout as WindowsLayout;

pub const LAUNCH_AUTO_UPDATE_COOLDOWN_MS: i64 = 6 * 60 * 60 * 1000;
const MANIFEST_TIMEOUT: std::time::Duration = std::time::Duration::from_secs(10);
pub const DOWNLOAD_TIMEOUT: std::time::Duration = std::time::Duration::from_secs(300);

#[derive(Debug, Clone, PartialEq)]
pub struct CliDownloadPlan {
    pub manifest_url: String,
    pub binary_name: String,
    pub binary_url: String,
    pub version: Option<String>,
    pub sha256: String,
}

#[derive(Debug, Clone, Default, PartialEq)]
pub struct LaunchAutoUpdateState {
    pub last_checked_at: Option<String>,
    pub last_seen_version: Option<String>,
    pub last_installed_version: Option<String>,
}

pub fn resolve_update_binary_name(platform: &str, arch: &str) -> String {
    resolve_update_binary_name_for_band(platform, arch, crate::band::current())
}

pub fn resolve_update_binary_name_for_band(platform: &str, arch: &str, band: Band) -> String {
    let name = band.cli_name();
    if platform == "win32" || platform == "windows" {
        return format!("{name}-windows-x64.exe");
    }
    if platform == "darwin" || platform == "macos" {
        return if arch == "arm64" || arch == "aarch64" {
            format!("{name}-darwin-arm64")
        } else {
            format!("{name}-darwin-x64")
        };
    }
    if arch == "arm64" || arch == "aarch64" {
        format!("{name}-linux-arm64")
    } else {
        format!("{name}-linux-x64")
    }
}

pub fn host_update_binary_name() -> String {
    resolve_update_binary_name(std::env::consts::OS, std::env::consts::ARCH)
}

pub fn resolve_update_install_dir(windows: bool, home: &Path) -> PathBuf {
    resolve_update_install_dir_for_band(windows, home, crate::band::current())
}

pub fn resolve_update_install_dir_for_band(windows: bool, home: &Path, band: Band) -> PathBuf {
    if windows {
        home.join(band.config_dir_name()).join("bin")
    } else {
        home.join(".local").join("bin")
    }
}

pub fn host_update_install_dir() -> PathBuf {
    resolve_update_install_dir(is_windows(), &home_dir())
}

pub fn resolve_installed_binary_path(
    windows: bool,
    install_dir: &Path,
    exec_path: &Path,
) -> PathBuf {
    resolve_installed_binary_path_for_band(windows, install_dir, exec_path, crate::band::current())
}

pub fn resolve_installed_binary_path_for_band(
    windows: bool,
    install_dir: &Path,
    exec_path: &Path,
    band: Band,
) -> PathBuf {
    let expected_name = installed_binary_file_name(windows, band);
    let matches = exec_path
        .file_name()
        .map(|name| name.to_string_lossy().to_lowercase() == expected_name.to_lowercase())
        .unwrap_or(false);
    if windows && matches {
        if let Some(root) = install_dir.parent() {
            let layout = WindowsLayout {
                root: root.to_path_buf(),
                exe_name: expected_name.clone(),
            };
            if layout.owns(exec_path) {
                return layout.bin_exe();
            }
        }
    }
    if matches {
        return exec_path.to_path_buf();
    }
    install_dir.join(expected_name)
}

pub fn installed_binary_file_name(windows: bool, band: Band) -> String {
    if windows {
        format!("{}.exe", band.cli_name())
    } else {
        band.cli_name().to_string()
    }
}

pub fn host_installed_binary_path() -> PathBuf {
    let exec_path = std::env::current_exe()
        .and_then(|exe| {
            if is_windows() {
                Ok(exe)
            } else {
                exe.canonicalize()
            }
        })
        .unwrap_or_else(|_| PathBuf::from(crate::band::current().cli_name()));
    resolve_installed_binary_path(is_windows(), &host_update_install_dir(), &exec_path)
}

pub fn resolve_launch_auto_update_state_path(base_dir: &Path) -> PathBuf {
    base_dir.join("launch-auto-update.json")
}

pub fn load_launch_auto_update_state(state_path: &Path) -> LaunchAutoUpdateState {
    let Ok(raw) = std::fs::read_to_string(state_path) else {
        return LaunchAutoUpdateState::default();
    };
    let Ok(Value::Object(parsed)) = serde_json::from_str::<Value>(&raw) else {
        return LaunchAutoUpdateState::default();
    };
    let get = |key: &str| parsed.get(key).and_then(Value::as_str).map(str::to_string);
    LaunchAutoUpdateState {
        last_checked_at: get("last_checked_at"),
        last_seen_version: get("last_seen_version"),
        last_installed_version: get("last_installed_version"),
    }
}

pub fn save_launch_auto_update_state(state: &LaunchAutoUpdateState, state_path: &Path) {
    if let Some(dir) = state_path.parent() {
        let _ = std::fs::create_dir_all(dir);
    }
    let mut map = serde_json::Map::new();
    if let Some(checked) = &state.last_checked_at {
        map.insert(
            "last_checked_at".to_string(),
            Value::String(checked.clone()),
        );
    }
    map.insert(
        "last_seen_version".to_string(),
        state
            .last_seen_version
            .clone()
            .map(Value::String)
            .unwrap_or(Value::Null),
    );
    if let Some(installed) = &state.last_installed_version {
        map.insert(
            "last_installed_version".to_string(),
            Value::String(installed.clone()),
        );
    }
    let json = serde_json::to_string_pretty(&Value::Object(map)).expect("state serializes");
    if let Ok(mut file) = std::fs::File::create(state_path) {
        use std::io::Write;
        let _ = file
            .write_all(format!("{json}\n").as_bytes())
            .and_then(|()| file.sync_all());
    }
}

pub fn normalize_version(value: Option<&str>) -> Option<String> {
    let normalized = value?.trim().trim_start_matches(['v', 'V']).to_string();
    if normalized.is_empty() {
        None
    } else {
        Some(normalized)
    }
}

fn release_number(value: &str) -> &str {
    let value = value.trim();
    let Some(rest) = value.strip_prefix("tokevo-") else {
        return value;
    };
    ["prod-", "stag-", "dev-"]
        .iter()
        .find_map(|band| rest.strip_prefix(band))
        .unwrap_or(rest)
}

pub fn compare_versions(a: &str, b: &str) -> Option<std::cmp::Ordering> {
    fn parse(value: &str) -> Option<Vec<u64>> {
        let normalized = normalize_version(Some(release_number(value)))?;
        let numeric_end = normalized.find(['-', '+']).unwrap_or(normalized.len());
        let numeric = &normalized[..numeric_end];
        let parts: Vec<&str> = numeric.split('.').collect();
        if parts.len() < 2 {
            return None;
        }
        parts
            .iter()
            .map(|part| {
                if part.is_empty() || !part.chars().all(|c| c.is_ascii_digit()) {
                    None
                } else {
                    part.parse::<u64>().ok()
                }
            })
            .collect()
    }

    let left = parse(a)?;
    let right = parse(b)?;
    let max_len = left.len().max(right.len());
    for index in 0..max_len {
        let l = left.get(index).copied().unwrap_or(0);
        let r = right.get(index).copied().unwrap_or(0);
        if l != r {
            return Some(l.cmp(&r));
        }
    }
    Some(std::cmp::Ordering::Equal)
}

pub fn should_check_launch_auto_update(
    last_checked_at: Option<&str>,
    now: chrono::DateTime<chrono::Utc>,
    cooldown_ms: i64,
) -> bool {
    let Some(last_checked_at) = last_checked_at else {
        return true;
    };
    let Some(parsed) = crate::fmt::parse_iso_date(last_checked_at) else {
        return true;
    };
    (now - parsed).num_milliseconds() >= cooldown_ms
}

pub fn relaunch_updated_binary(binary_path: &Path, args: &[String]) -> ! {
    crate::process::hold_terminal_signals();
    let mut command = Command::new(binary_path);
    command.args(args).env("TOKEVO_SKIP_AUTO_UPDATE", "1");
    let status = command
        .spawn()
        .and_then(|mut child| crate::process::wait_forwarding_signals(&mut child));
    match status {
        Ok(status) => std::process::exit(crate::process::exit_code_from_status(status)),
        Err(err) => {
            log_error(&format!("Failed to restart updated Tokevo CLI: {err}"));
            std::process::exit(1);
        }
    }
}

pub fn prepare_platform_binary(binary_path: &Path, platform: &str) -> Result<(), String> {
    if platform != "darwin" && platform != "macos" {
        return Ok(());
    }
    let quiet = |cmd: &mut Command| {
        cmd.stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .status()
    };
    let _ = quiet(Command::new("xattr").arg("-c").arg(binary_path));
    let _ = quiet(
        Command::new("codesign")
            .arg("--remove-signature")
            .arg(binary_path),
    );
    let status = quiet(
        Command::new("codesign")
            .arg("--force")
            .arg("--sign")
            .arg("-")
            .arg(binary_path),
    );
    match status {
        Ok(status) if status.success() => Ok(()),
        Ok(_) => Err("Failed to codesign macOS binary".to_string()),
        Err(err) => Err(format!("Failed to codesign macOS binary: {err}")),
    }
}

pub fn install_downloaded_binary(
    windows: bool,
    install_dir: &Path,
    binary_path: &Path,
    downloaded: &Path,
    version: Option<&str>,
) -> Result<PathBuf, String> {
    if windows {
        return install_windows_binary(install_dir, binary_path, downloaded, version);
    }
    let tmp_path = downloaded;
    std::fs::create_dir_all(install_dir).map_err(|err| err.to_string())?;

    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(tmp_path, std::fs::Permissions::from_mode(0o755))
            .map_err(|err| err.to_string())?;
    }
    prepare_platform_binary(tmp_path, std::env::consts::OS)?;
    std::fs::rename(tmp_path, binary_path).map_err(|err| err.to_string())?;
    Ok(binary_path.to_path_buf())
}

#[cfg(windows)]
fn install_windows_binary(
    install_dir: &Path,
    binary_path: &Path,
    tmp_path: &Path,
    version: Option<&str>,
) -> Result<PathBuf, String> {
    let probe = |exe: &Path| windows_layout::probe_version(exe, version);
    match windows_layout_for(install_dir) {
        Some(layout) if layout.owns(binary_path) => {
            let keep: Vec<PathBuf> = std::env::current_exe()
                .ok()
                .and_then(|exe| windows_layout::running_release_dir(&exe))
                .into_iter()
                .collect();
            windows_layout::install_release(
                &layout,
                tmp_path,
                version,
                &windows_layout::Junction,
                &probe,
                &keep,
            )
        }
        _ => {
            windows_layout::reap_aside_files(binary_path);
            windows_layout::swap_in_place(binary_path, tmp_path, false)?;
            if let Err(err) = probe(binary_path) {
                windows_layout::undo_swap(binary_path);
                return Err(err);
            }
            Ok(binary_path.to_path_buf())
        }
    }
}

#[cfg(not(windows))]
fn install_windows_binary(
    _install_dir: &Path,
    _binary_path: &Path,
    tmp_path: &Path,
    _version: Option<&str>,
) -> Result<PathBuf, String> {
    let _ = std::fs::remove_file(tmp_path);
    Err("Windows installs can only be updated by a Windows binary".to_string())
}

fn windows_layout_for(install_dir: &Path) -> Option<WindowsLayout> {
    install_dir.parent().map(|root| WindowsLayout {
        root: root.to_path_buf(),
        exe_name: installed_binary_file_name(true, crate::band::current()),
    })
}

pub fn download_path_for(windows: bool, install_dir: &Path, binary_path: &Path) -> PathBuf {
    if windows {
        if let Some(layout) = windows_layout_for(install_dir).filter(|l| l.owns(binary_path)) {
            return layout.new_download_path();
        }
    }
    tmp_download_path(binary_path)
}

pub fn tmp_download_path(binary_path: &Path) -> PathBuf {
    let mut os_string = binary_path.as_os_str().to_os_string();
    os_string.push(format!(".{}.tmp", std::process::id()));
    PathBuf::from(os_string)
}

pub fn parse_cli_manifest(manifest_text: &str, binary_name: &str) -> Result<String, String> {
    let lowered = manifest_text.to_lowercase();
    if lowered.contains("<!doctype") || lowered.contains("<html") {
        return Err("CLI manifest returned HTML instead of JSON".to_string());
    }
    let manifest: Value = serde_json::from_str(manifest_text)
        .map_err(|err| format!("CLI manifest is not valid JSON: {err}"))?;
    manifest
        .get(format!("sha256_{binary_name}").as_str())
        .and_then(Value::as_str)
        .map(|hash| hash.trim().to_lowercase())
        .filter(|hash| hash.len() == 64 && hash.bytes().all(|b| b.is_ascii_hexdigit()))
        .ok_or_else(|| format!("No CLI binary published for {binary_name}"))
}

pub fn fetch_cli_download_plan(
    releases_url: &str,
    binary_name: &str,
) -> Result<CliDownloadPlan, String> {
    let manifest_url = crate::release::manifest_url(releases_url);
    let response = http_get(&manifest_url, vec![], Some(MANIFEST_TIMEOUT))?;
    if !response.ok() {
        return Err(format!(
            "Failed to fetch CLI manifest: HTTP {}",
            response.status
        ));
    }
    let manifest_text = response.text();
    let sha256 = parse_cli_manifest(&manifest_text, binary_name)?;
    let parsed: Value = serde_json::from_str(&manifest_text).unwrap_or(Value::Null);
    Ok(CliDownloadPlan {
        manifest_url,
        binary_name: binary_name.to_string(),
        binary_url: crate::release::asset_url(releases_url, binary_name),
        version: parsed
            .get("version")
            .and_then(Value::as_str)
            .map(str::to_string),
        sha256,
    })
}

pub fn verify_downloaded_binary(path: &Path, expected_sha256: &str) -> Result<(), String> {
    use sha2::{Digest, Sha256};
    let bytes = std::fs::read(path).map_err(|err| err.to_string())?;
    let actual: String = Sha256::digest(&bytes)
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect();
    if actual != expected_sha256.trim().to_lowercase() {
        let _ = std::fs::remove_file(path);
        return Err(format!(
            "Downloaded binary failed checksum verification (expected sha256 {expected_sha256}, got {actual})"
        ));
    }
    Ok(())
}

pub fn download_cli_binary_to_file(binary_url: &str, output_path: &Path) -> Result<(), String> {
    use std::io::Write;
    if let Some(dir) = output_path.parent() {
        std::fs::create_dir_all(dir).map_err(|err| err.to_string())?;
    }
    let download = || -> Result<(), String> {
        let response = http_get(binary_url, vec![], Some(DOWNLOAD_TIMEOUT))?;
        if !response.ok() {
            return Err(format!(
                "Failed to download {binary_url}: HTTP {}",
                response.status
            ));
        }
        let mut file = std::fs::File::create(output_path).map_err(|err| err.to_string())?;
        file.write_all(&response.body)
            .map_err(|err| err.to_string())?;
        file.sync_all().map_err(|err| err.to_string())
    };
    if let Err(err) = download() {
        let _ = std::fs::remove_file(output_path);
        return Err(err);
    }
    Ok(())
}

pub fn should_skip_auto_update_from_env(env: &dyn Fn(&str) -> Option<String>) -> bool {
    env("TOKEVO_SKIP_AUTO_UPDATE").as_deref() == Some("1")
        || env("TOKEVO_DISABLE_AUTO_UPDATE").as_deref() == Some("1")
        || env("BUN_TEST").is_some_and(|v| !v.is_empty())
        || env("NODE_ENV").as_deref() == Some("test")
}

fn real_env(name: &str) -> Option<String> {
    std::env::var(name).ok()
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AutoUpdateOutcome {
    Skipped,
    UpToDate,
    Failed,
}

pub fn maybe_auto_update_before_launch(command_args: &[String]) -> AutoUpdateOutcome {
    auto_update_before_launch(command_args, true)
}

pub fn auto_update_for_unknown_launch(command_args: &[String]) -> AutoUpdateOutcome {
    auto_update_before_launch(command_args, false)
}

fn auto_update_before_launch(command_args: &[String], respect_cooldown: bool) -> AutoUpdateOutcome {
    if should_skip_auto_update_from_env(&real_env) {
        return AutoUpdateOutcome::Skipped;
    }

    let now = chrono::Utc::now();
    let state_path = resolve_launch_auto_update_state_path(&config_dir());
    let state = load_launch_auto_update_state(&state_path);
    if respect_cooldown
        && !should_check_launch_auto_update(
            state.last_checked_at.as_deref(),
            now,
            LAUNCH_AUTO_UPDATE_COOLDOWN_MS,
        )
    {
        return AutoUpdateOutcome::Skipped;
    }

    let releases_url = crate::release::releases_url();

    let windows = is_windows();
    let now_iso = now.format("%Y-%m-%dT%H:%M:%S%.3fZ").to_string();

    enum AttemptOutcome {
        UpToDate,
        Relaunch(PathBuf),
    }

    let attempt = || -> Result<AttemptOutcome, String> {
        let plan = fetch_cli_download_plan(&releases_url, &host_update_binary_name())?;
        let current_version =
            normalize_version(Some(CLI_VERSION)).unwrap_or_else(|| CLI_VERSION.to_string());
        let latest_version = normalize_version(plan.version.as_deref());

        save_launch_auto_update_state(
            &LaunchAutoUpdateState {
                last_checked_at: Some(now_iso.clone()),
                last_seen_version: latest_version.clone(),
                last_installed_version: state.last_installed_version.clone(),
            },
            &state_path,
        );

        let Some(latest_version) = latest_version else {
            return Ok(AttemptOutcome::UpToDate);
        };
        match compare_versions(&current_version, &latest_version) {
            Some(std::cmp::Ordering::Less) => {}
            _ => return Ok(AttemptOutcome::UpToDate),
        }

        log_info(&format!(
            "Updating Tokevo CLI from {current_version} to {latest_version} before launch..."
        ));
        let install_dir = host_update_install_dir();
        let binary_path = host_installed_binary_path();
        let tmp_path = download_path_for(windows, &install_dir, &binary_path);
        download_cli_binary_to_file(&plan.binary_url, &tmp_path)?;
        verify_downloaded_binary(&tmp_path, &plan.sha256)?;
        let relaunch_path = install_downloaded_binary(
            windows,
            &install_dir,
            &binary_path,
            &tmp_path,
            plan.version.as_deref(),
        )?;

        save_launch_auto_update_state(
            &LaunchAutoUpdateState {
                last_checked_at: Some(now_iso.clone()),
                last_seen_version: Some(latest_version.clone()),
                last_installed_version: Some(latest_version.clone()),
            },
            &state_path,
        );

        log_info(&format!(
            "CLI updated to {latest_version}. Restarting launch with the new binary..."
        ));
        Ok(AttemptOutcome::Relaunch(relaunch_path))
    };

    match attempt() {
        Ok(AttemptOutcome::Relaunch(binary_path)) => {
            relaunch_updated_binary(&binary_path, command_args);
        }
        Ok(AttemptOutcome::UpToDate) => AutoUpdateOutcome::UpToDate,
        Err(_) => {
            save_launch_auto_update_state(
                &LaunchAutoUpdateState {
                    last_checked_at: Some(now_iso),
                    last_seen_version: state.last_seen_version,
                    last_installed_version: state.last_installed_version,
                },
                &state_path,
            );
            AutoUpdateOutcome::Failed
        }
    }
}

pub fn run_update(force: bool) {
    let releases_url = crate::release::releases_url();
    let binary_name = host_update_binary_name();
    log_info("Checking for updates...");

    let plan = match fetch_cli_download_plan(&releases_url, &binary_name) {
        Ok(plan) => plan,
        Err(err) => {
            log_error(&format!("Failed to check for updates: {err}"));
            std::process::exit(1);
        }
    };

    match plan
        .version
        .as_deref()
        .map(|latest| (latest, compare_versions(CLI_VERSION, latest)))
    {
        Some((latest, Some(std::cmp::Ordering::Less))) => {
            log_info(&format!("Updating from {CLI_VERSION} to {latest}..."));
        }
        Some((latest, Some(_))) if !force => {
            log_success(&format!(
                "Already up to date ({CLI_VERSION}; the manifest offers {latest})."
            ));
            return;
        }
        Some((latest, Some(_))) => {
            log_warning(&format!(
                "Reinstalling {latest} over {CLI_VERSION} because --force was given."
            ));
        }
        _ => {}
    }

    log_info(&format!("Downloading update via {}...", plan.manifest_url));
    log_info(&format!("Downloading {}...", plan.binary_url));

    let apply = || -> Result<PathBuf, String> {
        let windows = is_windows();
        let install_dir = host_update_install_dir();
        let binary_path = host_installed_binary_path();
        let tmp_path = download_path_for(windows, &install_dir, &binary_path);
        download_cli_binary_to_file(&plan.binary_url, &tmp_path)?;
        verify_downloaded_binary(&tmp_path, &plan.sha256)?;
        install_downloaded_binary(
            windows,
            &install_dir,
            &binary_path,
            &tmp_path,
            plan.version.as_deref(),
        )
    };

    match apply() {
        Ok(installed) => {
            log_success(&format!(
                "Updated successfully to {}.",
                plan.version.as_deref().unwrap_or("the latest version")
            ));
            log_info(&format!("Installed at {}", installed.display()));
            if is_windows() {
                log_info(
                    "Tokevo sessions already running stay on the old version until they exit.",
                );
            }
        }
        Err(err) => {
            log_error(&format!("Update failed: {err}"));
            std::process::exit(1);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::{json, serve};

    #[test]
    fn resolves_update_binary_names_per_platform() {
        assert_eq!(
            resolve_update_binary_name("win32", "x64"),
            "tokevo-windows-x64.exe"
        );
        assert_eq!(
            resolve_update_binary_name("windows", "x86_64"),
            "tokevo-windows-x64.exe"
        );
        assert_eq!(
            resolve_update_binary_name("darwin", "arm64"),
            "tokevo-darwin-arm64"
        );
        assert_eq!(
            resolve_update_binary_name("macos", "aarch64"),
            "tokevo-darwin-arm64"
        );
        assert_eq!(
            resolve_update_binary_name("linux", "x64"),
            "tokevo-linux-x64"
        );
        assert_eq!(
            resolve_update_binary_name("linux", "aarch64"),
            "tokevo-linux-arm64"
        );
    }

    #[test]
    fn stores_launch_auto_update_state_in_the_tokevo_config_dir() {
        assert_eq!(
            resolve_launch_auto_update_state_path(Path::new("/tmp/tokevo")),
            PathBuf::from("/tmp/tokevo/launch-auto-update.json")
        );
    }

    #[test]
    fn state_files_round_trip_and_tolerate_garbage() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("launch-auto-update.json");
        let state = LaunchAutoUpdateState {
            last_checked_at: Some("2026-04-10T00:00:00.000Z".to_string()),
            last_seen_version: Some("2.6.0".to_string()),
            last_installed_version: None,
        };
        save_launch_auto_update_state(&state, &path);
        assert_eq!(load_launch_auto_update_state(&path), state);

        std::fs::write(&path, "[]").unwrap();
        assert_eq!(
            load_launch_auto_update_state(&path),
            LaunchAutoUpdateState::default()
        );
        std::fs::write(&path, "not json").unwrap();
        assert_eq!(
            load_launch_auto_update_state(&path),
            LaunchAutoUpdateState::default()
        );
        assert_eq!(
            load_launch_auto_update_state(&dir.path().join("missing.json")),
            LaunchAutoUpdateState::default()
        );
    }

    #[test]
    fn resolves_installed_binary_paths() {
        assert_eq!(
            resolve_installed_binary_path(
                false,
                Path::new("/home/me/.local/bin"),
                Path::new("/opt/somewhere/tokevo"),
            ),
            PathBuf::from("/opt/somewhere/tokevo")
        );
        assert_eq!(
            resolve_installed_binary_path(
                false,
                Path::new("/home/me/.local/bin"),
                Path::new("/usr/bin/cargo"),
            ),
            PathBuf::from("/home/me/.local/bin/tokevo")
        );
        assert_eq!(
            resolve_installed_binary_path(
                true,
                Path::new("C:/Users/me/.tokevo/bin"),
                Path::new("C:/Program Files/Bun/bun.exe"),
            ),
            PathBuf::from("C:/Users/me/.tokevo/bin/tokevo.exe")
        );
        assert_eq!(
            resolve_installed_binary_path(
                true,
                Path::new("C:/Users/me/.tokevo/bin"),
                Path::new("C:/Users/me/.tokevo/versions/tokevo-v0.1.81/tokevo.exe"),
            ),
            PathBuf::from("C:/Users/me/.tokevo/bin/tokevo.exe")
        );
        assert_eq!(
            resolve_installed_binary_path(
                true,
                Path::new("C:/Users/me/.tokevo/bin"),
                Path::new("D:/tools/tokevo.exe"),
            ),
            PathBuf::from("D:/tools/tokevo.exe")
        );
    }

    #[test]
    fn parses_the_published_checksum() {
        let good = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9";
        assert_eq!(
            parse_cli_manifest(
                &format!(
                    r#"{{"version":"0.1.43","sha256_tokevo-windows-x64.exe":"{}"}}"#,
                    good.to_uppercase()
                ),
                "tokevo-windows-x64.exe"
            )
            .unwrap(),
            good
        );
    }

    #[test]
    fn rejects_html_fallback_pages() {
        let err = parse_cli_manifest("<!DOCTYPE html><html></html>", "tokevo-windows-x64.exe")
            .unwrap_err();
        assert!(err.contains("HTML"));
    }

    #[test]
    fn rejects_manifests_without_the_binary() {
        let err = parse_cli_manifest(r#"{"version":"1"}"#, "tokevo-linux-x64").unwrap_err();
        assert!(err.contains("No CLI binary published for tokevo-linux-x64"));
        let err = parse_cli_manifest(
            r#"{"sha256_tokevo-linux-x64":"deadbeef"}"#,
            "tokevo-linux-x64",
        )
        .unwrap_err();
        assert!(err.contains("No CLI binary published"));
        assert!(parse_cli_manifest("{invalid", "x")
            .unwrap_err()
            .contains("not valid JSON"));
    }

    #[test]
    fn version_helpers_normalize_and_compare() {
        assert_eq!(normalize_version(Some("v2.3.0")).as_deref(), Some("2.3.0"));
        assert_eq!(normalize_version(Some("  ")), None);
        assert_eq!(normalize_version(None), None);
        assert_eq!(
            compare_versions("2.3.0", "2.4.0"),
            Some(std::cmp::Ordering::Less)
        );
        assert_eq!(
            compare_versions("2.4.0", "2.3.0"),
            Some(std::cmp::Ordering::Greater)
        );
        assert_eq!(
            compare_versions("2.3.0", "2.3.0"),
            Some(std::cmp::Ordering::Equal)
        );
        assert_eq!(
            compare_versions("2.5.0", "99.0.0.102"),
            Some(std::cmp::Ordering::Less)
        );
        assert_eq!(compare_versions("abc", "2.3.0"), None);
    }

    #[test]
    fn release_tags_compare_by_their_number() {
        use std::cmp::Ordering;
        assert_eq!(
            compare_versions("tokevo-v0.1.55", "tokevo-v0.1.55"),
            Some(Ordering::Equal)
        );
        assert_eq!(
            compare_versions("tokevo-v0.1.48", "tokevo-v0.1.55"),
            Some(Ordering::Less)
        );
        assert_eq!(
            compare_versions("tokevo-v0.1.43.002", "tokevo-v0.1.43"),
            Some(Ordering::Greater)
        );
        assert_eq!(
            compare_versions("tokevo-stag-v0.1.52", "0.1.55"),
            Some(Ordering::Less)
        );
        assert_eq!(compare_versions("tokevo-vnext", "0.1.55"), None);
    }

    #[test]
    fn cooldown_gates_the_auto_update_check() {
        let now = crate::fmt::parse_iso_date("2026-04-10T00:00:00Z").unwrap();
        assert!(should_check_launch_auto_update(None, now, 1000));
        assert!(should_check_launch_auto_update(Some("garbage"), now, 1000));
        assert!(!should_check_launch_auto_update(
            Some("2026-04-10T00:00:00Z"),
            crate::fmt::parse_iso_date("2026-04-10T00:00:05Z").unwrap(),
            60_000,
        ));
        assert!(should_check_launch_auto_update(
            Some("2026-04-09T00:00:00Z"),
            now,
            60_000,
        ));
    }

    #[test]
    fn builds_the_binary_url_from_the_published_manifest() {
        let server_body = r#"{"version":"0.1.43","sha256_tokevo-windows-x64.exe":"b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"}"#.to_string();
        let server = serve(move |req| {
            assert_eq!(req.path, "/manifest.json");
            json(200, &server_body)
        });
        let plan = fetch_cli_download_plan(&server.url, "tokevo-windows-x64.exe").unwrap();
        assert_eq!(plan.manifest_url, format!("{}/manifest.json", server.url));
        assert_eq!(
            plan.binary_url,
            format!("{}/tokevo-windows-x64.exe", server.url)
        );
        assert_eq!(plan.version.as_deref(), Some("0.1.43"));
        assert_eq!(
            plan.sha256,
            "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
        );
    }

    #[test]
    fn a_manifest_without_the_binary_is_not_a_plan() {
        let server = serve(|_| json(200, r#"{"version":"2.6.0"}"#));
        let err = fetch_cli_download_plan(&server.url, "tokevo-linux-x64").unwrap_err();
        assert!(err.contains("No CLI binary published"));
    }

    #[test]
    fn manifest_and_binaries_follow_redirects_to_a_separate_asset_origin() {
        let checksum = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9";
        for prefix in ["tokevo", "tokevo-stag"] {
            let binaries: Vec<String> = [
                "linux-x64",
                "linux-arm64",
                "darwin-arm64",
                "darwin-x64",
                "windows-x64.exe",
            ]
            .map(|platform| format!("{prefix}-{platform}"))
            .into();
            let mut manifest =
                serde_json::json!({"version": "1.2.3", "claude_code_version": "2.1.321"});
            for binary in &binaries {
                manifest[format!("sha256_{binary}")] = serde_json::json!(checksum);
            }
            let assets = serve(move |req| {
                if req.path == "/manifest.json" {
                    json(200, manifest.to_string())
                } else {
                    json(200, "hello world")
                }
            });
            let asset_origin = assets.url.clone();
            let website = serve(move |req| {
                let mut response = json(302, "");
                response
                    .headers
                    .push(("Location".into(), format!("{asset_origin}{}", req.path)));
                response
            });
            for binary in binaries {
                let plan = fetch_cli_download_plan(&website.url, &binary).unwrap();
                assert_eq!(plan.version.as_deref(), Some("1.2.3"));
                assert_eq!(plan.binary_url, format!("{}/{binary}", website.url));
                let directory = tempfile::tempdir().unwrap();
                let file = directory.path().join("download");
                download_cli_binary_to_file(&plan.binary_url, &file).unwrap();
                verify_downloaded_binary(&file, &plan.sha256).unwrap();
                assert_eq!(std::fs::read(&file).unwrap(), b"hello world");
            }
        }
    }

    #[test]
    fn verifies_manifest_checksums() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("tokevo-download");
        std::fs::write(&path, b"hello world").unwrap();
        let good = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9";

        assert!(verify_downloaded_binary(&path, good).is_ok());
        assert!(verify_downloaded_binary(&path, &good.to_uppercase()).is_ok());
        assert!(path.exists());

        let err = verify_downloaded_binary(&path, "deadbeef").unwrap_err();
        assert!(err.contains("checksum"));
        assert!(!path.exists());
    }

    #[test]
    fn download_plan_normalizes_the_published_sha256() {
        let body = format!(
            r#"{{"version":"2.6.0","sha256_tokevo-linux-x64":"{}"}}"#,
            "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9".to_uppercase()
        );
        let server = serve(move |_| json(200, &body));
        let plan = fetch_cli_download_plan(&server.url, "tokevo-linux-x64").unwrap();
        assert_eq!(
            plan.sha256,
            "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
        );
    }

    #[test]
    fn downloads_the_binary_to_the_output_file() {
        let dir = tempfile::tempdir().unwrap();
        let output_path = dir.path().join("tokevo-test");
        let server = serve(|req| {
            let body = match req.path.as_str() {
                "/tokevo-linux-x64" => "hello world",
                _ => "",
            };
            crate::testutil::TestResponse {
                headers: Vec::new(),
                status: 200,
                body: body.to_string(),
                content_type: "application/octet-stream",
            }
        });
        download_cli_binary_to_file(&format!("{}/tokevo-linux-x64", server.url), &output_path)
            .unwrap();
        assert_eq!(
            std::fs::read_to_string(&output_path).unwrap(),
            "hello world"
        );
    }

    #[test]
    fn failed_downloads_clean_up_the_partial_file() {
        let dir = tempfile::tempdir().unwrap();
        let output_path = dir.path().join("tokevo-test");
        let server = serve(|_| json(404, "{}"));
        let err =
            download_cli_binary_to_file(&format!("{}/tokevo-linux-x64", server.url), &output_path)
                .unwrap_err();
        assert!(err.contains("HTTP 404"));
        assert!(!output_path.exists());
    }

    #[cfg(unix)]
    #[test]
    fn installs_the_downloaded_binary_directly_on_unix() {
        use std::os::unix::fs::PermissionsExt;
        let dir = tempfile::tempdir().unwrap();
        let binary_path = dir.path().join("tokevo");
        std::fs::write(&binary_path, "old-binary").unwrap();
        std::fs::write(tmp_download_path(&binary_path), "new-binary").unwrap();

        let installed = install_downloaded_binary(
            false,
            dir.path(),
            &binary_path,
            &tmp_download_path(&binary_path),
            None,
        )
        .unwrap();
        assert_eq!(installed, binary_path);
        assert_eq!(std::fs::read_to_string(&binary_path).unwrap(), "new-binary");
        assert!(!tmp_download_path(&binary_path).exists());
        let mode = std::fs::metadata(&binary_path)
            .unwrap()
            .permissions()
            .mode();
        assert_eq!(mode & 0o777, 0o755);
    }

    #[test]
    fn env_guards_skip_the_auto_update() {
        let env_with = |pairs: &'static [(&'static str, &'static str)]| {
            move |name: &str| -> Option<String> {
                pairs
                    .iter()
                    .find(|(key, _)| *key == name)
                    .map(|(_, value)| value.to_string())
            }
        };
        assert!(should_skip_auto_update_from_env(&env_with(&[(
            "TOKEVO_SKIP_AUTO_UPDATE",
            "1"
        )])));
        assert!(should_skip_auto_update_from_env(&env_with(&[(
            "TOKEVO_DISABLE_AUTO_UPDATE",
            "1"
        )])));
        assert!(should_skip_auto_update_from_env(&env_with(&[(
            "BUN_TEST", "1"
        )])));
        assert!(should_skip_auto_update_from_env(&env_with(&[(
            "NODE_ENV", "test"
        )])));
        assert!(!should_skip_auto_update_from_env(&env_with(&[])));
        assert!(!should_skip_auto_update_from_env(&env_with(&[
            ("TOKEVO_SKIP_AUTO_UPDATE", "0"),
            ("NODE_ENV", "production"),
        ])));
    }

    #[test]
    fn the_update_guard_only_admits_a_strictly_newer_manifest() {
        use std::cmp::Ordering;

        assert_eq!(compare_versions("2.6.0", "2.6.1"), Some(Ordering::Less));
        assert_eq!(compare_versions("2.6.0", "2.6.0"), Some(Ordering::Equal));
        assert_eq!(compare_versions("2.6.0", "2.5.0"), Some(Ordering::Greater));
        assert_eq!(compare_versions("2.6.0", "not-a-version"), None);
        assert_eq!(compare_versions("2.6.0", ""), None);
    }

    #[test]
    fn band_binaries_carry_their_own_asset_names() {
        assert_eq!(
            resolve_update_binary_name_for_band("linux", "x64", Band::Prod),
            "tokevo-linux-x64"
        );
        assert_eq!(
            resolve_update_binary_name_for_band("windows", "x64", Band::Stag),
            "tokevo-stag-windows-x64.exe"
        );
        assert_eq!(
            resolve_update_binary_name_for_band("darwin", "arm64", Band::Dev),
            "tokevo-dev-darwin-arm64"
        );
        assert_eq!(
            resolve_update_binary_name_for_band("linux", "aarch64", Band::Stag),
            "tokevo-stag-linux-arm64"
        );
    }

    #[test]
    fn band_installs_are_isolated_on_disk() {
        let home = Path::new("C:/Users/me");
        assert_eq!(
            resolve_update_install_dir_for_band(true, home, Band::Prod),
            PathBuf::from("C:/Users/me/.tokevo/bin")
        );
        assert_eq!(
            resolve_update_install_dir_for_band(true, home, Band::Stag),
            PathBuf::from("C:/Users/me/.tokevo-stag/bin")
        );
        assert_eq!(
            resolve_update_install_dir_for_band(false, Path::new("/home/me"), Band::Stag),
            PathBuf::from("/home/me/.local/bin")
        );
        assert_eq!(
            installed_binary_file_name(true, Band::Stag),
            "tokevo-stag.exe"
        );
        assert_eq!(installed_binary_file_name(false, Band::Dev), "tokevo-dev");
        assert_eq!(installed_binary_file_name(false, Band::Prod), "tokevo");

        let dir = Path::new("/home/me/.local/bin");
        assert_eq!(
            resolve_installed_binary_path_for_band(
                false,
                dir,
                Path::new("/opt/x/tokevo-stag"),
                Band::Stag
            ),
            PathBuf::from("/opt/x/tokevo-stag")
        );
        assert_eq!(
            resolve_installed_binary_path_for_band(
                false,
                dir,
                Path::new("/opt/x/tokevo"),
                Band::Stag
            ),
            PathBuf::from("/home/me/.local/bin/tokevo-stag")
        );
    }
}
