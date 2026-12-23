pub const RELEASES_URL_ENV: &str = "TOKEVO_RELEASES_URL";

pub const DEFAULT_RELEASES_URL: &str =
    "https://github.com/locnguyen1986/tokevo/releases/latest/download";

pub fn releases_url() -> String {
    let configured = std::env::var(RELEASES_URL_ENV).ok();
    resolve_releases_url(configured.as_deref())
}

fn resolve_releases_url(configured: Option<&str>) -> String {
    configured
        .map(str::trim)
        .filter(|value| !value.is_empty())
        .unwrap_or(DEFAULT_RELEASES_URL)
        .trim_end_matches('/')
        .to_string()
}

pub fn manifest_url(releases_url: &str) -> String {
    format!("{}/manifest.json", releases_url.trim_end_matches('/'))
}

pub fn asset_url(releases_url: &str, asset_name: &str) -> String {
    format!("{}/{asset_name}", releases_url.trim_end_matches('/'))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn defaults_to_the_latest_github_release() {
        assert_eq!(
            resolve_releases_url(None),
            "https://github.com/locnguyen1986/tokevo/releases/latest/download"
        );
        assert_eq!(resolve_releases_url(Some("  ")), DEFAULT_RELEASES_URL);
    }

    #[test]
    fn an_override_wins_and_loses_its_trailing_slash() {
        assert_eq!(
            resolve_releases_url(Some("http://127.0.0.1:49000/")),
            "http://127.0.0.1:49000"
        );
    }

    #[test]
    fn builds_manifest_and_asset_urls() {
        assert_eq!(
            manifest_url("https://mirror.example.com/cli/"),
            "https://mirror.example.com/cli/manifest.json"
        );
        assert_eq!(
            asset_url("https://mirror.example.com/cli", "tokevo-linux-x64"),
            "https://mirror.example.com/cli/tokevo-linux-x64"
        );
    }
}
