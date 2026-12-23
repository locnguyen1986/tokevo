// Pi configuration merging and OpenCode process-local configuration.
// Codex per-invocation configuration lives in codex.rs.

use std::path::{Path, PathBuf};

use indexmap::IndexMap;
use jsonc_parser::cst::CstInputValue;
use serde_json::{json, Map, Value};

use super::{config_files, telemetry};
use crate::claude::runtime::build_otel_exporter_env;
use crate::config::TokevoConfig;
use crate::platform::home_dir;

pub fn normalize_api_endpoint(api_endpoint: &str) -> String {
    api_endpoint.trim_end_matches('/').to_string()
}

pub const PI_HOME_UNSET_ENV: [&str; 3] = ["PI_API_KEY", "OPENAI_API_KEY", "OPENAI_BASE_URL"];

// Exporter configuration for clients that share Claude Code's OTLP shape
// (http/json, logs + metrics): Pi and Copilot. OpenCode and OMP take the
// generic block from telemetry::exporter_env instead.
pub fn build_client_otel_env(config: &TokevoConfig, client: &str) -> IndexMap<String, String> {
    let Some(user_id) = config.user_id.as_deref().filter(|id| !id.trim().is_empty()) else {
        return IndexMap::new();
    };
    build_otel_exporter_env(
        &config.api_endpoint,
        user_id,
        &telemetry::otlp_headers(&config.api_key, client),
    )
}

/// The OpenCode exporter block: OpenCode's `experimental.openTelemetry` emits
/// spans only, over http/protobuf, so that is the one exporter switched on.
pub fn build_opencode_otel_env(config: &TokevoConfig) -> IndexMap<String, String> {
    telemetry::exporter_env(
        config,
        "opencode",
        "http/protobuf",
        telemetry::Signals {
            logs: false,
            metrics: false,
            traces: true,
        },
    )
}

// ── Pi config (models.json + settings.json under ~/.pi/agent) ───────

pub fn get_pi_home_dir() -> PathBuf {
    home_dir().join(".pi").join("agent")
}

pub fn ensure_pi_home_dir() -> std::io::Result<PathBuf> {
    let dir = get_pi_home_dir();
    std::fs::create_dir_all(&dir)?;
    Ok(dir)
}

/// Merge the tokevo provider entry into ~/.pi/agent/models.json without
/// clobbering other providers or the person's comments.
///
/// Pi's models.json schema: `reasoning` is a boolean flag (does the model emit
/// reasoning/thinking?), NOT an effort string. `apiKey` is the *name* of the
/// env var Pi reads at runtime — NOT a "$VAR" literal (a "$" prefix makes Pi
/// send the literal string as the bearer token → 401).
pub fn write_pi_models_json(pi_home: &Path, base_url: &str, model: &str) -> Result<(), String> {
    let file = pi_home.join("models.json");
    let mut model_entry = Map::new();
    model_entry.insert("id".to_string(), Value::String(model.to_string()));
    if model.contains("reasoning") || model.contains("r1") {
        model_entry.insert("reasoning".to_string(), Value::Bool(true));
    }
    let mut headers = Map::new();
    telemetry::set_json_headers(&mut headers, "pi");
    let tokevo_entry = json!({
        "baseUrl": base_url,
        "api": "openai-responses",
        "apiKey": "TOKEVO_API_KEY",
        "headers": Value::Object(headers),
        "models": [Value::Object(model_entry)],
    });
    let content = config_files::edited_object(&file, |root| {
        let providers = match root.get("providers") {
            Some(property) => property
                .object_value()
                .ok_or("\"providers\" must be an object")?,
            None => root
                .append("providers", CstInputValue::Object(Vec::new()))
                .object_value()
                .ok_or("\"providers\" must be an object")?,
        };
        config_files::set_property(&providers, "tokevo", &tokevo_entry);
        Ok(())
    })?;
    write_if_changed(&file, content)
}

pub fn write_pi_settings_json(
    pi_home: &Path,
    default_provider: &str,
    default_model: &str,
) -> Result<(), String> {
    let file = pi_home.join("settings.json");
    let content = config_files::edited_object(&file, |root| {
        config_files::set_property(root, "defaultProvider", &json!(default_provider));
        config_files::set_property(root, "defaultModel", &json!(default_model));
        Ok(())
    })?;
    write_if_changed(&file, content)
}

/// Pi's files are replaced atomically, through a symlink to the file it names.
/// An identical file is left alone so Pi's watcher is not woken for nothing. Pi resolves
/// `$VAR` header templates but throws when the variable is unset, so a native
/// start would fail on an env reference; models.json keeps the literal launch
/// id and still changes every launch, while settings.json is now stable.
fn write_if_changed(file: &Path, content: String) -> Result<(), String> {
    if std::fs::read(file).is_ok_and(|old| old == content.as_bytes()) {
        return Ok(());
    }
    let target = std::fs::canonicalize(file).unwrap_or_else(|_| file.to_path_buf());
    config_files::write_private(&target, content.as_bytes())
        .map_err(|err| format!("Cannot write {}: {err}", target.display()))
}

// ── OpenCode process-local configuration ──────────────────────────

pub fn build_opencode_config(api_endpoint: &str, model: &str) -> Value {
    // opencode provider schema: API key + base URL live under `options`, and
    // string values interpolate env vars via {env:VAR}. Use the
    // openai-compatible SDK (/v1/chat/completions) since that's what
    // Tokevo's /v1 serves. The image modality is declared so opencode lets
    // the user attach images; models that can't take images degrade
    // server-side via the chat image-vision fallback.
    let base_url = format!("{}/v1", normalize_api_endpoint(api_endpoint));
    let mut headers = Map::new();
    telemetry::set_json_headers(&mut headers, "opencode");
    json!({
        "$schema": "https://opencode.ai/config.json",
        // OpenCode's OTel support is behind this flag; the exporter itself is
        // configured through the OTEL_* environment the launcher sets.
        "experimental": {"openTelemetry": true},
        "provider": {
            "tokevo": {
                "npm": "@ai-sdk/openai-compatible",
                "name": "Tokevo",
                "options": {
                    "baseURL": base_url,
                    "apiKey": "{env:TOKEVO_API_KEY}",
                    "headers": Value::Object(headers),
                },
                "models": {
                    model: {
                        "name": model,
                        "modalities": { "input": ["text", "image"], "output": ["text"] },
                    },
                },
            },
        },
        "model": format!("tokevo/{model}"),
        "small_model": format!("tokevo/{model}"),
    })
}

/// Inline configuration has higher precedence than project JSON/JSONC. Preserve
/// unrelated inline settings as well, and refuse malformed input before launch.
pub fn merge_opencode_launch_config(
    inline: Option<&str>,
    endpoint: &str,
    model: &str,
) -> Result<Value, String> {
    if model.trim().is_empty() {
        return Err("Select an OpenCode model with --model or configure a default model".into());
    }
    let mut existing = match inline.filter(|s| !s.trim().is_empty()) {
        Some(raw) => {
            jsonc_parser::parse_to_serde_value::<Value>(raw, &config_files::jsonc_options())
                .map_err(|_| "OPENCODE_CONFIG_CONTENT must be valid JSON or JSONC".to_string())?
        }
        None => json!({}),
    };
    if !existing.is_object() {
        return Err("OPENCODE_CONFIG_CONTENT must be an object".into());
    }
    fn merge(target: &mut Value, patch: Value) {
        if let (Some(target), Value::Object(patch)) = (target.as_object_mut(), &patch) {
            for (key, value) in patch {
                merge(
                    target.entry(key.clone()).or_insert(Value::Null),
                    value.clone(),
                );
            }
        } else {
            *target = patch;
        }
    }
    merge(&mut existing, build_opencode_config(endpoint, model));
    config_files::set_client_header(
        &mut existing["provider"]["tokevo"]["options"],
        "headers",
        "opencode",
    )?;
    Ok(existing)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn opencode_runtime_overlay_preserves_plugins_and_routes_small_model() {
        let config = merge_opencode_launch_config(Some(r#"{"plugin":["local-plugin"],"permission":{"bash":"ask"},"provider":{"other":{"name":"Other"}}}"#), "https://api.example.test/", "org/model").unwrap();
        assert_eq!(config["plugin"][0], "local-plugin");
        assert_eq!(config["permission"]["bash"], "ask");
        assert_eq!(config["provider"]["other"]["name"], "Other");
        assert_eq!(config["small_model"], "tokevo/org/model");
        assert_eq!(
            config["provider"]["tokevo"]["options"]["apiKey"],
            "{env:TOKEVO_API_KEY}"
        );
        assert!(merge_opencode_launch_config(Some("{broken"), "x", "m").is_err());
        assert!(merge_opencode_launch_config(Some("[]"), "x", "m").is_err());
    }

    #[test]
    fn opencode_inline_jsonc_preserves_strings_and_accepts_trailing_commas() {
        let config = merge_opencode_launch_config(
            Some(
                r#"{
                // Preserve URLs and comment markers inside strings.
                "mcp": {"remote": {"url": "https://example.test/a//b",},},
                "instructions": ["literal /* text */ and \"quotes\"",],
                /* block comment */ "permission": {"bash": "ask",},
            }"#,
            ),
            "https://api.example.test",
            "org/model",
        )
        .unwrap();
        assert_eq!(config["mcp"]["remote"]["url"], "https://example.test/a//b");
        assert_eq!(
            config["instructions"][0],
            "literal /* text */ and \"quotes\""
        );
        assert_eq!(config["permission"]["bash"], "ask");
        assert_eq!(config["model"], "tokevo/org/model");
    }

    #[test]
    fn opencode_inline_rejects_json5_and_invalid_model_without_echoing_config() {
        for raw in [
            "{unquoted: true}",
            "{'single': true}",
            "{\"a\":1 \"b\":2}",
            "{\"a\":0xff}",
            "{\"a\":+1}",
            "null",
            "// comment only",
            "{\"secret\":\"private-value\", broken}",
        ] {
            let error = merge_opencode_launch_config(Some(raw), "x", "m").unwrap_err();
            assert!(!error.contains("private-value"));
        }
        assert!(merge_opencode_launch_config(None, "x", "  ").is_err());
    }

    #[test]
    fn pi_config_writes_are_merge_preserving() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(
            dir.path().join("models.json"),
            r#"{"providers":{"other":{"baseUrl":"https://x/"}},"custom":true}"#,
        )
        .unwrap();
        write_pi_models_json(dir.path(), "https://gateway.example.com/v1/", "some/model").unwrap();
        let models: Value =
            serde_json::from_str(&std::fs::read_to_string(dir.path().join("models.json")).unwrap())
                .unwrap();
        assert_eq!(models["custom"], Value::Bool(true));
        assert_eq!(models["providers"]["other"]["baseUrl"], "https://x/");
        assert_eq!(models["providers"]["tokevo"]["api"], "openai-responses");
        assert_eq!(models["providers"]["tokevo"]["apiKey"], "TOKEVO_API_KEY");
        assert_eq!(
            models["providers"]["tokevo"]["models"][0]["id"],
            "some/model"
        );
        assert!(models["providers"]["tokevo"]["models"][0]
            .get("reasoning")
            .is_none());

        write_pi_models_json(
            dir.path(),
            "https://gateway.example.com/v1/",
            "vendor/r1-model",
        )
        .unwrap();
        let models: Value =
            serde_json::from_str(&std::fs::read_to_string(dir.path().join("models.json")).unwrap())
                .unwrap();
        assert_eq!(
            models["providers"]["tokevo"]["models"][0]["reasoning"],
            Value::Bool(true)
        );

        std::fs::write(dir.path().join("settings.json"), r#"{"theme":"dark"}"#).unwrap();
        write_pi_settings_json(dir.path(), "tokevo", "some/model").unwrap();
        let settings: Value = serde_json::from_str(
            &std::fs::read_to_string(dir.path().join("settings.json")).unwrap(),
        )
        .unwrap();
        assert_eq!(settings["theme"], "dark");
        assert_eq!(settings["defaultProvider"], "tokevo");
        assert_eq!(settings["defaultModel"], "some/model");

        // The same selection again leaves settings.json untouched.
        let path = dir.path().join("settings.json");
        let old = std::time::UNIX_EPOCH + std::time::Duration::from_secs(1_000_000_000);
        std::fs::File::options()
            .write(true)
            .open(&path)
            .unwrap()
            .set_modified(old)
            .unwrap();
        write_pi_settings_json(dir.path(), "tokevo", "some/model").unwrap();
        assert_eq!(std::fs::metadata(&path).unwrap().modified().unwrap(), old);
    }

    #[test]
    fn pi_files_with_comments_keep_everything_and_broken_ones_are_refused() {
        let dir = tempfile::tempdir().unwrap();
        let read = |name: &str| std::fs::read_to_string(dir.path().join(name)).unwrap();
        let write = |name: &str, text: &str| std::fs::write(dir.path().join(name), text).unwrap();
        write(
            "models.json",
            "{\n  // my own provider\n  \"providers\": {\n    \"mine\": { \"baseUrl\": \"https://x/\" },\n  },\n}\n",
        );
        write("settings.json", "{\n  \"theme\": \"dark\", // night\n}\n");
        write_pi_models_json(dir.path(), "https://g/v1/", "m/x").unwrap();
        write_pi_settings_json(dir.path(), "tokevo", "m/x").unwrap();
        let models = read("models.json");
        assert!(models.contains("// my own provider"), "{models}");
        assert!(models.contains("\"mine\""), "{models}");
        assert!(models.contains("\"tokevo\""), "{models}");
        let settings = read("settings.json");
        assert!(
            settings.contains("\"theme\": \"dark\", // night"),
            "{settings}"
        );
        assert!(settings.contains("\"defaultModel\": \"m/x\""), "{settings}");

        for broken in ["{\"providers\": ", "{\"providers\": []}"] {
            write("models.json", broken);
            let err = write_pi_models_json(dir.path(), "https://g/v1/", "m/x").unwrap_err();
            assert!(err.contains("models.json"), "{err}");
            assert_eq!(read("models.json"), broken);
        }
        write("settings.json", "{oops");
        assert!(write_pi_settings_json(dir.path(), "tokevo", "m/x").is_err());
        assert_eq!(read("settings.json"), "{oops");
    }

    #[test]
    fn opencode_config_uses_the_openai_compatible_provider() {
        let config = build_opencode_config("https://gateway.example.com/", "some/model");
        assert_eq!(
            config["provider"]["tokevo"]["npm"],
            "@ai-sdk/openai-compatible"
        );
        assert_eq!(
            config["provider"]["tokevo"]["options"]["baseURL"],
            "https://gateway.example.com/v1"
        );
        assert_eq!(
            config["provider"]["tokevo"]["options"]["apiKey"],
            "{env:TOKEVO_API_KEY}"
        );
        assert_eq!(
            config["provider"]["tokevo"]["models"]["some/model"]["modalities"]["input"],
            json!(["text", "image"])
        );
        assert_eq!(config["model"], "tokevo/some/model");
        assert_eq!(config["experimental"]["openTelemetry"], true);
        assert_eq!(
            config["provider"]["tokevo"]["options"]["headers"]["X-Tokevo-Launch-Id"],
            telemetry::launch_id()
        );
    }

    #[test]
    fn opencode_overlay_keeps_other_experimental_flags_and_exports_traces_only() {
        let config = merge_opencode_launch_config(
            Some(r#"{"experimental":{"other":true,"openTelemetry":false}}"#),
            "https://api.example.test",
            "m",
        )
        .unwrap();
        assert_eq!(config["experimental"]["other"], true);
        assert_eq!(config["experimental"]["openTelemetry"], true);
        let identified = TokevoConfig {
            api_endpoint: "https://api.example.test".into(),
            api_key: "k".into(),
            user_id: Some("7".into()),
            ..Default::default()
        };
        let env = build_opencode_otel_env(&identified);
        assert_eq!(env["OTEL_TRACES_EXPORTER"], "otlp");
        assert_eq!(env["OTEL_LOGS_EXPORTER"], "none");
        assert_eq!(env["OTEL_METRICS_EXPORTER"], "none");
        assert_eq!(env["OTEL_EXPORTER_OTLP_PROTOCOL"], "http/protobuf");
        assert!(build_opencode_otel_env(&TokevoConfig::default()).is_empty());
    }
}
