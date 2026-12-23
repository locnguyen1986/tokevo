use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

pub fn is_windows() -> bool {
    cfg!(windows)
}

pub fn is_mac() -> bool {
    cfg!(target_os = "macos")
}

pub fn home_dir() -> PathBuf {
    if cfg!(windows) {
        if let Some(profile) = std::env::var_os("USERPROFILE") {
            return PathBuf::from(profile);
        }
    }
    if let Some(home) = std::env::var_os("HOME") {
        return PathBuf::from(home);
    }
    #[allow(deprecated)]
    std::env::home_dir().unwrap_or_else(|| PathBuf::from("."))
}

pub fn get_shell_name() -> String {
    if is_windows() {
        return "powershell".to_string();
    }
    let shell = std::env::var("SHELL").unwrap_or_else(|_| "/bin/bash".to_string());
    Path::new(&shell)
        .file_name()
        .map(|name| name.to_string_lossy().to_string())
        .unwrap_or_else(|| "bash".to_string())
}

pub fn get_shell_profile() -> PathBuf {
    let home = home_dir();
    match get_shell_name().as_str() {
        "zsh" => home.join(".zshrc"),
        "fish" => home.join(".config").join("fish").join("config.fish"),
        _ => home.join(".bashrc"),
    }
}

pub fn shell_command(command_line: &str) -> Command {
    if is_windows() {
        let comspec = std::env::var("ComSpec").unwrap_or_else(|_| "cmd.exe".to_string());
        let mut cmd = Command::new(comspec);
        cmd.arg("/d").arg("/s").arg("/c").arg(command_line);
        cmd
    } else {
        let mut cmd = Command::new("/bin/sh");
        cmd.arg("-c").arg(command_line);
        cmd
    }
}

pub fn is_command_available(cmd: &str) -> bool {
    command_version_output(cmd).is_some()
}

pub fn command_version_output(cmd: &str) -> Option<String> {
    let output = shell_command(&format!("{cmd} --version"))
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .output()
        .ok()?;
    output
        .status
        .success()
        .then(|| String::from_utf8_lossy(&output.stdout).trim().to_string())
}

fn is_safe_browser_url(url: &str) -> bool {
    if !(url.starts_with("http://") || url.starts_with("https://")) {
        return false;
    }
    url.chars().all(|c| {
        c.is_ascii_alphanumeric()
            || matches!(
                c,
                '-' | '.'
                    | '_'
                    | '~'
                    | ':'
                    | '/'
                    | '?'
                    | '#'
                    | '['
                    | ']'
                    | '@'
                    | '!'
                    | '$'
                    | '&'
                    | '\''
                    | '('
                    | ')'
                    | '*'
                    | '+'
                    | ','
                    | ';'
                    | '='
                    | '%'
            )
    })
}

pub fn open_url(url: &str) {
    if !is_safe_browser_url(url) {
        return;
    }

    let mut command = if is_windows() {
        let comspec = std::env::var("ComSpec").unwrap_or_else(|_| "cmd.exe".to_string());
        let mut cmd = Command::new(comspec);
        cmd.arg("/d").arg("/s").arg("/c").arg("start").arg("");
        cmd.arg(url);
        cmd
    } else if is_mac() {
        let mut cmd = Command::new("open");
        cmd.arg(url);
        cmd
    } else {
        let mut cmd = Command::new("xdg-open");
        cmd.arg(url);
        cmd
    };
    let _ = command
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .status();
}

pub fn ensure_dir(dir: &Path) {
    if !dir.exists() {
        let _ = std::fs::create_dir_all(dir);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_plain_http_urls_are_handed_to_the_browser() {
        assert!(is_safe_browser_url("https://app.example.com"));
        assert!(is_safe_browser_url(
            "https://app.example.com/auth/cli?code=AB-cd_12&state=x%20y"
        ));
        assert!(is_safe_browser_url("http://localhost:8080/callback"));

        assert!(!is_safe_browser_url("https://x.example/\"; id; \""));
        assert!(!is_safe_browser_url("https://x.example/`id`"));
        assert!(!is_safe_browser_url("https://x.example/a b"));
        assert!(!is_safe_browser_url("https://x.example/a\\b"));
        assert!(!is_safe_browser_url("https://x.example/a\nid"));

        assert!(is_safe_browser_url("https://x.example/$(id)"));

        assert!(!is_safe_browser_url("file:///etc/passwd"));
        assert!(!is_safe_browser_url("javascript:alert(1)"));
        assert!(!is_safe_browser_url("data:text/html,<script>x</script>"));
        assert!(!is_safe_browser_url(""));
    }
}
