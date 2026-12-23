use super::telemetry::{self, LAUNCH_HEADER};
use crate::claude::runtime::{encode_uri_component, CLAUDE_OTEL_ENV_KEYS};
use crate::config::TokevoConfig;
use std::path::PathBuf;

pub fn config_home() -> PathBuf {
    std::env::var_os("CODEX_HOME")
        .filter(|v| !v.is_empty())
        .map(PathBuf::from)
        .unwrap_or_else(|| crate::platform::home_dir().join(".codex"))
}

fn quoted(value: &str) -> String {
    serde_json::to_string(value).expect("string serializes")
}

pub const REQUEST_MAX_RETRIES: u64 = 1;
pub const STREAM_MAX_RETRIES: u64 = 2;
pub const STREAM_IDLE_TIMEOUT_MS: u64 = 300_000;

pub const CONTENT_EXPORT_KEYS: [&str; 2] = ["log_agent_responses", "log_guardian_assessments"];

pub const MEMORY_MODEL_KEYS: [&str; 2] = ["extract_model", "consolidation_model"];

pub const TOOL_ENV_SECRETS: [&str; 2] = ["TOKEVO_API_KEY", "OTEL_EXPORTER_OTLP_HEADERS"];

pub fn provider_retry_settings() -> [(&'static str, u64); 3] {
    [
        ("request_max_retries", REQUEST_MAX_RETRIES),
        ("stream_max_retries", STREAM_MAX_RETRIES),
        ("stream_idle_timeout_ms", STREAM_IDLE_TIMEOUT_MS),
    ]
}

pub fn overrides(config: &TokevoConfig, model: &str, prompt_capture: bool) -> Vec<String> {
    let base = super::agents::normalize_api_endpoint(&config.api_endpoint);
    let retries: String = provider_retry_settings()
        .iter()
        .map(|(key, value)| format!("{key} = {value}, "))
        .collect();
    let mut headers = format!(
        "\"X-Client-Name\" = \"codex-cli\", \"{LAUNCH_HEADER}\" = {}",
        quoted(telemetry::launch_id())
    );
    for (name, value) in telemetry::attribution_headers() {
        headers.push_str(&format!(", \"{name}\" = {}", quoted(&value)));
    }
    let mut values = vec![
        "model_provider=\"tokevo\"".into(),
        format!(
            "model_providers.tokevo={{ name = \"Tokevo\", base_url = {}, env_key = \"TOKEVO_API_KEY\", wire_api = \"responses\", requires_openai_auth = false, supports_websockets = false, {retries}http_headers = {{ {headers} }} }}",
            quoted(&format!("{base}/v1")),
        ),
        "features.unbounded_connection_retries=false".into(),
        "otel.environment=\"tokevo\"".into(),
        format!("otel.log_user_prompt={prompt_capture}"),
    ];
    for key in CONTENT_EXPORT_KEYS {
        values.push(format!("otel.{key}=false"));
    }
    if !model.trim().is_empty() {
        values.insert(0, format!("model={}", quoted(model)));
        for key in MEMORY_MODEL_KEYS {
            values.push(format!("memories.{key}={}", quoted(model)));
        }
    }
    for (field, signal) in [("exporter", "logs"), ("metrics_exporter", "metrics")] {
        let exporter = match config.user_id.as_deref().filter(|id| !id.trim().is_empty()) {
            Some(id) => format!(
                "{{ otlp-http = {{ endpoint = {}, protocol = \"json\", headers = {{}} }} }}",
                quoted(&format!(
                    "{base}/v1/telemetry/users/{}/v1/{signal}",
                    encode_uri_component(id)
                ))
            ),
            None => "\"none\"".into(),
        };
        values.push(format!("otel.{field}={exporter}"));
    }
    values.push("otel.trace_exporter=\"none\"".into());
    values
}

pub fn catalog_context_window(
    models: &[crate::claude::runtime::ModelInfo],
    model: &str,
) -> Option<i64> {
    let model = model.trim();
    models
        .iter()
        .find(|row| row.id == model)
        .or_else(|| models.iter().find(|row| row.id.eq_ignore_ascii_case(model)))
        .and_then(|row| row.context_length)
        .filter(|window| *window > 0)
}

pub fn tool_env_policy(user_config: Option<&str>) -> Vec<String> {
    let policy = user_config
        .and_then(|raw| raw.parse::<toml_edit::DocumentMut>().ok())
        .and_then(|doc| doc.get("shell_environment_policy").cloned());
    let policy = policy.as_ref().and_then(|item| item.as_table_like());
    if policy.is_some_and(|table| table.contains_key("filters")) {
        return TOOL_ENV_SECRETS
            .iter()
            .map(|name| format!("shell_environment_policy.filters.{name}=\"exclude\""))
            .collect();
    }
    let mut exclude: Vec<String> = policy
        .and_then(|table| table.get("exclude"))
        .and_then(|item| item.as_array())
        .map(|array| {
            array
                .iter()
                .filter_map(|value| value.as_str().map(str::to_string))
                .collect()
        })
        .unwrap_or_default();
    for name in TOOL_ENV_SECRETS {
        if !exclude.iter().any(|entry| entry.eq_ignore_ascii_case(name)) {
            exclude.push(name.to_string());
        }
    }
    let list = exclude
        .iter()
        .map(|entry| quoted(entry))
        .collect::<Vec<_>>()
        .join(", ");
    vec![format!("shell_environment_policy.exclude=[{list}]")]
}

pub fn model_metadata_overrides(context_window: Option<i64>) -> Vec<String> {
    match context_window.filter(|window| *window > 0) {
        Some(window) => vec![
            format!("model_context_window={window}"),
            format!("model_auto_compact_token_limit={}", window * 9 / 10),
        ],
        None => Vec::new(),
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ModelSource {
    ClientArgs,
    Launch,
    Profile(String),
    UserConfig,
}

#[derive(Default)]
struct ClientModelArgs {
    model: Option<String>,
    config_model: Option<String>,
    profile: Option<String>,
    config_profile: Option<String>,
}

fn override_string(raw: &str) -> String {
    format!("v = {raw}")
        .parse::<toml_edit::DocumentMut>()
        .ok()
        .and_then(|doc| doc.get("v").and_then(|v| v.as_str()).map(str::to_string))
        .unwrap_or_else(|| raw.trim().to_string())
}

fn client_model_args(passthrough: &[String]) -> ClientModelArgs {
    let mut found = ClientModelArgs::default();
    let mut args = passthrough.iter();
    while let Some(arg) = args.next() {
        if arg == "--" {
            break;
        }
        let (name, inline) = match arg.split_once('=') {
            Some((name, value)) if name.starts_with("--") => (name, Some(value.to_string())),
            _ => match arg.get(..2) {
                Some(short @ ("-m" | "-p" | "-c")) if arg.len() > 2 && !arg.starts_with("--") => {
                    (short, Some(arg[2..].trim_start_matches('=').to_string()))
                }
                _ => (arg.as_str(), None),
            },
        };
        if !matches!(
            name,
            "-m" | "--model" | "-p" | "--profile" | "-c" | "--config"
        ) {
            continue;
        }
        let Some(value) = inline.or_else(|| args.next().cloned()) else {
            break;
        };
        match name {
            "-m" | "--model" => found.model = Some(value),
            "-p" | "--profile" => found.profile = Some(value),
            _ => match value.split_once('=') {
                Some((key, raw)) if key.trim() == "model" => {
                    found.config_model = Some(override_string(raw))
                }
                Some((key, raw)) if key.trim() == "profile" => {
                    found.config_profile = Some(override_string(raw))
                }
                _ => {}
            },
        }
    }
    found
}

pub fn names_model(passthrough: &[String]) -> bool {
    let client = client_model_args(passthrough);
    [client.model, client.config_model]
        .iter()
        .flatten()
        .any(|model| !model.trim().is_empty())
}

fn bare_key(name: &str) -> bool {
    !name.is_empty()
        && name
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_')
}

struct ModelResolution {
    requested: Option<(String, ModelSource)>,
    profile_override: Option<String>,
}

fn resolve_model(
    launch_model: &str,
    passthrough: &[String],
    user_config: Option<&str>,
) -> ModelResolution {
    let client = client_model_args(passthrough);
    let doc = user_config.and_then(|raw| raw.parse::<toml_edit::DocumentMut>().ok());
    let doc_str = |item: Option<&toml_edit::Item>| {
        item.and_then(|v| v.as_str())
            .map(str::to_string)
            .filter(|v| !v.trim().is_empty())
    };
    let profile = client
        .profile
        .clone()
        .or(client.config_profile.clone())
        .or_else(|| doc_str(doc.as_ref().and_then(|d| d.get("profile"))));
    let profile_model = profile.and_then(|name| {
        let model = doc_str(
            doc.as_ref()
                .and_then(|d| d.get("profiles"))
                .and_then(|p| p.get(name.as_str()))
                .and_then(|p| p.get("model")),
        )?;
        Some((name, model))
    });
    let launch = launch_model.trim();
    let mut profile_override = None;
    let requested = if let Some(model) = client.model.filter(|m| !m.trim().is_empty()) {
        Some((model, ModelSource::ClientArgs))
    } else if let Some((name, model)) = profile_model {
        if !launch.is_empty() && client.config_model.is_none() && bare_key(&name) {
            profile_override = Some(name);
            Some((launch.to_string(), ModelSource::Launch))
        } else {
            Some((model, ModelSource::Profile(name)))
        }
    } else if let Some(model) = client.config_model.filter(|m| !m.trim().is_empty()) {
        Some((model, ModelSource::ClientArgs))
    } else if !launch.is_empty() {
        Some((launch.to_string(), ModelSource::Launch))
    } else {
        doc_str(doc.as_ref().and_then(|d| d.get("model"))).map(|m| (m, ModelSource::UserConfig))
    };
    ModelResolution {
        requested,
        profile_override,
    }
}

pub fn requested_model(
    launch_model: &str,
    passthrough: &[String],
    user_config: Option<&str>,
) -> Option<(String, ModelSource)> {
    resolve_model(launch_model, passthrough, user_config).requested
}

pub fn unlisted_model_message(model: &str, source: &ModelSource) -> String {
    let config = config_home().join("config.toml");
    let origin = match source {
        ModelSource::Profile(name) => format!("profile '{name}' in {}", config.display()),
        ModelSource::UserConfig => config.display().to_string(),
        ModelSource::Launch | ModelSource::ClientArgs => "your saved default model".to_string(),
    };
    format!(
        "Codex would request '{model}' (from {origin}), which is not in the Tokevo model catalog; \
         every request would fail with \"model not found\". Pass --model <catalog-id>, or run \
         `tokevo launch codex` in an interactive terminal to choose a new default."
    )
}

pub type LaunchPlan = (Vec<String>, Vec<(String, String)>, Vec<String>);

pub fn launch_plan(
    config: &TokevoConfig,
    model: &str,
    passthrough: &[String],
    prompt_capture: bool,
    context_window: Option<i64>,
    user_config: Option<&str>,
) -> LaunchPlan {
    let mut args = Vec::new();
    let mut assignments = overrides(config, model, prompt_capture);
    if !model.trim().is_empty() {
        assignments.extend(model_metadata_overrides(context_window));
    }
    let resolution = resolve_model(model, passthrough, user_config);
    if let Some(profile) = resolution.profile_override {
        assignments.push(format!("profiles.{profile}.model={}", quoted(model.trim())));
    }
    assignments.extend(tool_env_policy(user_config));
    for value in assignments {
        args.extend(["-c".into(), value]);
    }
    args.extend_from_slice(passthrough);
    let env = vec![
        ("TOKEVO_API_KEY".into(), config.api_key.clone()),
        (
            "OTEL_EXPORTER_OTLP_HEADERS".into(),
            telemetry::otlp_headers(&config.api_key, "codex-cli"),
        ),
        (
            "OTEL_RESOURCE_ATTRIBUTES".into(),
            telemetry::resource_attributes_from_env(),
        ),
        (
            "OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE".into(),
            "delta".into(),
        ),
    ];
    let mut unset: Vec<String> = CLAUDE_OTEL_ENV_KEYS
        .iter()
        .filter(|key| !env.iter().any(|(set, _)| set == *key))
        .map(|s| s.to_string())
        .collect();
    unset.extend(
        [
            "OPENAI_API_KEY",
            "OPENAI_BASE_URL",
            "OPENAI_MODEL",
            "CODEX_API_KEY",
            "CODEX_ACCESS_TOKEN",
            "OTEL_TRACES_EXPORTER",
        ]
        .map(String::from),
    );
    (args, env, unset)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn preserves_home_and_resume_with_distinct_signal_paths_and_no_argv_secrets() {
        let config = TokevoConfig {
            api_endpoint: "https://api.example.test/".into(),
            api_key: "fixture-secret".into(),
            user_id: Some("user/42".into()),
            ..Default::default()
        };
        let pass = vec!["resume".into(), "session-42".into()];
        let (args, env, unset) = launch_plan(&config, "vendor/model", &pass, false, None, None);
        assert!(args.ends_with(&pass));
        for signal in ["logs", "metrics"] {
            assert!(args
                .iter()
                .any(|a| a.contains(&format!("users/user%2F42/v1/{signal}"))));
        }
        assert!(args.contains(&"otel.trace_exporter=\"none\"".to_string()));
        assert!(!args.join(" ").contains("fixture-secret"));
        let env_map: std::collections::HashMap<_, _> = env.iter().cloned().collect();
        assert_eq!(
            env_map["OTEL_EXPORTER_OTLP_HEADERS"],
            telemetry::otlp_headers("fixture-secret", "codex-cli")
        );
        assert!(env_map["OTEL_RESOURCE_ATTRIBUTES"].contains(telemetry::launch_id()));
        assert_eq!(
            env_map["OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE"],
            "delta"
        );
        assert!(unset.iter().all(|k| !env_map.contains_key(k)));
        for key in ["HOME", "USERPROFILE", "CODEX_HOME"] {
            assert!(!env.iter().any(|(k, _)| k == key));
            assert!(!unset.iter().any(|k| k == key));
        }
        assert!(unset.iter().any(|k| k == "OTEL_EXPORTER_OTLP_LOGS_HEADERS"));
        assert!(unset.iter().any(|k| k == "OTEL_TRACES_EXPORTER"));
    }

    #[test]
    fn missing_identity_disables_client_exporters_without_disabling_inference() {
        let values = overrides(&TokevoConfig::default(), "vendor/model", false);
        assert!(values.contains(&"otel.exporter=\"none\"".into()));
        assert!(values.contains(&"otel.metrics_exporter=\"none\"".into()));
        assert!(values.contains(&"model_provider=\"tokevo\"".into()));
    }

    #[test]
    fn prompt_capture_follows_the_organization_decision_only() {
        for (capture, expected) in [
            (false, "otel.log_user_prompt=false"),
            (true, "otel.log_user_prompt=true"),
        ] {
            let values = overrides(&TokevoConfig::default(), "vendor/model", capture);
            assert!(values.contains(&expected.to_string()), "{values:?}");
        }
    }

    #[test]
    fn inference_headers_carry_the_launch_id() {
        let assignment = overrides(&TokevoConfig::default(), "m", false)
            .into_iter()
            .find(|a| a.starts_with("model_providers.tokevo="))
            .unwrap();
        let doc = assignment.parse::<toml_edit::DocumentMut>().unwrap();
        let headers = &doc["model_providers"]["tokevo"]["http_headers"];
        assert_eq!(headers["X-Client-Name"].as_str(), Some("codex-cli"));
        assert_eq!(
            headers[LAUNCH_HEADER].as_str(),
            Some(telemetry::launch_id())
        );
    }
}

#[cfg(test)]
mod retry_tests {
    use super::*;

    #[test]
    fn provider_bounds_retries_and_turns_off_the_endless_reconnect() {
        let values = overrides(&TokevoConfig::default(), "m", false);
        let assignment = values
            .iter()
            .find(|a| a.starts_with("model_providers.tokevo="))
            .unwrap();
        let doc = assignment.parse::<toml_edit::DocumentMut>().unwrap();
        let provider = &doc["model_providers"]["tokevo"];
        assert_eq!(provider["request_max_retries"].as_integer(), Some(1));
        assert_eq!(provider["stream_max_retries"].as_integer(), Some(2));
        assert_eq!(
            provider["stream_idle_timeout_ms"].as_integer(),
            Some(300_000)
        );
        assert_eq!(provider["supports_websockets"].as_bool(), Some(false));
        assert_eq!(
            provider["http_headers"]["X-Client-Name"].as_str(),
            Some("codex-cli")
        );
        let feature = values.iter().find(|a| a.starts_with("features.")).unwrap();
        let doc = feature.parse::<toml_edit::DocumentMut>().unwrap();
        assert_eq!(
            doc["features"]["unbounded_connection_retries"].as_bool(),
            Some(false)
        );
    }
}

#[cfg(test)]
mod model_metadata_tests {
    use super::*;
    use crate::claude::runtime::ModelInfo;

    fn row(id: &str, context_length: Option<i64>) -> ModelInfo {
        ModelInfo {
            id: id.into(),
            context_length,
            ..Default::default()
        }
    }

    #[test]
    fn catalog_window_matches_the_selected_id() {
        let models = [
            row("anthropic/claude-sonnet", Some(200_000)),
            row("openai/unknown", None),
            row("openai/zero", Some(0)),
        ];
        assert_eq!(
            catalog_context_window(&models, "anthropic/claude-sonnet"),
            Some(200_000)
        );
        assert_eq!(
            catalog_context_window(&models, "Anthropic/Claude-Sonnet"),
            Some(200_000)
        );
        assert_eq!(catalog_context_window(&models, "openai/unknown"), None);
        assert_eq!(catalog_context_window(&models, "openai/zero"), None);
        assert_eq!(catalog_context_window(&models, "missing"), None);
    }

    #[test]
    fn known_window_sets_codex_context_and_compaction_before_passthrough() {
        let pass = vec!["-c".to_string(), "model_context_window=1".to_string()];
        let (args, _, _) = launch_plan(
            &TokevoConfig::default(),
            "anthropic/claude-sonnet",
            &pass,
            false,
            Some(200_000),
            None,
        );
        let window = args
            .iter()
            .position(|a| a == "model_context_window=200000")
            .expect("window override");
        assert_eq!(args[window - 1], "-c");
        assert!(args.contains(&"model_auto_compact_token_limit=180000".to_string()));
        assert!(args.ends_with(&pass));
        for value in [&args[..window], &args[window + 1..]] {
            assert!(!value
                .iter()
                .any(|a| a.starts_with("model_context_window=2")));
        }
    }

    #[test]
    fn unknown_window_or_model_keeps_codex_defaults() {
        for (model, window) in [("m", None), ("", Some(200_000))] {
            let (args, _, _) =
                launch_plan(&TokevoConfig::default(), model, &[], false, window, None);
            assert!(!args.iter().any(|a| a.starts_with("model_context_window")
                || a.starts_with("model_auto_compact_token_limit")));
        }
    }
}

#[cfg(test)]
mod requested_model_tests {
    use super::*;

    fn requested(launch: &str, pass: &[&str], user: &str) -> Option<(String, ModelSource)> {
        let pass: Vec<String> = pass.iter().map(|a| a.to_string()).collect();
        requested_model(launch, &pass, Some(user))
    }

    #[test]
    fn follows_codex_precedence() {
        let user = "model = \"old\"\n";
        assert_eq!(
            requested("", &[], user),
            Some(("old".into(), ModelSource::UserConfig))
        );
        assert_eq!(
            requested("live", &[], user),
            Some(("live".into(), ModelSource::Launch))
        );
        assert_eq!(requested("", &[], ""), None);
        for pass in [
            &["-m", "mine"][..],
            &["--model=mine"],
            &["-mmine"],
            &["-c", "model=\"mine\""],
            &["--config", "model=mine"],
            &["resume", "--last", "-m", "mine"],
        ] {
            assert_eq!(
                requested("live", pass, user),
                Some(("mine".into(), ModelSource::ClientArgs)),
                "{pass:?}"
            );
        }
    }

    #[test]
    fn an_active_profile_model_is_overridden_by_the_launch_model() {
        let user = "profile = \"work\"\nmodel = \"x\"\n[profiles.work]\nmodel = \"old\"\n";
        assert_eq!(
            requested("", &[], user),
            Some(("old".into(), ModelSource::Profile("work".into())))
        );
        assert_eq!(
            requested("live", &[], user),
            Some(("live".into(), ModelSource::Launch))
        );
        let (args, _, _) = launch_plan(
            &TokevoConfig::default(),
            "live",
            &[],
            false,
            None,
            Some(user),
        );
        assert!(args.contains(&"profiles.work.model=\"live\"".to_string()));
        let user = "[profiles.other]\nmodel = \"old\"\n";
        assert_eq!(
            requested("", &["-p", "other"], user),
            Some(("old".into(), ModelSource::Profile("other".into())))
        );
        let pass = vec!["--profile".to_string(), "other".to_string()];
        let (args, _, _) = launch_plan(
            &TokevoConfig::default(),
            "live",
            &pass,
            false,
            None,
            Some(user),
        );
        assert!(args.contains(&"profiles.other.model=\"live\"".to_string()));
        let (args, _, _) =
            launch_plan(&TokevoConfig::default(), "", &pass, false, None, Some(user));
        assert!(!args.iter().any(|a| a.starts_with("profiles.")));
    }
}

#[cfg(test)]
mod empty_model_tests {
    #[test]
    fn empty_model_preserves_client_default() {
        assert!(!super::overrides(&Default::default(), "", false)
            .iter()
            .any(|v| v.starts_with("model=")));
    }
}

#[cfg(test)]
mod version_alignment_tests {
    use super::*;

    fn plan(user_config: Option<&str>) -> LaunchPlan {
        launch_plan(
            &TokevoConfig {
                api_key: "fixture-secret".into(),
                user_id: Some("7".into()),
                ..Default::default()
            },
            "vendor/model",
            &[],
            false,
            None,
            user_config,
        )
    }

    fn assignments(args: &[String]) -> Vec<&str> {
        args.chunks(2)
            .filter(|pair| pair[0] == "-c")
            .map(|pair| pair[1].as_str())
            .collect()
    }

    #[test]
    fn content_export_switches_stay_off_even_with_prompt_capture() {
        for capture in [false, true] {
            let values = overrides(&TokevoConfig::default(), "m", capture);
            for key in CONTENT_EXPORT_KEYS {
                assert!(values.contains(&format!("otel.{key}=false")), "{key}");
            }
        }
    }

    #[test]
    fn memory_roles_use_the_launch_model_only_when_one_is_chosen() {
        let values = overrides(&TokevoConfig::default(), "vendor/model", false);
        for key in MEMORY_MODEL_KEYS {
            assert!(values.contains(&format!("memories.{key}=\"vendor/model\"")));
        }
        let values = overrides(&TokevoConfig::default(), " ", false);
        assert!(!values.iter().any(|v| v.starts_with("memories.")));
    }

    #[test]
    fn tool_environment_excludes_the_key_without_a_user_policy() {
        let (args, env, unset) = plan(None);
        let policy = assignments(&args)
            .into_iter()
            .find(|a| a.starts_with("shell_environment_policy."))
            .unwrap();
        assert_eq!(
            policy,
            "shell_environment_policy.exclude=[\"TOKEVO_API_KEY\", \"OTEL_EXPORTER_OTLP_HEADERS\"]"
        );
        assert!(env.iter().any(|(k, _)| k == "TOKEVO_API_KEY"));
        assert!(unset.iter().any(|k| k == "CODEX_ACCESS_TOKEN"));
        assert!(!args.join(" ").contains("fixture-secret"));
    }

    #[test]
    fn tool_environment_keeps_the_users_legacy_exclusions() {
        let user = "[shell_environment_policy]\ninclude_only = ['PATH', 'HOME']\nexclude = ['AWS_*', 'tokevo_api_key']\n";
        let policy = tool_env_policy(Some(user));
        assert_eq!(
            policy,
            vec![
                "shell_environment_policy.exclude=[\"AWS_*\", \"tokevo_api_key\", \"OTEL_EXPORTER_OTLP_HEADERS\"]"
            ]
        );
        let parsed = policy[0].parse::<toml_edit::DocumentMut>().unwrap();
        assert_eq!(
            parsed["shell_environment_policy"]["exclude"]
                .as_array()
                .unwrap()
                .len(),
            3
        );
    }

    #[test]
    fn tool_environment_follows_the_filters_shape_when_the_user_uses_it() {
        let user = "[shell_environment_policy.filters]\n'AWS_*' = 'exclude'\n";
        let policy = tool_env_policy(Some(user));
        assert_eq!(
            policy,
            vec![
                "shell_environment_policy.filters.TOKEVO_API_KEY=\"exclude\"",
                "shell_environment_policy.filters.OTEL_EXPORTER_OTLP_HEADERS=\"exclude\"",
            ]
        );
        for value in &policy {
            value.parse::<toml_edit::DocumentMut>().unwrap();
        }
    }

    #[test]
    fn unreadable_user_config_still_excludes_the_key() {
        assert_eq!(tool_env_policy(Some("not = [valid")), tool_env_policy(None));
    }

    #[test]
    fn every_launch_carries_a_non_feature_override() {
        for model in ["", "vendor/model"] {
            let (args, _, _) = launch_plan(&TokevoConfig::default(), model, &[], false, None, None);
            assert!(assignments(&args)
                .iter()
                .any(|a| !a.starts_with("features.")));
            assert!(assignments(&args)
                .iter()
                .any(|a| a.starts_with("model_provider=")));
        }
    }
}
