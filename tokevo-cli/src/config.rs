use std::path::PathBuf;

use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

use crate::platform::home_dir;

pub const CURRENT_CONFIG_VERSION: i64 = 5;

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct ClaudeModelMetadata {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub context_length: Option<i64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub supports_tools: Option<bool>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub validated_at: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub source: Option<String>,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct TokevoConfig {
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub config_version: Option<i64>,
    #[serde(default)]
    pub api_endpoint: String,
    #[serde(default)]
    pub api_key: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub key_id: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub key_expires_at: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub user_id: Option<String>,
    #[serde(default)]
    pub default_model: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub opus_model: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub sonnet_model: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub haiku_model: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub claude_subagent_model: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub claude_timeout_ms: Option<i64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub claude_disable_nonessential_traffic: Option<bool>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub claude_disable_experimental_betas: Option<bool>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub claude_prompt_cache_1h: Option<bool>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub omp_cache_retention_long: Option<bool>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub auto_compact_pct: Option<i64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub model_metadata: Option<Map<String, Value>>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub default_tags: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub repo_tag: Option<bool>,
    #[serde(default)]
    pub email: String,
    #[serde(default)]
    pub logging_enabled: bool,
    #[serde(default)]
    pub created_at: String,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl TokevoConfig {
    pub fn model_metadata_for(&self, model_id: &str) -> Option<ClaudeModelMetadata> {
        let value = self.model_metadata.as_ref()?.get(model_id)?;
        serde_json::from_value(value.clone()).ok()
    }

    pub fn set_model_metadata(&mut self, model_id: &str, metadata: &ClaudeModelMetadata) {
        let map = self.model_metadata.get_or_insert_with(Map::new);
        map.insert(
            model_id.to_string(),
            serde_json::to_value(metadata).unwrap_or(Value::Null),
        );
    }
}

pub struct MigrationResult {
    pub migrated: bool,
    pub changes: Vec<String>,
}

const DEPRECATED_ENDPOINTS: [(&str, &str); 3] = [
    ("http://localhost:3001", "http://localhost:8080"),
    ("https://dev.example.com", "https://api-dev.example.com"),
    ("https://stag.example.com", "https://api-stag.example.com"),
];

fn matches_deprecated_endpoint(endpoint: &str, old_url: &str) -> bool {
    let Some(rest) = endpoint.strip_prefix(old_url) else {
        return false;
    };
    rest.is_empty() || rest.starts_with('/') || rest.starts_with(':') || rest.starts_with('?')
}

pub fn config_dir() -> PathBuf {
    home_dir().join(crate::band::current().config_dir_name())
}

pub fn config_file() -> PathBuf {
    config_dir().join("config.json")
}

pub fn ensure_config_dir() -> Result<(), String> {
    let dir = config_dir();
    if !dir.exists() {
        std::fs::create_dir_all(&dir)
            .map_err(|err| format!("Could not create {}: {err}", dir.display()))?;
    }
    Ok(())
}

pub fn config_exists() -> bool {
    config_file().exists()
}

pub fn env_credentials_active() -> bool {
    env_trimmed("TOKEVO_API_KEY").is_some() && env_trimmed("TOKEVO_BASE_URL").is_some()
}

fn env_trimmed(name: &str) -> Option<String> {
    std::env::var(name)
        .ok()
        .map(|value| value.trim().to_string())
        .filter(|value| !value.is_empty())
}

pub fn now_iso() -> String {
    chrono::Utc::now()
        .format("%Y-%m-%dT%H:%M:%S%.3fZ")
        .to_string()
}

pub fn load_tokevo_config() -> Result<TokevoConfig, String> {
    let env_key = env_trimmed("TOKEVO_API_KEY");
    let env_base = env_trimmed("TOKEVO_BASE_URL");
    if let (Some(key), Some(base)) = (&env_key, &env_base) {
        return Ok(TokevoConfig {
            config_version: Some(CURRENT_CONFIG_VERSION),
            api_endpoint: base.clone(),
            api_key: key.clone(),
            default_model: env_trimmed("TOKEVO_DEFAULT_MODEL").unwrap_or_default(),
            email: env_trimmed("TOKEVO_USER_EMAIL").unwrap_or_default(),
            logging_enabled: false,
            created_at: now_iso(),
            ..Default::default()
        });
    }

    let path = config_file();
    if !path.exists() {
        return Err("Not authenticated. Run 'tokevo auth' first.".to_string());
    }
    let began = std::time::Instant::now();
    let raw = std::fs::read_to_string(&path)
        .map_err(|err| format!("Could not read {}: {err}", path.display()))?;
    crate::launch::timing::record("config file read", began);
    let mut config: TokevoConfig = serde_json::from_str(&raw)
        .map_err(|_| "Invalid configuration. Run 'tokevo auth' to re-authenticate.".to_string())?;
    if env_key.as_ref().is_some_and(|key| key != &config.api_key)
        || env_base
            .as_ref()
            .is_some_and(|base| base != &config.api_endpoint)
    {
        config.user_id = None;
    }
    if let Some(key) = env_key {
        config.api_key = key;
    }
    if let Some(base) = env_base {
        config.api_endpoint = base;
    }
    if config.api_endpoint.is_empty() || config.api_key.is_empty() {
        return Err("Invalid configuration. Run 'tokevo auth' to re-authenticate.".to_string());
    }
    Ok(config)
}

pub fn load_saved_tokevo_config() -> Result<TokevoConfig, String> {
    load_saved_tokevo_config_for_band(crate::band::current())
}

pub fn load_saved_tokevo_config_for_band(band: crate::band::Band) -> Result<TokevoConfig, String> {
    let path = home_dir().join(band.config_dir_name()).join("config.json");
    if !path.exists() {
        return Err("Not authenticated. Run 'tokevo auth' first.".to_string());
    }
    let began = std::time::Instant::now();
    let raw = std::fs::read_to_string(&path)
        .map_err(|err| format!("Could not read {}: {err}", path.display()))?;
    crate::launch::timing::record("config file read (saved)", began);
    serde_json::from_str(&raw)
        .map_err(|_| "Invalid configuration. Run 'tokevo auth' to re-authenticate.".to_string())
}

pub fn save_tokevo_config(config: &TokevoConfig) -> Result<(), String> {
    ensure_config_dir()?;
    let json = serde_json::to_string_pretty(config).expect("config serializes");
    let path = config_file();
    write_private_file(&path, json.as_bytes())
        .map_err(|err| format!("Could not write {}: {err}", path.display()))
}

pub fn write_private_file(path: &std::path::Path, contents: &[u8]) -> std::io::Result<()> {
    use std::io::Write;
    let parent = path
        .parent()
        .ok_or_else(|| std::io::Error::other("config has no parent directory"))?;
    let mut temporary = tempfile::NamedTempFile::new_in(parent)?;
    temporary.write_all(contents)?;
    temporary.as_file().sync_all()?;
    temporary.persist(path).map_err(|e| e.error)?;
    if let Ok(dir) = std::fs::File::open(parent) {
        let _ = dir.sync_all();
    }
    Ok(())
}

pub struct SaveFullConfigParams {
    pub api_endpoint: String,
    pub api_key: String,
    pub key_id: Option<String>,
    pub key_expires_at: Option<String>,
    pub user_id: Option<String>,
    pub model: String,
    pub email: String,
}

pub fn save_full_config(params: SaveFullConfigParams) -> Result<TokevoConfig, String> {
    let config = build_full_config(params);
    save_tokevo_config(&config)?;
    Ok(config)
}

pub fn build_full_config(params: SaveFullConfigParams) -> TokevoConfig {
    TokevoConfig {
        config_version: Some(CURRENT_CONFIG_VERSION),
        api_endpoint: params.api_endpoint,
        api_key: params.api_key,
        key_id: params.key_id,
        key_expires_at: params.key_expires_at,
        user_id: params.user_id,
        default_model: params.model.clone(),
        opus_model: Some(params.model.clone()),
        sonnet_model: Some(params.model.clone()),
        haiku_model: Some(params.model.clone()),
        claude_subagent_model: Some(params.model),
        claude_timeout_ms: Some(3_000_000),
        claude_disable_nonessential_traffic: Some(false),
        claude_disable_experimental_betas: Some(false),
        claude_prompt_cache_1h: None,
        omp_cache_retention_long: None,
        auto_compact_pct: Some(80),
        model_metadata: None,
        default_tags: Vec::new(),
        repo_tag: None,
        email: params.email,
        logging_enabled: true,
        created_at: now_iso(),
        extra: Map::new(),
    }
}

pub fn migrate_config() -> MigrationResult {
    if !config_exists() {
        return MigrationResult {
            migrated: false,
            changes: Vec::new(),
        };
    }

    let Ok(config) = load_saved_tokevo_config() else {
        return MigrationResult {
            migrated: false,
            changes: Vec::new(),
        };
    };

    let mut changes: Vec<String> = Vec::new();
    let mut updated = config.clone();

    for (old_url, new_url) in DEPRECATED_ENDPOINTS {
        if matches_deprecated_endpoint(&config.api_endpoint, old_url) {
            updated.api_endpoint = new_url.to_string();
            changes.push(format!("api_endpoint: {old_url} -> {new_url}"));
            break;
        }
    }

    match config.config_version {
        None => {
            updated.config_version = Some(CURRENT_CONFIG_VERSION);
            changes.push(format!("config_version: added (v{CURRENT_CONFIG_VERSION})"));
        }
        Some(version) if version < CURRENT_CONFIG_VERSION => {
            updated.config_version = Some(CURRENT_CONFIG_VERSION);
            changes.push(format!(
                "config_version: {version} -> {CURRENT_CONFIG_VERSION}"
            ));
        }
        Some(_) => {}
    }

    if updated.claude_subagent_model.is_none() {
        if let Some(sonnet) = updated
            .sonnet_model
            .clone()
            .filter(|value| !value.is_empty())
        {
            updated.claude_subagent_model = Some(sonnet);
            changes.push("claude_subagent_model: added (mirrors sonnet_model)".to_string());
        }
    }

    if updated.claude_timeout_ms.is_none() {
        updated.claude_timeout_ms = Some(3_000_000);
        changes.push("claude_timeout_ms: added (3000000)".to_string());
    }

    if updated.claude_disable_nonessential_traffic.is_none() {
        updated.claude_disable_nonessential_traffic = Some(false);
        changes.push("claude_disable_nonessential_traffic: added (false)".to_string());
    }

    if updated.claude_disable_experimental_betas.is_none() {
        updated.claude_disable_experimental_betas = Some(false);
        changes.push("claude_disable_experimental_betas: added (false)".to_string());
    }

    if updated.auto_compact_pct.is_none() {
        updated.auto_compact_pct = Some(80);
        changes.push("auto_compact_pct: added (80)".to_string());
    }

    if !changes.is_empty() {
        if let Err(err) = save_tokevo_config(&updated) {
            crate::ui::logger::log_warning(&format!("Could not persist config migration: {err}"));
            return MigrationResult {
                migrated: false,
                changes: Vec::new(),
            };
        }
        return MigrationResult {
            migrated: true,
            changes,
        };
    }

    MigrationResult {
        migrated: false,
        changes: Vec::new(),
    }
}

pub fn saved_config_for_update() -> Option<TokevoConfig> {
    load_saved_tokevo_config().ok()
}

pub fn update_saved(change: impl FnOnce(&mut TokevoConfig)) -> Result<(), String> {
    let _lock = crate::organizations::lock()?;
    let mut config = load_saved_tokevo_config()?;
    change(&mut config);
    save_tokevo_config(&config)
}

pub fn api_key_expiry_warning(
    config: &TokevoConfig,
    now: chrono::DateTime<chrono::Utc>,
) -> Option<String> {
    let expires_at = config.key_expires_at.as_deref()?;
    let expires = crate::fmt::parse_iso_date(expires_at)?;
    let ms_left = (expires - now).num_milliseconds();
    if ms_left <= 0 {
        return Some(
            "Your Tokevo API key has expired — run `tokevo auth` to sign in again.".to_string(),
        );
    }
    let days = (ms_left as f64 / 86_400_000.0).ceil() as i64;
    if days <= 7 {
        return Some(format!(
            "Your Tokevo API key expires in {days} day{} — run `tokevo auth` to renew it.",
            if days == 1 { "" } else { "s" }
        ));
    }
    None
}

#[cfg(test)]
pub mod tests {
    use super::*;
    use std::sync::{Mutex, MutexGuard};

    pub static ENV_LOCK: Mutex<()> = Mutex::new(());

    #[allow(dead_code)]
    pub struct HomeGuard {
        _lock: MutexGuard<'static, ()>,
        old_home: Option<std::ffi::OsString>,
        old_userprofile: Option<std::ffi::OsString>,
        pub dir: tempfile::TempDir,
    }

    pub fn isolated_home() -> HomeGuard {
        let lock = ENV_LOCK.lock().unwrap_or_else(|e| e.into_inner());
        let dir = tempfile::tempdir().unwrap();
        let old_home = std::env::var_os("HOME");
        let old_userprofile = std::env::var_os("USERPROFILE");
        std::env::set_var("HOME", dir.path());
        std::env::set_var("USERPROFILE", dir.path());
        assert_eq!(crate::platform::home_dir(), dir.path());
        for var in [
            "TOKEVO_API_KEY",
            "TOKEVO_BASE_URL",
            "TOKEVO_DEFAULT_MODEL",
            "TOKEVO_USER_EMAIL",
        ] {
            std::env::remove_var(var);
        }
        HomeGuard {
            _lock: lock,
            old_home,
            old_userprofile,
            dir,
        }
    }

    impl Drop for HomeGuard {
        fn drop(&mut self) {
            match &self.old_home {
                Some(home) => std::env::set_var("HOME", home),
                None => std::env::remove_var("HOME"),
            }
            match &self.old_userprofile {
                Some(profile) => std::env::set_var("USERPROFILE", profile),
                None => std::env::remove_var("USERPROFILE"),
            }
        }
    }

    fn write_config(json: &str) {
        ensure_config_dir().unwrap();
        std::fs::write(config_file(), json).unwrap();
    }

    #[test]
    fn env_bypass_skips_the_config_file_when_both_vars_are_set() {
        let _home = isolated_home();
        std::env::set_var("TOKEVO_API_KEY", "sk_env");
        std::env::set_var("TOKEVO_BASE_URL", "https://api.example.com");
        let config = load_tokevo_config().unwrap();
        assert_eq!(config.api_key, "sk_env");
        assert_eq!(config.api_endpoint, "https://api.example.com");
        assert_eq!(config.config_version, Some(CURRENT_CONFIG_VERSION));
        assert!(!config.logging_enabled);
        std::env::remove_var("TOKEVO_API_KEY");
        std::env::remove_var("TOKEVO_BASE_URL");
    }

    #[test]
    fn env_credentials_are_active_only_when_both_vars_are_set() {
        let _home = isolated_home();
        assert!(!env_credentials_active());
        std::env::set_var("TOKEVO_API_KEY", "sk_env");
        assert!(!env_credentials_active());
        std::env::set_var("TOKEVO_BASE_URL", "  ");
        assert!(!env_credentials_active());
        std::env::set_var("TOKEVO_BASE_URL", "http://localhost:48080");
        assert!(env_credentials_active());
        std::env::remove_var("TOKEVO_API_KEY");
        std::env::remove_var("TOKEVO_BASE_URL");
    }

    #[test]
    fn individual_env_vars_override_file_fields() {
        let _home = isolated_home();
        write_config(
            r#"{"api_endpoint":"https://api-dev.example.com","api_key":"sk_file","user_id":"123","default_model":"m","email":"a@b.c","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}"#,
        );
        std::env::set_var("TOKEVO_API_KEY", "sk_env_only");
        let config = load_tokevo_config().unwrap();
        assert_eq!(config.api_key, "sk_env_only");
        assert_eq!(config.user_id, None);
        assert_eq!(config.api_endpoint, "https://api-dev.example.com");
        std::env::remove_var("TOKEVO_API_KEY");

        std::env::set_var("TOKEVO_BASE_URL", "https://override.example.test");
        let config = load_tokevo_config().unwrap();
        assert_eq!(config.user_id, None);
        assert_eq!(config.api_key, "sk_file");
        std::env::remove_var("TOKEVO_BASE_URL");
        assert_eq!(
            load_tokevo_config().unwrap().user_id.as_deref(),
            Some("123")
        );

        std::env::set_var("TOKEVO_API_KEY", "sk_env_only");
        let saved = load_saved_tokevo_config().unwrap();
        assert_eq!(saved.api_key, "sk_file");
        std::env::remove_var("TOKEVO_API_KEY");
    }

    #[test]
    fn missing_config_errors_with_the_auth_hint() {
        let _home = isolated_home();
        let err = load_tokevo_config().unwrap_err();
        assert!(err.contains("Not authenticated"));
    }

    #[test]
    fn migration_rewrites_deprecated_endpoints_and_backfills_v5_defaults() {
        let _home = isolated_home();
        write_config(
            r#"{"api_endpoint":"https://dev.example.com","api_key":"sk","default_model":"m","sonnet_model":"sonnet-x","email":"a@b.c","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}"#,
        );
        let result = migrate_config();
        assert!(result.migrated);
        assert!(result.changes.contains(
            &"api_endpoint: https://dev.example.com -> https://api-dev.example.com".to_string()
        ));
        assert!(result
            .changes
            .contains(&"config_version: added (v5)".to_string()));
        assert!(result
            .changes
            .contains(&"claude_subagent_model: added (mirrors sonnet_model)".to_string()));
        assert!(result
            .changes
            .contains(&"claude_timeout_ms: added (3000000)".to_string()));
        assert!(result
            .changes
            .contains(&"claude_disable_nonessential_traffic: added (false)".to_string()));
        assert!(result
            .changes
            .contains(&"claude_disable_experimental_betas: added (false)".to_string()));
        assert!(result
            .changes
            .contains(&"auto_compact_pct: added (80)".to_string()));

        let migrated = load_saved_tokevo_config().unwrap();
        assert_eq!(migrated.api_endpoint, "https://api-dev.example.com");
        assert_eq!(migrated.config_version, Some(5));
        assert_eq!(migrated.claude_subagent_model.as_deref(), Some("sonnet-x"));
        assert_eq!(migrated.claude_timeout_ms, Some(3_000_000));
        assert_eq!(migrated.auto_compact_pct, Some(80));

        let second = migrate_config();
        assert!(!second.migrated);
        assert!(second.changes.is_empty());
    }

    #[test]
    fn migration_operates_on_the_saved_file_even_under_the_env_bypass() {
        let _home = isolated_home();
        write_config(
            r#"{"api_endpoint":"https://dev.example.com","api_key":"sk_saved","default_model":"m","email":"a@b.c","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}"#,
        );
        std::env::set_var("TOKEVO_API_KEY", "sk_env");
        std::env::set_var("TOKEVO_BASE_URL", "https://api.example.com");
        let result = migrate_config();
        std::env::remove_var("TOKEVO_API_KEY");
        std::env::remove_var("TOKEVO_BASE_URL");
        assert!(result.migrated);
        let migrated = load_saved_tokevo_config().unwrap();
        assert_eq!(migrated.api_key, "sk_saved");
        assert_eq!(migrated.api_endpoint, "https://api-dev.example.com");
    }

    #[test]
    fn migration_self_heals_a_leaked_web_url_but_never_a_correct_endpoint() {
        let _home = isolated_home();
        write_config(
            r#"{"config_version":5,"api_endpoint":"https://dev.example.com","api_key":"sk","default_model":"m","claude_subagent_model":"m","claude_timeout_ms":3000000,"claude_disable_nonessential_traffic":true,"claude_disable_experimental_betas":true,"auto_compact_pct":80,"email":"a@b.c","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}"#,
        );
        let result = migrate_config();
        assert!(result.migrated);
        assert_eq!(
            result.changes,
            vec![
                "api_endpoint: https://dev.example.com -> https://api-dev.example.com".to_string()
            ]
        );

        let noop = migrate_config();
        assert!(!noop.migrated);
    }

    #[test]
    fn unknown_keys_survive_a_load_save_cycle() {
        let _home = isolated_home();
        write_config(
            r#"{"config_version":5,"api_endpoint":"https://api-dev.example.com","api_key":"sk","default_model":"m","claude_subagent_model":"m","claude_timeout_ms":1,"claude_disable_nonessential_traffic":true,"claude_disable_experimental_betas":true,"auto_compact_pct":80,"email":"a@b.c","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z","future_field":{"nested":true}}"#,
        );
        let config = load_saved_tokevo_config().unwrap();
        save_tokevo_config(&config).unwrap();
        let raw = std::fs::read_to_string(config_file()).unwrap();
        let value: Value = serde_json::from_str(&raw).unwrap();
        assert_eq!(value["future_field"]["nested"], Value::Bool(true));
    }

    #[test]
    fn update_target_is_the_saved_file_even_under_the_env_bypass() {
        let _home = isolated_home();
        write_config(
            r#"{"config_version":5,"api_endpoint":"https://api-dev.example.com","api_key":"sk_saved","key_id":"key_real","default_model":"saved/model","email":"real@example.com","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}"#,
        );
        std::env::set_var("TOKEVO_API_KEY", "sk_env");
        std::env::set_var("TOKEVO_BASE_URL", "https://api.example.com");

        let env_view = load_tokevo_config().unwrap();
        assert_eq!(env_view.api_key, "sk_env");
        assert!(env_view.key_id.is_none());

        let target = saved_config_for_update().unwrap();
        std::env::remove_var("TOKEVO_API_KEY");
        std::env::remove_var("TOKEVO_BASE_URL");
        assert_eq!(target.api_key, "sk_saved");
        assert_eq!(target.key_id.as_deref(), Some("key_real"));
        assert_eq!(target.default_model, "saved/model");
        assert_eq!(target.email, "real@example.com");
    }

    #[test]
    fn a_saved_change_waits_for_no_one_holding_the_credentials_lock() {
        let _home = isolated_home();
        save_tokevo_config(&TokevoConfig {
            api_endpoint: "https://api.example.com".into(),
            api_key: "sk_saved".into(),
            ..Default::default()
        })
        .unwrap();
        let set = |model: &str| update_saved(|config| config.default_model = model.into());
        let held = crate::organizations::lock().unwrap();
        assert!(set("m/one").is_err());
        drop(held);
        set("m/two").unwrap();
        let saved = load_saved_tokevo_config().unwrap();
        assert_eq!(saved.default_model, "m/two");
        assert_eq!(saved.api_key, "sk_saved");
    }

    #[test]
    fn no_saved_file_means_nothing_to_merge_into() {
        let _home = isolated_home();
        std::env::set_var("TOKEVO_API_KEY", "sk_env");
        std::env::set_var("TOKEVO_BASE_URL", "https://api.example.com");
        let target = saved_config_for_update();
        std::env::remove_var("TOKEVO_API_KEY");
        std::env::remove_var("TOKEVO_BASE_URL");
        assert!(target.is_none());
    }

    #[test]
    fn save_surfaces_write_failures_instead_of_dropping_them() {
        let _home = isolated_home();
        ensure_config_dir().unwrap();
        std::fs::create_dir_all(config_file()).unwrap();

        let config = TokevoConfig {
            api_endpoint: "https://api-dev.example.com".to_string(),
            api_key: "sk".to_string(),
            default_model: "m".to_string(),
            email: "a@b.c".to_string(),
            created_at: now_iso(),
            ..Default::default()
        };
        let err = save_tokevo_config(&config).unwrap_err();
        assert!(err.contains("Could not write"), "unexpected error: {err}");

        assert!(save_full_config(SaveFullConfigParams {
            api_endpoint: "https://api-dev.example.com".to_string(),
            api_key: "sk".to_string(),
            key_id: None,
            key_expires_at: None,
            user_id: None,
            model: "m".to_string(),
            email: "a@b.c".to_string(),
        })
        .is_err());
    }

    #[test]
    fn default_tags_round_trip_and_stay_out_of_the_file_when_empty() {
        let empty = serde_json::to_value(TokevoConfig::default()).unwrap();
        assert!(empty.get("default_tags").is_none());
        let tagged: TokevoConfig =
            serde_json::from_str(r#"{"api_endpoint":"e","api_key":"k","default_tags":["exp-42"]}"#)
                .unwrap();
        assert_eq!(tagged.default_tags, vec!["exp-42".to_string()]);
        assert!(tagged.extra.is_empty());
        assert_eq!(
            serde_json::to_value(&tagged).unwrap()["default_tags"],
            serde_json::json!(["exp-42"])
        );
    }

    #[cfg(unix)]
    #[test]
    fn config_file_is_written_with_mode_0600() {
        use std::os::unix::fs::PermissionsExt;
        let _home = isolated_home();
        save_full_config(SaveFullConfigParams {
            api_endpoint: "https://api-dev.example.com".to_string(),
            api_key: "sk".to_string(),
            key_id: None,
            key_expires_at: None,
            user_id: None,
            model: "m".to_string(),
            email: "a@b.c".to_string(),
        })
        .unwrap();
        let mode = std::fs::metadata(config_file())
            .unwrap()
            .permissions()
            .mode();
        assert_eq!(mode & 0o777, 0o600);
    }

    #[cfg(unix)]
    #[test]
    fn a_leftover_temp_file_cannot_loosen_the_config_mode() {
        use std::os::unix::fs::PermissionsExt;
        let _home = isolated_home();
        ensure_config_dir().unwrap();

        let tmp = config_file().with_extension("json.tmp");
        std::fs::write(&tmp, b"{}").unwrap();
        std::fs::set_permissions(&tmp, std::fs::Permissions::from_mode(0o644)).unwrap();
        assert_eq!(
            std::fs::metadata(&tmp).unwrap().permissions().mode() & 0o777,
            0o644
        );

        save_full_config(SaveFullConfigParams {
            api_endpoint: "https://api-dev.example.com".to_string(),
            api_key: "sk".to_string(),
            key_id: None,
            key_expires_at: None,
            user_id: None,
            model: "m".to_string(),
            email: "a@b.c".to_string(),
        })
        .unwrap();

        let mode = std::fs::metadata(config_file())
            .unwrap()
            .permissions()
            .mode();
        assert_eq!(
            mode & 0o777,
            0o600,
            "the live config must be 0600 even when it came from a reused temp file"
        );
    }

    #[test]
    fn only_the_deprecated_host_itself_is_rewritten() {
        assert!(matches_deprecated_endpoint(
            "https://dev.example.com",
            "https://dev.example.com"
        ));
        assert!(matches_deprecated_endpoint(
            "https://dev.example.com/v1",
            "https://dev.example.com"
        ));
        assert!(matches_deprecated_endpoint(
            "https://dev.example.com:8080",
            "https://dev.example.com"
        ));
        assert!(matches_deprecated_endpoint(
            "https://dev.example.com?x=1",
            "https://dev.example.com"
        ));

        assert!(!matches_deprecated_endpoint(
            "https://dev.example.com.evil.example",
            "https://dev.example.com"
        ));
        assert!(!matches_deprecated_endpoint(
            "https://api-dev.example.com",
            "https://dev.example.com"
        ));

        let _home = isolated_home();
        write_config(
            r#"{"config_version":5,"api_endpoint":"https://dev.example.com.evil.example","api_key":"sk","default_model":"m","claude_subagent_model":"m","claude_timeout_ms":3000000,"claude_disable_nonessential_traffic":true,"claude_disable_experimental_betas":true,"auto_compact_pct":80,"email":"a@b.c","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}"#,
        );
        let result = migrate_config();
        assert!(
            !result.migrated,
            "a host that only looks like dev.example.com must be left alone, got {:?}",
            result.changes
        );
        assert_eq!(
            load_saved_tokevo_config().unwrap().api_endpoint,
            "https://dev.example.com.evil.example"
        );

        write_config(
            r#"{"config_version":5,"api_endpoint":"https://dev.example.com","api_key":"sk","default_model":"m","claude_subagent_model":"m","claude_timeout_ms":3000000,"claude_disable_nonessential_traffic":true,"claude_disable_experimental_betas":true,"auto_compact_pct":80,"email":"a@b.c","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}"#,
        );
        let result = migrate_config();
        assert!(result.migrated);
        assert_eq!(
            load_saved_tokevo_config().unwrap().api_endpoint,
            "https://api-dev.example.com"
        );
    }

    #[test]
    fn expiry_warning_matches_the_ts_thresholds() {
        let base = TokevoConfig {
            api_endpoint: "https://api-dev.example.com".to_string(),
            api_key: "sk_live_x".to_string(),
            default_model: "m".to_string(),
            email: "dev@tokevo.local".to_string(),
            created_at: "2026-01-01T00:00:00Z".to_string(),
            ..Default::default()
        };
        let now = crate::fmt::parse_iso_date("2026-08-20T00:00:00Z").unwrap();

        assert!(api_key_expiry_warning(&base, now).is_none());
        let mut plenty = base.clone();
        plenty.key_expires_at = Some("2026-12-01T00:00:00Z".to_string());
        assert!(api_key_expiry_warning(&plenty, now).is_none());
        let mut invalid = base.clone();
        invalid.key_expires_at = Some("not-a-date".to_string());
        assert!(api_key_expiry_warning(&invalid, now).is_none());

        let mut four_days = base.clone();
        four_days.key_expires_at = Some("2026-08-23T12:00:00Z".to_string());
        assert!(api_key_expiry_warning(&four_days, now)
            .unwrap()
            .contains("expires in 4 days"));
        let mut one_day = base.clone();
        one_day.key_expires_at = Some("2026-08-20T06:00:00Z".to_string());
        assert!(api_key_expiry_warning(&one_day, now)
            .unwrap()
            .contains("expires in 1 day"));
        let mut expired = base;
        expired.key_expires_at = Some("2026-08-19T00:00:00Z".to_string());
        assert!(api_key_expiry_warning(&expired, now)
            .unwrap()
            .contains("has expired"));
    }
}
