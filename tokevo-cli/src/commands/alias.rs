use std::ffi::OsStr;
use std::path::{Path, PathBuf};

use crate::commands::update::host_installed_binary_path;
use crate::platform::is_windows;
use crate::ui::logger::{log_error, log_info, log_success};

const SCRIPT_MARK: &str = "@rem Another name for Tokevo";

const TAKEN: &str = "
    alias bash bg break builtin case cat cd chmod chown cmd command continue coproc cp curl declare dir disown
    do docker done echo elif else enable esac eval exec exit export false fg fi for function gh git hash help
    history if in jobs kill let local logout ls mkdir mv node npm npx popd powershell printf ps pushd pwd pwsh
    python python3 read readonly return rm select set sh shift source ssh sudo test then time times trap true
    type typeset ulimit umask unalias unset until wait wget where which while zsh
    claude codex copilot droid jan omp opencode pi";

pub fn parse_name(value: &str) -> Result<String, String> {
    let name = value.trim().to_ascii_lowercase();
    let shaped = (2..=24).contains(&name.len())
        && name.starts_with(|c: char| c.is_ascii_lowercase())
        && !name.ends_with('-')
        && name
            .chars()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-');
    if !shaped {
        return Err(
            "A command name has 2 to 24 letters, digits or dashes, and starts with a letter."
                .to_string(),
        );
    }
    if name == "tokevo" || name.starts_with("tokevo-") {
        return Err(format!("{name} is a name Tokevo uses itself."));
    }
    if TAKEN.split_whitespace().any(|taken| taken == name) {
        return Err(format!("{name} is already the name of another command."));
    }
    Ok(name)
}

pub struct Names<'a> {
    pub binary: &'a Path,
    pub windows: bool,
}

impl Names<'_> {
    fn dir(&self) -> &Path {
        self.binary.parent().unwrap_or_else(|| Path::new("."))
    }

    fn file(&self, name: &str) -> PathBuf {
        self.dir().join(if self.windows {
            format!("{name}.cmd")
        } else {
            name.to_string()
        })
    }

    fn owns(&self, path: &Path) -> bool {
        if self.windows {
            return is_script(path);
        }
        std::fs::read_link(path).is_ok_and(|target| self.dir().join(target) == self.binary)
    }

    pub fn list(&self) -> Vec<String> {
        let mut names: Vec<String> = std::fs::read_dir(self.dir())
            .into_iter()
            .flatten()
            .flatten()
            .filter(|entry| self.owns(&entry.path()))
            .filter_map(|entry| Some(entry.path().file_stem()?.to_str()?.to_string()))
            .filter(|name| parse_name(name).is_ok())
            .collect();
        names.sort();
        names
    }

    pub fn add(&self, value: &str, path: Option<&OsStr>) -> Result<(String, bool), String> {
        let name = parse_name(value)?;
        if !self.binary.exists() {
            return Err(format!(
                "Tokevo is not installed at {}. Install it first.",
                self.binary.display()
            ));
        }
        let file = self.file(&name);
        if let Some(other) = self.other_program(&name, path) {
            return Err(format!(
                "{name} already runs {}. Choose another name.",
                other.display()
            ));
        }
        if self.owns(&file) {
            return Ok((name, false));
        }
        self.write(&file, &name)
            .map_err(|err| format!("Could not create {}: {err}", file.display()))?;
        Ok((name, true))
    }

    fn other_program(&self, name: &str, path: Option<&OsStr>) -> Option<PathBuf> {
        let endings: &[&str] = if self.windows {
            &["cmd", "exe", "bat", "com", "ps1"]
        } else {
            &[""]
        };
        let elsewhere = path.map(std::env::split_paths).into_iter().flatten();
        std::iter::once(self.dir().to_path_buf())
            .chain(elsewhere)
            .flat_map(|dir| {
                endings
                    .iter()
                    .map(move |ending| dir.join(name).with_extension(ending))
            })
            .find(|file| std::fs::symlink_metadata(file).is_ok() && !self.owns(file))
    }

    fn write(&self, file: &Path, name: &str) -> std::io::Result<()> {
        if self.windows {
            let program = self.binary.file_name().unwrap_or_default();
            return std::fs::write(file, script(name, &program.to_string_lossy()));
        }
        link(self.binary, file)
    }

    pub fn remove(&self, value: &str) -> Result<String, String> {
        let name = parse_name(value)?;
        let file = self.file(&name);
        if !self.owns(&file) {
            return Err(format!("{name} is not another name for Tokevo here."));
        }
        std::fs::remove_file(&file)
            .map_err(|err| format!("Could not remove {}: {err}", file.display()))?;
        Ok(name)
    }
}

#[cfg(unix)]
fn link(binary: &Path, file: &Path) -> std::io::Result<()> {
    std::os::unix::fs::symlink(binary.file_name().unwrap_or_default(), file)
}

#[cfg(not(unix))]
fn link(_: &Path, _: &Path) -> std::io::Result<()> {
    Err(std::io::ErrorKind::Unsupported.into())
}

fn script(name: &str, program: &str) -> String {
    [
        SCRIPT_MARK,
        "@setlocal",
        &format!("@set \"{}={name}\"", crate::band::COMMAND_ENV_VAR),
        &format!("@\"%~dp0{program}\" %*"),
        "",
    ]
    .join("\r\n")
}

fn is_script(path: &Path) -> bool {
    path.extension()
        .is_some_and(|ending| ending.eq_ignore_ascii_case("cmd"))
        && std::fs::read_to_string(path).is_ok_and(|text| text.starts_with(SCRIPT_MARK))
}

pub fn carry_scripts(from: &Path, to: &Path) {
    for entry in std::fs::read_dir(from).into_iter().flatten().flatten() {
        let target = to.join(entry.file_name());
        if is_script(&entry.path()) && !target.exists() {
            let _ = std::fs::copy(entry.path(), target);
        }
    }
}

pub fn run_alias(name: Option<&str>, remove: bool) {
    let binary = host_installed_binary_path();
    let names = Names {
        binary: &binary,
        windows: is_windows(),
    };
    let result = match name {
        None => {
            let list = names.list();
            if list.is_empty() {
                log_info("No other name yet. Add one with: tokevo alias <name>");
            }
            for name in list {
                println!("{name}");
            }
            Ok(())
        }
        Some(name) if remove => names
            .remove(name)
            .map(|name| log_success(&format!("Removed {name}. tokevo still works."))),
        Some(name) => names
            .add(name, std::env::var_os("PATH").as_deref())
            .map(|(name, _)| log_success(&format!("{name} now runs Tokevo: {name} launch claude"))),
    };
    if let Err(message) = result {
        log_error(&message);
        std::process::exit(1);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn installed(windows: bool) -> (tempfile::TempDir, PathBuf) {
        let dir = tempfile::tempdir().unwrap();
        let binary = dir
            .path()
            .join(if windows { "tokevo.exe" } else { "tokevo" });
        std::fs::write(&binary, "bin").unwrap();
        (dir, binary)
    }

    #[test]
    fn names_are_plain_words_that_nothing_else_uses() {
        for (value, name) in [("acme", "acme"), (" Acme ", "acme"), ("my-ai2", "my-ai2")] {
            assert_eq!(parse_name(value).unwrap(), name);
        }
        for bad in [
            "",
            "a",
            "2ai",
            "-ai",
            "ai-",
            "a b",
            "a;rm",
            "../ai",
            "a'b",
            "ái",
            "claude",
            "git",
            "cd",
            "tokevo",
            "tokevo-dev",
            "abcdefghijklmnopqrstuvwxy",
        ] {
            assert!(parse_name(bad).is_err(), "{bad}");
        }
    }

    #[test]
    fn the_server_refuses_the_same_words() {
        let server =
            include_str!("../../../tokevo-services/services/core/internal/config/cli_command.go");
        let list = server
            .split("wordSet(`")
            .nth(1)
            .and_then(|rest| rest.split('`').next())
            .unwrap();
        assert!(list.split_whitespace().eq(TAKEN.split_whitespace()));
    }

    #[test]
    fn a_windows_name_is_a_script_that_an_update_keeps() {
        let (dir, binary) = installed(true);
        let names = Names {
            binary: &binary,
            windows: true,
        };
        assert!(names.add("acme", None).unwrap().1);
        assert!(!names.add("acme", None).unwrap().1);
        let text = std::fs::read_to_string(dir.path().join("acme.cmd")).unwrap();
        assert!(text.contains("@\"%~dp0tokevo.exe\" %*\r\n"), "{text}");
        std::fs::write(dir.path().join("other.cmd"), "@echo off").unwrap();
        assert_eq!(names.list(), ["acme"]);
        assert!(names.add("other", None).is_err());

        let next = tempfile::tempdir().unwrap();
        carry_scripts(dir.path(), next.path());
        assert!(next.path().join("acme.cmd").exists());
        assert!(!next.path().join("other.cmd").exists());
        names.remove("acme").unwrap();
        assert!(names.list().is_empty());
        assert!(names.remove("other").is_err());
    }

    #[cfg(unix)]
    #[test]
    fn a_name_follows_the_binary_and_never_hides_another_program() {
        let (dir, binary) = installed(false);
        let names = Names {
            binary: &binary,
            windows: false,
        };
        assert!(names.add("acme", None).unwrap().1);
        std::fs::write(dir.path().join("new"), "newer").unwrap();
        std::fs::rename(dir.path().join("new"), &binary).unwrap();
        assert_eq!(
            std::fs::read_to_string(dir.path().join("acme")).unwrap(),
            "newer"
        );
        assert_eq!(names.list(), ["acme"]);

        let elsewhere = tempfile::tempdir().unwrap();
        std::fs::write(elsewhere.path().join("taken"), "x").unwrap();
        let refused = names
            .add("taken", Some(elsewhere.path().as_os_str()))
            .unwrap_err();
        assert!(refused.contains("already runs"), "{refused}");
        std::fs::write(dir.path().join("mine"), "x").unwrap();
        assert!(names.add("mine", None).is_err());
        assert!(names.remove("mine").is_err());
        assert!(dir.path().join("mine").exists());
        names.remove("acme").unwrap();
        assert!(binary.exists() && names.list().is_empty());
    }

    #[test]
    fn a_name_needs_an_installed_binary() {
        let dir = tempfile::tempdir().unwrap();
        let binary = dir.path().join("tokevo");
        let names = Names {
            binary: &binary,
            windows: false,
        };
        assert!(names.add("acme", None).unwrap_err().contains("Install it"));
    }
}
