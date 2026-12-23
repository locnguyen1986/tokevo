// Port of commands/uninstall.ts — `tokevo uninstall [--force] [--purge]`.

use std::path::{Path, PathBuf};

use crate::commands::update::{host_installed_binary_path, windows_layout::move_aside};
use crate::config::{config_dir, config_file};
use crate::platform::is_windows;
use crate::ui::logger::{log_error, log_info, log_success};
use crate::ui::select::{ask, PromptInput};

pub struct UninstallPaths {
    pub binary_path: PathBuf,
    pub config_file: PathBuf,
    pub config_dir: PathBuf,
}

pub fn default_uninstall_paths() -> UninstallPaths {
    UninstallPaths {
        binary_path: host_installed_binary_path(),
        config_file: config_file(),
        config_dir: config_dir(),
    }
}

/// Remove the installed program. On Windows a running one can only be renamed;
/// the file left behind is returned.
fn remove_binary(
    path: &Path,
    windows: bool,
    remove: &dyn Fn(&Path) -> std::io::Result<()>,
) -> Result<Option<PathBuf>, String> {
    match remove(path) {
        Ok(()) => Ok(None),
        Err(_) if windows => move_aside(path).map(Some),
        Err(err) => Err(err.to_string()),
    }
}

/// Returns the process exit code instead of exiting, for testability.
pub fn run_uninstall_with(
    force: bool,
    purge: bool,
    paths: &UninstallPaths,
    confirm: &mut dyn FnMut() -> String,
) -> i32 {
    let binary_exists = paths.binary_path.exists();
    let has_config = paths.config_file.exists();

    if !binary_exists && !has_config {
        log_error("Tokevo does not appear to be installed.");
        return 1;
    }

    // Show summary of what will be removed.
    log_info("The following will be removed:");
    if binary_exists {
        log_info(&format!("  Binary: {}", paths.binary_path.display()));
    }
    if purge {
        log_info(&format!(
            "  Config directory: {}",
            paths.config_dir.display()
        ));
    } else if has_config {
        log_info(&format!("  Config file: {}", paths.config_file.display()));
    }

    // Prompt for confirmation unless --force.
    if !force {
        let answer = confirm().trim().to_lowercase();
        if answer != "y" && answer != "yes" {
            log_info("Uninstall cancelled.");
            return 0;
        }
    }

    if purge {
        // `tokevo up` keeps its data in here: deleting a database under a
        // running server leaves that server broken and unreachable.
        let stopped = crate::lite::Install::open(paths.config_dir.join("lite"))
            .and_then(|install| install.stop());
        match stopped {
            Ok(true) => log_success("Stopped Tokevo Lite"),
            Ok(false) => {}
            Err(err) => {
                log_error(&err.message);
                return 1;
            }
        }
    }

    // The credentials go first. The binary is running, and Windows does not
    // delete a running program, so what follows can leave files behind.
    if paths.config_file.exists() {
        match std::fs::remove_file(&paths.config_file) {
            Ok(()) => log_success(&format!(
                "Removed config file: {}",
                paths.config_file.display()
            )),
            Err(err) => {
                log_error(&format!("Failed to remove config file: {err}"));
                return 1;
            }
        }
    }

    let mut left_behind = None;
    if binary_exists {
        match remove_binary(&paths.binary_path, is_windows(), &|path| {
            std::fs::remove_file(path)
        }) {
            Ok(None) => log_success(&format!("Removed binary: {}", paths.binary_path.display())),
            Ok(left) => left_behind = left,
            Err(err) => {
                log_error(&format!("Failed to remove binary: {err}"));
                return 1;
            }
        }
    }

    if purge && paths.config_dir.exists() {
        match std::fs::remove_dir_all(&paths.config_dir) {
            Ok(()) => log_success(&format!(
                "Removed config directory: {}",
                paths.config_dir.display()
            )),
            // The Windows install lives in this directory.
            Err(_) if left_behind.is_some() => left_behind = Some(paths.config_dir.clone()),
            Err(err) => {
                log_error(&format!("Failed to remove config directory: {err}"));
                return 1;
            }
        }
    }
    if let Some(left) = left_behind {
        log_info(&format!(
            "The program is still running, so Windows keeps it. Delete this afterwards: {}",
            left.display()
        ));
    }

    log_info(
        "If you added the binary to PATH manually, remember to remove it from your shell profile.",
    );
    log_success("Tokevo CLI uninstalled successfully.");
    0
}

pub fn run_uninstall(force: bool, purge: bool) {
    let paths = default_uninstall_paths();
    let mut confirm =
        || ask("Proceed? [y/N]: ", PromptInput::Stdin).unwrap_or_else(|_| "n".to_string());
    let code = run_uninstall_with(force, purge, &paths, &mut confirm);
    let lite = crate::lite::default_home();
    if purge && code == 0 && lite.exists() && !lite.starts_with(&paths.config_dir) {
        log_info(&format!(
            "Tokevo Lite's data in {} was kept; stop it with `tokevo down` before deleting it.",
            lite.display()
        ));
    }
    std::process::exit(code);
}

#[cfg(test)]
mod tests {
    use super::*;

    fn temp_paths(dir: &std::path::Path) -> UninstallPaths {
        UninstallPaths {
            binary_path: dir.join("tokevo"),
            config_file: dir.join(".tokevo").join("config.json"),
            config_dir: dir.join(".tokevo"),
        }
    }

    #[test]
    fn errors_when_nothing_is_installed() {
        let dir = tempfile::tempdir().unwrap();
        let paths = temp_paths(dir.path());
        let mut confirm = || "y".to_string();
        assert_eq!(run_uninstall_with(false, false, &paths, &mut confirm), 1);
    }

    #[test]
    fn cancels_on_a_negative_answer() {
        let dir = tempfile::tempdir().unwrap();
        let paths = temp_paths(dir.path());
        std::fs::write(&paths.binary_path, "bin").unwrap();
        let mut confirm = || "n".to_string();
        assert_eq!(run_uninstall_with(false, false, &paths, &mut confirm), 0);
        assert!(paths.binary_path.exists());
    }

    #[test]
    fn a_running_windows_binary_is_moved_aside_and_named() {
        let dir = tempfile::tempdir().unwrap();
        let exe = dir.path().join("tokevo.exe");
        std::fs::write(&exe, "bin").unwrap();
        let locked = |_: &Path| Err(std::io::ErrorKind::PermissionDenied.into());
        assert!(remove_binary(&exe, false, &locked).is_err());
        assert!(exe.exists());
        let left = remove_binary(&exe, true, &locked).unwrap().unwrap();
        assert!(!exe.exists() && left.exists());
    }

    #[test]
    fn the_config_goes_even_when_the_binary_cannot() {
        let dir = tempfile::tempdir().unwrap();
        let paths = temp_paths(dir.path());
        std::fs::create_dir_all(&paths.config_dir).unwrap();
        std::fs::write(&paths.config_file, "{}").unwrap();
        // A directory in the binary's place cannot be removed as a file.
        std::fs::create_dir(&paths.binary_path).unwrap();
        let mut confirm = || "y".to_string();
        run_uninstall_with(true, false, &paths, &mut confirm);
        assert!(!paths.config_file.exists());
    }

    #[test]
    fn removes_binary_and_config_file_without_purge() {
        let dir = tempfile::tempdir().unwrap();
        let paths = temp_paths(dir.path());
        std::fs::create_dir_all(&paths.config_dir).unwrap();
        std::fs::write(&paths.binary_path, "bin").unwrap();
        std::fs::write(&paths.config_file, "{}").unwrap();
        std::fs::write(paths.config_dir.join("other.json"), "{}").unwrap();

        let mut confirm = || "yes".to_string();
        assert_eq!(run_uninstall_with(false, false, &paths, &mut confirm), 0);
        assert!(!paths.binary_path.exists());
        assert!(!paths.config_file.exists());
        // Without --purge the rest of ~/.tokevo stays.
        assert!(paths.config_dir.join("other.json").exists());
    }

    #[test]
    fn purge_removes_the_whole_config_directory_with_force() {
        let dir = tempfile::tempdir().unwrap();
        let paths = temp_paths(dir.path());
        std::fs::create_dir_all(&paths.config_dir).unwrap();
        std::fs::write(&paths.binary_path, "bin").unwrap();
        std::fs::write(&paths.config_file, "{}").unwrap();

        let mut confirm = || panic!("--force must skip the confirmation prompt");
        assert_eq!(run_uninstall_with(true, true, &paths, &mut confirm), 0);
        assert!(!paths.binary_path.exists());
        assert!(!paths.config_dir.exists());
    }
}
