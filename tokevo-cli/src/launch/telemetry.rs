use std::sync::OnceLock;

use indexmap::IndexMap;

use crate::config::TokevoConfig;

pub const LAUNCH_HEADER: &str = "X-Tokevo-Launch-Id";
pub const LAUNCH_ENV: &str = "_TOKEVO_LAUNCH_ID";
pub const LAUNCH_RESOURCE_ATTRIBUTE: &str = "tokevo.launch.id";
pub const PROMPT_CAPTURE_NOTICE: &str = "  Insights:  prompt summaries on for your organization — prompt text is sent to Tokevo, summarised, then discarded";

pub const RUN_ENV: &str = "TOKEVO_RUN_ID";
pub const RUN_HEADER: &str = "X-Tokevo-Run-Id";
pub const TAG_HEADER: &str = "X-Tokevo-Tag";
pub const CAPTURE_HEADER: &str = "X-Tokevo-Capture";
pub const TAGS_RESOURCE_ATTRIBUTE: &str = "tokevo.tags";
pub const MAX_TAGS: usize = 16;
const MAX_TAG_LEN: usize = 64;

static LAUNCH_ID: OnceLock<String> = OnceLock::new();
static ATTRIBUTION: OnceLock<Attribution> = OnceLock::new();

pub fn launch_id() -> &'static str {
    LAUNCH_ID.get_or_init(|| {
        let mut bytes: [u8; 16] = rand::random();
        bytes[6] = (bytes[6] & 0x0f) | 0x40;
        bytes[8] = (bytes[8] & 0x3f) | 0x80;
        bytes.iter().map(|b| format!("{b:02x}")).collect()
    })
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CaptureMode {
    Off,
    Metadata,
}

impl CaptureMode {
    pub fn parse(value: &str) -> Option<CaptureMode> {
        match value.trim().to_ascii_lowercase().as_str() {
            "off" => Some(CaptureMode::Off),
            "metadata" => Some(CaptureMode::Metadata),
            _ => None,
        }
    }

    pub fn as_str(self) -> &'static str {
        match self {
            CaptureMode::Off => "off",
            CaptureMode::Metadata => "metadata",
        }
    }
}

#[derive(Debug, Clone, Default, PartialEq)]
pub struct Attribution {
    pub tags: Vec<String>,
    pub capture: Option<CaptureMode>,
}

impl Attribution {
    pub fn tags_label(&self) -> String {
        self.tags.join(", ")
    }
}

pub(super) fn normalize_tag(raw: &str) -> Option<String> {
    let tag = raw.trim().to_lowercase();
    let mut chars = tag.chars();
    let first_ok = chars
        .next()
        .is_some_and(|c| c.is_ascii_lowercase() || c.is_ascii_digit());
    let rest_ok = chars.all(|c| {
        c.is_ascii_lowercase()
            || c.is_ascii_digit()
            || matches!(c, '.' | '_' | ':' | '/' | '@' | '-')
    });
    (first_ok && rest_ok && tag.len() <= MAX_TAG_LEN).then_some(tag)
}

pub fn normalize_tags<S: AsRef<str>>(values: &[S]) -> (Vec<String>, Vec<String>) {
    let mut kept = std::collections::BTreeSet::new();
    let mut dropped = Vec::new();
    for value in values {
        for part in value.as_ref().split(',') {
            if part.trim().is_empty() {
                continue;
            }
            match normalize_tag(part) {
                Some(tag) => {
                    kept.insert(tag);
                }
                None => dropped.push(part.trim().to_string()),
            }
        }
    }
    let mut tags: Vec<String> = kept.into_iter().collect();
    if tags.len() > MAX_TAGS {
        dropped.extend(tags.split_off(MAX_TAGS));
    }
    (tags, dropped)
}

pub fn resolve_attribution(
    flag_tags: &[String],
    flag_capture: Option<CaptureMode>,
    env_tags: Option<&str>,
    env_capture: Option<&str>,
    config_tags: &[String],
) -> (Attribution, Vec<String>) {
    let mut warnings = Vec::new();
    let (source, raw): (&str, Vec<String>) = if !flag_tags.is_empty() {
        ("--tag", flag_tags.to_vec())
    } else if let Some(env) = env_tags.filter(|v| !v.trim().is_empty()) {
        ("TOKEVO_TAG", vec![env.to_string()])
    } else {
        ("default_tags", config_tags.to_vec())
    };
    let (tags, dropped) = normalize_tags(&raw);
    if !dropped.is_empty() {
        warnings.push(format!(
            "Dropped {} {source} value(s) the server would ignore: {} (tags are lower-case [a-z0-9._:/@-], at most 64 characters, at most {MAX_TAGS})",
            dropped.len(),
            dropped.join(", ")
        ));
    }
    let capture = flag_capture.or_else(|| {
        let env = env_capture.map(str::trim).filter(|v| !v.is_empty())?;
        let mode = CaptureMode::parse(env);
        if mode.is_none() {
            warnings.push(format!(
                "Ignoring TOKEVO_CAPTURE={env}: expected off or metadata"
            ));
        }
        mode
    });
    (Attribution { tags, capture }, warnings)
}

pub fn init_attribution(
    flag_tags: &[String],
    flag_capture: Option<CaptureMode>,
    config: Option<&crate::config::TokevoConfig>,
) -> Attribution {
    ATTRIBUTION
        .get_or_init(|| {
            let config_tags = config.map(|c| c.default_tags.as_slice()).unwrap_or(&[]);
            let mut attribution = resolve_from_process(flag_tags, flag_capture, config_tags);
            if super::repo_tag::enabled_here(config) {
                super::repo_tag::add(&mut attribution, || {
                    super::repo_tag::origin(&std::env::current_dir().ok()?)
                });
            }
            attribution
        })
        .clone()
}

fn resolve_from_process(
    flag_tags: &[String],
    flag_capture: Option<CaptureMode>,
    config_tags: &[String],
) -> Attribution {
    let (attribution, warnings) = resolve_attribution(
        flag_tags,
        flag_capture,
        std::env::var("TOKEVO_TAG").ok().as_deref(),
        std::env::var("TOKEVO_CAPTURE").ok().as_deref(),
        config_tags,
    );
    for warning in warnings {
        eprintln!("{} {warning}", crate::ui::style::yellow("\u{26A0}"));
    }
    attribution
}

#[cfg(test)]
thread_local! {
    static TEST_ATTRIBUTION: std::cell::RefCell<Attribution> =
        std::cell::RefCell::new(Attribution::default());
}

#[cfg(test)]
pub fn set_test_attribution(attribution: Attribution) {
    TEST_ATTRIBUTION.with(|cell| *cell.borrow_mut() = attribution);
}

pub fn attribution() -> Attribution {
    #[cfg(test)]
    {
        TEST_ATTRIBUTION.with(|cell| cell.borrow().clone())
    }
    #[cfg(not(test))]
    {
        ATTRIBUTION
            .get_or_init(|| {
                let config_tags = crate::config::load_tokevo_config()
                    .map(|config| config.default_tags)
                    .unwrap_or_default();
                resolve_from_process(&[], None, &config_tags)
            })
            .clone()
    }
}

pub fn attribution_headers() -> Vec<(&'static str, String)> {
    let current = attribution();
    let mut headers = Vec::new();
    if !current.tags.is_empty() {
        headers.push((TAG_HEADER, current.tags.join(",")));
    }
    if let Some(mode) = current.capture {
        headers.push((CAPTURE_HEADER, mode.as_str().to_string()));
    }
    headers
}

fn run_header(id: Option<&str>) -> Option<(&'static str, String)> {
    let id = id.map(str::trim)?;
    let valid = id.len() == 36 && id.bytes().all(|b| b.is_ascii_hexdigit() || b == b'-');
    valid.then(|| (RUN_HEADER, id.to_string()))
}

pub fn request_headers() -> Vec<(&'static str, String)> {
    let mut headers = attribution_headers();
    headers.extend(run_header(std::env::var(RUN_ENV).ok().as_deref()));
    headers
}

pub fn capture_notice(data_capture: bool, attribution: &Attribution) -> Option<String> {
    if !data_capture {
        return None;
    }
    const RECORDS: &str = "● This organization records requests and responses sent through Tokevo";
    let tags = if attribution.tags.is_empty() {
        String::new()
    } else {
        format!(". Tags: {}", attribution.tags_label())
    };
    Some(match attribution.capture {
        Some(CaptureMode::Off) => "● Capture: off for this launch (--no-capture)".to_string(),
        Some(CaptureMode::Metadata) => {
            format!("{RECORDS}{tags} · Capture: metadata only for this launch (--capture=metadata)")
        }
        None => format!("{RECORDS}{tags} · opt out with --no-capture"),
    })
}

fn is_owned_header(name: &str) -> bool {
    ["X-Client-Name", LAUNCH_HEADER, TAG_HEADER, CAPTURE_HEADER]
        .iter()
        .any(|owned| name.trim().eq_ignore_ascii_case(owned))
}

pub fn otlp_headers(api_key: &str, client: &str) -> String {
    let mut out = format!(
        "{},{LAUNCH_HEADER}={}",
        crate::claude::runtime::build_client_otlp_headers(api_key, client),
        launch_id()
    );
    for (name, value) in attribution_headers() {
        out.push_str(&format!(",{name}={}", value.replace(',', "%2C")));
    }
    out
}

pub fn resource_attributes(existing: Option<&str>) -> String {
    let mut ours = format!("{LAUNCH_RESOURCE_ATTRIBUTE}={}", launch_id());
    let tags = attribution().tags;
    if !tags.is_empty() {
        ours.push_str(&format!(",{TAGS_RESOURCE_ATTRIBUTE}={}", tags.join(";")));
    }
    let owned = |pair: &str| {
        pair.starts_with(&format!("{LAUNCH_RESOURCE_ATTRIBUTE}="))
            || pair.starts_with(&format!("{TAGS_RESOURCE_ATTRIBUTE}="))
    };
    match existing.map(str::trim).filter(|s| !s.is_empty()) {
        Some(prior) => {
            let kept: Vec<&str> = prior
                .split(',')
                .map(str::trim)
                .filter(|pair| !pair.is_empty() && !owned(pair))
                .collect();
            if kept.is_empty() {
                ours
            } else {
                format!("{},{ours}", kept.join(","))
            }
        }
        None => ours,
    }
}

pub fn resource_attributes_from_env() -> String {
    resource_attributes(std::env::var("OTEL_RESOURCE_ATTRIBUTES").ok().as_deref())
}

pub fn anthropic_custom_headers(client: &str, existing: Option<&str>) -> String {
    let ours = request_headers();
    let mut lines: Vec<String> = existing
        .unwrap_or("")
        .lines()
        .map(str::trim)
        .filter(|line| {
            let name = line.split(':').next().unwrap_or("").trim();
            !line.is_empty()
                && !is_owned_header(name)
                && !ours
                    .iter()
                    .any(|(owned, _)| name.eq_ignore_ascii_case(owned))
        })
        .map(String::from)
        .collect();
    lines.push(format!("X-Client-Name: {client}"));
    lines.push(format!("{LAUNCH_HEADER}: {}", launch_id()));
    for (name, value) in ours {
        lines.push(format!("{name}: {value}"));
    }
    lines.join("\n")
}

pub fn merge_attribution_lines(existing: &str) -> String {
    let ours = request_headers();
    let mut lines: Vec<String> = existing
        .lines()
        .map(str::trim)
        .filter(|line| {
            let name = line.split(':').next().unwrap_or("").trim();
            !line.is_empty()
                && !ours
                    .iter()
                    .any(|(owned, _)| name.eq_ignore_ascii_case(owned))
        })
        .map(String::from)
        .collect();
    for (name, value) in ours {
        lines.push(format!("{name}: {value}"));
    }
    lines.join("\n")
}

pub fn set_json_headers(headers: &mut serde_json::Map<String, serde_json::Value>, client: &str) {
    headers.retain(|key, _| !is_owned_header(key) && !key.eq_ignore_ascii_case(RUN_HEADER));
    headers.insert("X-Client-Name".into(), serde_json::json!(client));
    headers.insert(LAUNCH_HEADER.into(), serde_json::json!(launch_id()));
    for (name, value) in attribution_headers() {
        headers.insert(name.into(), serde_json::json!(value));
    }
}

pub fn set_run_header(headers: &mut serde_json::Map<String, serde_json::Value>) {
    if let Some((name, value)) = run_header(std::env::var(RUN_ENV).ok().as_deref()) {
        headers.insert(name.into(), serde_json::json!(value));
    }
}

pub fn set_json_header_refs(
    headers: &mut serde_json::Map<String, serde_json::Value>,
    client: &str,
) {
    set_json_headers(headers, client);
    headers.insert(LAUNCH_HEADER.into(), serde_json::json!(LAUNCH_ENV));
}

pub fn launch_env() -> (String, String) {
    (LAUNCH_ENV.to_string(), launch_id().to_string())
}

#[derive(Clone, Copy)]
pub struct Signals {
    pub logs: bool,
    pub metrics: bool,
    pub traces: bool,
}

pub fn exporter_env(
    config: &TokevoConfig,
    client: &str,
    protocol: &str,
    signals: Signals,
) -> IndexMap<String, String> {
    let Some(user_id) = config.user_id.as_deref().filter(|id| !id.trim().is_empty()) else {
        return IndexMap::new();
    };
    let exporter = |on: bool| if on { "otlp" } else { "none" }.to_string();
    let mut env = IndexMap::from([
        (
            "OTEL_EXPORTER_OTLP_ENDPOINT".to_string(),
            format!(
                "{}/v1/telemetry/users/{}",
                super::agents::normalize_api_endpoint(&config.api_endpoint),
                crate::claude::runtime::encode_uri_component(user_id)
            ),
        ),
        (
            "OTEL_EXPORTER_OTLP_HEADERS".to_string(),
            otlp_headers(&config.api_key, client),
        ),
        (
            "OTEL_EXPORTER_OTLP_PROTOCOL".to_string(),
            protocol.to_string(),
        ),
        ("OTEL_LOGS_EXPORTER".to_string(), exporter(signals.logs)),
        (
            "OTEL_METRICS_EXPORTER".to_string(),
            exporter(signals.metrics),
        ),
        ("OTEL_TRACES_EXPORTER".to_string(), exporter(signals.traces)),
        (
            "OTEL_RESOURCE_ATTRIBUTES".to_string(),
            resource_attributes_from_env(),
        ),
    ]);
    if signals.metrics {
        env.insert(
            "OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE".to_string(),
            "delta".to_string(),
        );
    }
    env
}

pub fn exporter_env_keys() -> Vec<String> {
    let mut keys: Vec<String> = crate::claude::runtime::CLAUDE_OTEL_ENV_KEYS
        .iter()
        .map(|k| k.to_string())
        .collect();
    keys.push("OTEL_TRACES_EXPORTER".to_string());
    keys
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_file_that_outlives_a_run_loses_a_run_id() {
        let mut map = serde_json::Map::from_iter([(
            "x-tokevo-run-id".to_string(),
            serde_json::json!("448a1b96-e742-4ffc-91fd-d9811333743f"),
        )]);
        set_json_headers(&mut map, "pi");
        assert!(!map.keys().any(|k| k.eq_ignore_ascii_case(RUN_HEADER)));
    }

    #[test]
    fn a_run_is_sent_only_when_its_id_is_one() {
        let id = "448a1b96-e742-4ffc-91fd-d9811333743f";
        assert_eq!(run_header(Some(id)), Some((RUN_HEADER, id.to_string())));
        for bad in [
            None,
            Some(""),
            Some("7"),
            Some("448a1b96-e742-4ffc-91fd-d98113337\nX"),
        ] {
            assert_eq!(run_header(bad), None);
        }
    }

    #[test]
    fn launch_id_is_stable_for_the_process_and_uuid_v4_shaped() {
        let a = launch_id();
        let b = launch_id();
        assert_eq!(a, b);
        assert_eq!(a.len(), 32);
        assert!(a.chars().all(|c| c.is_ascii_hexdigit()));
        assert_eq!(&a[12..13], "4");
        assert!(matches!(&a[16..17], "8" | "9" | "a" | "b"));
    }

    #[test]
    fn otlp_headers_carry_key_client_and_launch() {
        let h = otlp_headers("k", "codex-cli");
        assert_eq!(
            h,
            format!(
                "x-api-key=k,X-Client-Name=codex-cli,{LAUNCH_HEADER}={}",
                launch_id()
            )
        );
    }

    #[test]
    fn resource_attributes_keep_operator_pairs_and_dedupe_ours() {
        assert_eq!(
            resource_attributes(None),
            format!("{LAUNCH_RESOURCE_ATTRIBUTE}={}", launch_id())
        );
        let merged = resource_attributes(Some(" team.id=platform , tokevo.launch.id=stale,"));
        assert_eq!(
            merged,
            format!(
                "team.id=platform,{LAUNCH_RESOURCE_ATTRIBUTE}={}",
                launch_id()
            )
        );
    }

    #[test]
    fn anthropic_custom_headers_replace_owned_lines_only() {
        let out = anthropic_custom_headers(
            "claude-code",
            Some("X-Team: keep\nx-client-name: stale\nX-Tokevo-Launch-Id: old"),
        );
        assert_eq!(
            out,
            format!(
                "X-Team: keep\nX-Client-Name: claude-code\n{LAUNCH_HEADER}: {}",
                launch_id()
            )
        );
        assert_eq!(
            anthropic_custom_headers("claude-code", None),
            format!(
                "X-Client-Name: claude-code\n{LAUNCH_HEADER}: {}",
                launch_id()
            )
        );
    }

    #[test]
    fn json_headers_replace_case_variants() {
        let mut map = serde_json::Map::new();
        map.insert("x-client-name".into(), serde_json::json!("stale"));
        map.insert("x-tokevo-launch-id".into(), serde_json::json!("stale"));
        map.insert("X-Team".into(), serde_json::json!("keep"));
        set_json_headers(&mut map, "oh-my-pi");
        assert_eq!(map.len(), 3);
        assert_eq!(map["X-Team"], "keep");
        assert_eq!(map["X-Client-Name"], "oh-my-pi");
        assert_eq!(map[LAUNCH_HEADER], launch_id());
    }

    #[test]
    fn header_refs_keep_the_file_stable_and_the_name_unadmittable() {
        let mut map = serde_json::Map::new();
        map.insert("x-tokevo-launch-id".into(), serde_json::json!("stale"));
        map.insert("X-Team".into(), serde_json::json!("keep"));
        set_json_header_refs(&mut map, "oh-my-pi");
        assert_eq!(map.len(), 3);
        assert_eq!(map["X-Team"], "keep");
        assert_eq!(map["X-Client-Name"], "oh-my-pi");
        assert_eq!(map[LAUNCH_HEADER], LAUNCH_ENV);
        assert_eq!(
            launch_env(),
            (LAUNCH_ENV.to_string(), launch_id().to_string())
        );
        assert!(!LAUNCH_ENV.starts_with(|c: char| c.is_ascii_alphanumeric()));
    }

    #[test]
    fn exporter_env_follows_identity_and_declared_signals() {
        let config = TokevoConfig {
            api_endpoint: "https://api.example.test/".into(),
            api_key: "fixture-key".into(),
            user_id: Some("user/42".into()),
            ..Default::default()
        };
        let env = exporter_env(
            &config,
            "oh-my-pi",
            "http/protobuf",
            Signals {
                logs: true,
                metrics: false,
                traces: false,
            },
        );
        assert_eq!(
            env["OTEL_EXPORTER_OTLP_ENDPOINT"],
            "https://api.example.test/v1/telemetry/users/user%2F42"
        );
        assert_eq!(env["OTEL_EXPORTER_OTLP_PROTOCOL"], "http/protobuf");
        assert_eq!(env["OTEL_LOGS_EXPORTER"], "otlp");
        assert_eq!(env["OTEL_METRICS_EXPORTER"], "none");
        assert_eq!(env["OTEL_TRACES_EXPORTER"], "none");
        assert!(!env.contains_key("OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE"));
        assert_eq!(
            env["OTEL_EXPORTER_OTLP_HEADERS"],
            otlp_headers("fixture-key", "oh-my-pi")
        );
        assert!(env["OTEL_RESOURCE_ATTRIBUTES"]
            .ends_with(&format!("{LAUNCH_RESOURCE_ATTRIBUTE}={}", launch_id())));
        for key in env.keys() {
            assert!(exporter_env_keys().contains(key), "{key} is not owned");
        }
        let with_metrics = exporter_env(
            &config,
            "generic",
            "http/protobuf",
            Signals {
                logs: false,
                metrics: true,
                traces: false,
            },
        );
        assert_eq!(
            with_metrics["OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE"],
            "delta"
        );
        assert!(exporter_env_keys()
            .contains(&"OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE".to_string()));
        assert!(exporter_env(
            &TokevoConfig {
                user_id: None,
                ..config
            },
            "oh-my-pi",
            "http/protobuf",
            Signals {
                logs: true,
                metrics: true,
                traces: true,
            },
        )
        .is_empty());
    }

    fn strings(list: &[&str]) -> Vec<String> {
        list.iter().map(|s| s.to_string()).collect()
    }

    #[test]
    fn tags_normalise_like_the_server() {
        let (tags, dropped) = normalize_tags(&[
            " Exp-42 , team:Robotics",
            "exp-42",
            ",,",
            "-leading,has space,ünïcode,ok/path@v1.2_x",
        ]);
        assert_eq!(
            tags,
            strings(&["exp-42", "ok/path@v1.2_x", "team:robotics"])
        );
        assert_eq!(dropped, strings(&["-leading", "has space", "ünïcode"]));
        let long = "a".repeat(65);
        let (tags, dropped) = normalize_tags(&[long.as_str(), &"b".repeat(64)]);
        assert_eq!(tags, vec!["b".repeat(64)]);
        assert_eq!(dropped, vec![long]);
    }

    #[test]
    fn at_most_sixteen_tags_survive_and_the_rest_are_reported() {
        let many: Vec<String> = (0..20).map(|i| format!("t{i:02}")).collect();
        let (tags, dropped) = normalize_tags(&many);
        assert_eq!(tags.len(), MAX_TAGS);
        assert_eq!(tags[0], "t00");
        assert_eq!(dropped, strings(&["t16", "t17", "t18", "t19"]));
    }

    #[test]
    fn flag_beats_env_beats_config_and_warnings_name_the_source() {
        let config = strings(&["from-config"]);
        let (a, w) = resolve_attribution(&strings(&["b,a"]), None, Some("env"), None, &config);
        assert_eq!(a.tags, strings(&["a", "b"]));
        assert!(w.is_empty());
        let (a, _) = resolve_attribution(&[], None, Some("env-1, env-2"), None, &config);
        assert_eq!(a.tags, strings(&["env-1", "env-2"]));
        let (a, _) = resolve_attribution(&[], None, Some("  "), None, &config);
        assert_eq!(a.tags, strings(&["from-config"]));
        let (a, _) = resolve_attribution(&[], None, None, None, &[]);
        assert!(a.tags.is_empty());
        let (a, w) = resolve_attribution(&[], None, Some("ok,Bad Tag"), None, &[]);
        assert_eq!(a.tags, strings(&["ok"]));
        assert_eq!(w.len(), 1);
        assert!(w[0].contains("TOKEVO_TAG") && w[0].contains("Bad Tag"));
    }

    #[test]
    fn capture_flag_beats_env_and_a_bad_env_value_is_ignored_with_a_warning() {
        let (a, _) = resolve_attribution(&[], Some(CaptureMode::Off), None, Some("metadata"), &[]);
        assert_eq!(a.capture, Some(CaptureMode::Off));
        let (a, _) = resolve_attribution(&[], None, None, Some(" Metadata "), &[]);
        assert_eq!(a.capture, Some(CaptureMode::Metadata));
        let (a, w) = resolve_attribution(&[], None, None, Some("full"), &[]);
        assert_eq!(a.capture, None);
        assert!(w[0].contains("TOKEVO_CAPTURE=full"));
    }

    #[test]
    fn tags_and_capture_ride_on_every_shared_builder() {
        set_test_attribution(Attribution {
            tags: strings(&["exp-42", "team:ml"]),
            capture: Some(CaptureMode::Off),
        });
        assert_eq!(
            otlp_headers("k", "codex-cli"),
            format!(
                "x-api-key=k,X-Client-Name=codex-cli,{LAUNCH_HEADER}={},X-Tokevo-Tag=exp-42%2Cteam:ml,X-Tokevo-Capture=off",
                launch_id()
            )
        );
        assert_eq!(
            resource_attributes(Some("team.id=x,tokevo.tags=stale")),
            format!(
                "team.id=x,{LAUNCH_RESOURCE_ATTRIBUTE}={},tokevo.tags=exp-42;team:ml",
                launch_id()
            )
        );
        assert!(
            anthropic_custom_headers("claude-code", Some("x-tokevo-tag: stale"))
                .ends_with("\nX-Tokevo-Tag: exp-42,team:ml\nX-Tokevo-Capture: off")
        );
        let mut map = serde_json::Map::new();
        map.insert("x-tokevo-tag".into(), serde_json::json!("stale"));
        set_json_headers(&mut map, "droid");
        assert_eq!(map.len(), 4);
        assert_eq!(map[TAG_HEADER], "exp-42,team:ml");
        assert_eq!(map[CAPTURE_HEADER], "off");
        assert_eq!(
            merge_attribution_lines("X-Tokevo-Run-Id: r\nX-Tokevo-Tag: profile"),
            "X-Tokevo-Run-Id: r\nX-Tokevo-Tag: exp-42,team:ml\nX-Tokevo-Capture: off"
        );
    }

    #[test]
    fn a_profile_keeps_its_own_tag_when_the_run_has_none() {
        set_test_attribution(Attribution::default());
        assert_eq!(
            merge_attribution_lines("X-Tokevo-Run-Id: r\nX-Tokevo-Tag: profile"),
            "X-Tokevo-Run-Id: r\nX-Tokevo-Tag: profile"
        );
        assert!(attribution_headers().is_empty());
    }

    #[test]
    fn the_capture_notice_is_printed_only_when_the_org_captures() {
        let tagged = Attribution {
            tags: strings(&["a", "b"]),
            capture: None,
        };
        assert_eq!(capture_notice(false, &tagged), None);
        assert_eq!(
            capture_notice(true, &tagged).unwrap(),
            "● This organization records requests and responses sent through Tokevo. Tags: a, b · opt out with --no-capture"
        );
        assert_eq!(
            capture_notice(true, &Attribution::default()).unwrap(),
            "● This organization records requests and responses sent through Tokevo · opt out with --no-capture"
        );
        assert_eq!(
            capture_notice(
                true,
                &Attribution {
                    capture: Some(CaptureMode::Off),
                    ..tagged.clone()
                }
            )
            .unwrap(),
            "● Capture: off for this launch (--no-capture)"
        );
        assert!(capture_notice(
            true,
            &Attribution {
                capture: Some(CaptureMode::Metadata),
                ..tagged
            }
        )
        .unwrap()
        .ends_with("Capture: metadata only for this launch (--capture=metadata)"));
    }
}
