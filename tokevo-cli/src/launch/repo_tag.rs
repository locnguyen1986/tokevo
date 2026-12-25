use std::path::Path;
use std::process::{Command, Stdio};

use super::telemetry::{normalize_tag, Attribution, MAX_TAGS};
use crate::config::TokevoConfig;

pub const REPO_TAG_ENV: &str = "TOKEVO_REPO_TAG";
const KEY: &str = "repo:";
const SCHEMES: [&str; 6] = ["https", "http", "ssh", "git", "git+ssh", "ssh+git"];

pub fn enabled(env: Option<&str>, config: Option<&TokevoConfig>) -> bool {
    match env.map(|v| v.trim().to_ascii_lowercase()).as_deref() {
        Some("off" | "false" | "0" | "no") => false,
        Some("on" | "true" | "1" | "yes") => true,
        _ => config.and_then(|c| c.repo_tag).unwrap_or(true),
    }
}

pub fn enabled_here(config: Option<&TokevoConfig>) -> bool {
    enabled(std::env::var(REPO_TAG_ENV).ok().as_deref(), config)
}

fn repository_path(remote: &str) -> Option<&str> {
    let remote = remote.trim();
    if remote.contains("::") {
        return None;
    }
    let path = if let Some((scheme, rest)) = remote.split_once("://") {
        if !SCHEMES.contains(&scheme.to_ascii_lowercase().as_str()) {
            return None;
        }
        rest.split_once('/')?.1
    } else {
        let (host, path) = remote.split_once(':')?;
        if host.len() < 2 || host.contains(['/', '\\']) || path.starts_with('/') {
            return None;
        }
        path
    };
    let path = path.trim_matches('/');
    let path = path.strip_suffix(".git").unwrap_or(path);
    let segments: Vec<&str> = path.split('/').collect();
    (segments.len() >= 2 && segments.iter().all(|s| !matches!(*s, "" | "." | ".."))).then_some(path)
}

pub fn tag_from_remote(remote: &str) -> Option<String> {
    let path = repository_path(remote)?;
    if path.contains(['@', ':', ',']) {
        return None;
    }
    normalize_tag(&format!("{KEY}{path}"))
}

pub fn origin(dir: &Path) -> Option<String> {
    let output = Command::new("git")
        .args(["remote", "get-url", "origin"])
        .current_dir(dir)
        .stdin(Stdio::null())
        .stderr(Stdio::null())
        .output()
        .ok()?;
    output
        .status
        .success()
        .then(|| String::from_utf8_lossy(&output.stdout).trim().to_string())
}

pub fn add(attribution: &mut Attribution, remote: impl FnOnce() -> Option<String>) {
    if attribution.tags.len() >= MAX_TAGS || attribution.tags.iter().any(|t| t.starts_with(KEY)) {
        return;
    }
    if let Some(tag) = remote().and_then(|r| tag_from_remote(&r)) {
        attribution.tags.push(tag);
        attribution.tags.sort();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_remote_becomes_owner_and_name_only() {
        for remote in [
            "https://github.com/Acme/Web.git",
            "https://github.com/acme/web/",
            "https://someone:ghp_secret@github.com/acme/web.git",
            "https://ghp_secret@github.com:8443/acme/web",
            "git@github.com:acme/web.git",
            "ssh://git@github.com:22/acme/web.git",
            "github:acme/web",
        ] {
            assert_eq!(
                tag_from_remote(remote).as_deref(),
                Some("repo:acme/web"),
                "{remote}"
            );
        }
        assert_eq!(
            tag_from_remote("git@gitlab.example.com:group/sub/app.git").as_deref(),
            Some("repo:group/sub/app")
        );
    }

    #[test]
    fn a_local_path_or_a_credential_is_never_a_tag() {
        for remote in [
            "",
            "/home/me/work/web",
            "../acme/web",
            "./a:b/c",
            "file:///home/me/web.git",
            "C:/Users/me/web",
            "C:\\Users\\me\\web",
            "backup:/srv/git/web.git",
            "backup:~/git/web.git",
            "me:ghp_secret@github.com/acme/web",
            "https://github.com/acme/web?token=secret",
            "https://github.com/acme/web#secret",
            "https://github.com/web",
            "https://github.com",
            "https://github.com/acme/../web",
            "https://github.com/acme//web",
            "https://github.com/acme/my web",
            "ext::sh/run",
            "codecommit::eu-west-1://profile/web",
        ] {
            assert_eq!(tag_from_remote(remote), None, "{remote}");
        }
        let long = format!("https://github.com/acme/{}", "a".repeat(60));
        assert_eq!(tag_from_remote(&long), None);
    }

    fn with(tags: &[&str]) -> Vec<String> {
        let mut attribution = Attribution {
            tags: tags.iter().map(|t| t.to_string()).collect(),
            capture: None,
        };
        add(&mut attribution, || {
            Some("https://github.com/acme/web".into())
        });
        attribution.tags
    }

    #[test]
    fn it_joins_the_other_tags_but_never_a_second_repo_value() {
        assert_eq!(with(&[]), ["repo:acme/web"]);
        assert_eq!(
            with(&["exp-42", "team:robotics"]),
            ["exp-42", "repo:acme/web", "team:robotics"]
        );
        assert_eq!(with(&["repo:mine"]), ["repo:mine"]);
        let full: Vec<String> = (0..MAX_TAGS).map(|i| format!("t{i:02}")).collect();
        let full: Vec<&str> = full.iter().map(String::as_str).collect();
        assert_eq!(with(&full), full);
        let mut none = Attribution::default();
        add(&mut none, || None);
        assert!(none.tags.is_empty());
    }

    #[test]
    fn it_is_on_until_the_config_or_the_environment_says_no() {
        let off = TokevoConfig {
            repo_tag: Some(false),
            ..Default::default()
        };
        assert!(enabled(None, None));
        assert!(enabled(Some("typo"), Some(&TokevoConfig::default())));
        assert!(!enabled(None, Some(&off)));
        assert!(enabled(Some("on"), Some(&off)));
        assert!(!enabled(Some(" OFF "), None));
    }

    #[test]
    fn the_origin_is_read_from_the_working_directory() {
        let dir = tempfile::tempdir().unwrap();
        assert_eq!(origin(dir.path()), None);
        let git = |args: &[&str]| {
            assert!(Command::new("git")
                .args(args)
                .current_dir(dir.path())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .status()
                .unwrap()
                .success());
        };
        git(&["init"]);
        assert_eq!(origin(dir.path()), None);
        git(&[
            "remote",
            "add",
            "origin",
            "https://git.invalid/acme/web.git",
        ]);
        assert_eq!(
            origin(dir.path()).and_then(|r| tag_from_remote(&r)),
            Some("repo:acme/web".to_string())
        );
    }
}
