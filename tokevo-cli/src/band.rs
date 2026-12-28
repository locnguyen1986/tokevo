use std::sync::OnceLock;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Band {
    Prod,
    Dev,
    Stag,
}

pub const BAND_ENV_VAR: &str = "TOKEVO_BAND";

pub const COMMAND_ENV_VAR: &str = "TOKEVO_COMMAND_NAME";

const COMPILED_DEFAULT: &str = env!("TOKEVO_CLI_BAND_DEFAULT");

impl Band {
    #[cfg(test)]
    pub const ALL: [Band; 3] = [Band::Prod, Band::Dev, Band::Stag];

    pub fn token(self) -> &'static str {
        match self {
            Band::Prod => "prod",
            Band::Dev => "dev",
            Band::Stag => "stag",
        }
    }

    pub fn from_token(token: &str) -> Option<Band> {
        match token.trim().to_ascii_lowercase().as_str() {
            "prod" | "production" => Some(Band::Prod),
            "dev" | "development" => Some(Band::Dev),
            "stag" | "staging" | "stg" => Some(Band::Stag),
            _ => None,
        }
    }

    pub fn cli_name(self) -> &'static str {
        match self {
            Band::Prod => "tokevo",
            Band::Dev => "tokevo-dev",
            Band::Stag => "tokevo-stag",
        }
    }

    pub fn config_dir_name(self) -> &'static str {
        match self {
            Band::Prod => ".tokevo",
            Band::Dev => ".tokevo-dev",
            Band::Stag => ".tokevo-stag",
        }
    }

    pub fn api_url(self) -> &'static str {
        match self {
            Band::Prod => "http://localhost:8080",
            Band::Dev => "https://api-dev.example.com",
            Band::Stag => "https://api-stag.example.com",
        }
    }

    pub fn web_url(self) -> &'static str {
        match self {
            Band::Prod => "http://localhost:3001",
            Band::Dev => "https://dev.example.com",
            Band::Stag => "https://stag.example.com",
        }
    }

    pub fn for_url(url: &str) -> Option<Band> {
        let lower = url.to_ascii_lowercase();
        for band in [Band::Dev, Band::Stag] {
            let api = band.api_url().trim_start_matches("https://");
            let web = band.web_url().trim_start_matches("https://");
            if host_matches(&lower, api) || host_matches(&lower, web) {
                return Some(band);
            }
        }
        None
    }

    pub fn from_binary_name(name: &str) -> Option<Band> {
        let stem = name
            .rsplit(['/', '\\'])
            .next()
            .unwrap_or(name)
            .to_ascii_lowercase();
        let stem = stem.strip_suffix(".exe").unwrap_or(&stem);
        match stem {
            "tokevo-dev" => Some(Band::Dev),
            "tokevo-stag" => Some(Band::Stag),
            _ => None,
        }
    }
}

fn host_matches(url: &str, host: &str) -> bool {
    let mut search = 0;
    while let Some(pos) = url[search..].find(host) {
        let start = search + pos;
        let end = start + host.len();
        let before_ok = start == 0 || url[..start].ends_with("//") || url[..start].ends_with('@');
        let after_ok = end == url.len() || matches!(url.as_bytes()[end], b'/' | b':' | b'?' | b'#');
        if before_ok && after_ok {
            return true;
        }
        search = end;
    }
    false
}

pub fn resolve(env_override: Option<&str>, argv0: Option<&str>, compiled: &str) -> Band {
    if let Some(band) = env_override.and_then(Band::from_token) {
        return band;
    }
    if let Some(band) = argv0.and_then(Band::from_binary_name) {
        return band;
    }
    Band::from_token(compiled).unwrap_or(Band::Prod)
}

pub fn current() -> Band {
    static CURRENT: OnceLock<Band> = OnceLock::new();
    *CURRENT.get_or_init(|| {
        let env_override = std::env::var(BAND_ENV_VAR).ok();
        let argv0 = std::env::args().next();
        resolve(env_override.as_deref(), argv0.as_deref(), COMPILED_DEFAULT)
    })
}

fn command_name_from(env: Option<&str>, argv0: Option<&str>, band: Band) -> String {
    let stem = argv0.and_then(|path| std::path::Path::new(path).file_name()?.to_str());
    [env, stem]
        .into_iter()
        .flatten()
        .find_map(|name| crate::commands::alias::parse_name(name).ok())
        .unwrap_or_else(|| band.cli_name().to_string())
}

pub fn command_name() -> String {
    command_name_from(
        std::env::var(COMMAND_ENV_VAR).ok().as_deref(),
        std::env::args().next().as_deref(),
        current(),
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tokens_round_trip() {
        for band in Band::ALL {
            assert_eq!(Band::from_token(band.token()), Some(band));
        }
        assert_eq!(Band::from_token("staging"), Some(Band::Stag));
        assert_eq!(Band::from_token("PROD"), Some(Band::Prod));
        assert_eq!(Band::from_token(""), None);
        assert_eq!(Band::from_token("qa"), None);
    }

    #[test]
    fn prod_is_the_plain_local_stack_command() {
        assert_eq!(Band::Prod.cli_name(), "tokevo");
        assert_eq!(Band::Prod.config_dir_name(), ".tokevo");
        assert_eq!(Band::Prod.api_url(), "http://localhost:8080");
        assert_eq!(Band::Prod.web_url(), "http://localhost:3001");
    }

    #[test]
    fn binary_name_only_counts_when_suffixed() {
        assert_eq!(Band::from_binary_name("tokevo"), None);
        assert_eq!(Band::from_binary_name("/usr/local/bin/tokevo"), None);
        assert_eq!(Band::from_binary_name("tokevo-dev"), Some(Band::Dev));
        assert_eq!(
            Band::from_binary_name("C:\\Users\\me\\.tokevo-stag\\bin\\tokevo-stag.exe"),
            Some(Band::Stag)
        );
        assert_eq!(
            Band::from_binary_name("~/.local/bin/Tokevo-Stag"),
            Some(Band::Stag)
        );
        assert_eq!(Band::from_binary_name("tokevo-stag-linux-x64"), None);
        assert_eq!(Band::from_binary_name("cargo"), None);
    }

    #[test]
    fn help_uses_the_name_that_was_typed() {
        for (env, argv0, name) in [
            (None, Some("/home/me/.local/bin/acme"), "acme"),
            (Some("acme"), Some("C:\\bin\\tokevo.exe"), "acme"),
            (None, Some("tokevo-linux-x64"), "tokevo"),
            (None, Some("tokevo"), "tokevo"),
            (Some("a;b"), None, "tokevo"),
        ] {
            assert_eq!(command_name_from(env, argv0, Band::Prod), name);
        }
    }

    #[test]
    fn resolution_precedence() {
        assert_eq!(
            resolve(Some("stag"), Some("tokevo-dev"), "prod"),
            Band::Stag
        );
        assert_eq!(resolve(Some("qa"), Some("tokevo-dev"), ""), Band::Dev);
        assert_eq!(resolve(None, Some("tokevo-dev"), "stag"), Band::Dev);
        assert_eq!(resolve(None, Some("tokevo"), "stag"), Band::Stag);
        assert_eq!(resolve(None, Some("tokevo.exe"), ""), Band::Prod);
        assert_eq!(resolve(None, None, ""), Band::Prod);
    }

    #[test]
    fn urls_map_back_to_their_band() {
        assert_eq!(Band::for_url("https://gateway.example.com"), None);
        assert_eq!(
            Band::for_url("https://api-dev.example.com/v1"),
            Some(Band::Dev)
        );
        assert_eq!(Band::for_url("https://dev.example.com"), Some(Band::Dev));
        assert_eq!(
            Band::for_url("https://api-stag.example.com:443/"),
            Some(Band::Stag)
        );
        assert_eq!(Band::for_url("https://stag.example.com"), Some(Band::Stag));
        assert_eq!(Band::for_url("https://dev.example.com.evil.example"), None);
        assert_eq!(Band::for_url("https://notapi-dev.example.com"), None);
        assert_eq!(Band::for_url("http://localhost:8080"), None);
    }
}
