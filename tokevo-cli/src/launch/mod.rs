pub mod adapter;
pub mod agents;
pub mod args;
#[cfg(test)]
mod attribution_tests;
pub mod client_versions;
pub mod codex;
pub mod codex_app;
pub mod config_files;
pub mod cowork;
pub mod deepseek;
mod desktop;
pub mod droid;
pub mod external;
pub mod jan;
pub mod oh_my_pi;
pub mod preflight;
pub mod repo_tag;
pub mod slug;
pub mod telemetry;
pub mod timing;

use std::time::Duration;

use indexmap::IndexMap;
use serde_json::{Map, Value};

use crate::claude::advanced_mode::run_claude_advanced_mode;
use crate::claude::model_selection::run_claude_model_selection;
use crate::claude::pin::{
    ensure_claude_at_pinned_version, resolve_claude_pinned_version, ClaudePinStatus, EnsurePinOpts,
    PinAction, ResolvedClaudePin,
};
use crate::claude::runtime::{
    apply_prompt_capture, build_claude_env_plan, fetch_prompt_capture_enabled,
    get_agent_type_default_models, get_stored_claude_model_metadata, hydrate_claude_model_metadata,
    upsert_claude_model_metadata, ClaudeEnvPlan, ClaudeMode, VALID_AGENT_TYPES,
};

use crate::commands::auth::{reacquire_for_launch, AcquiredCredentials};
use crate::commands::update::{auto_update_for_unknown_launch, maybe_auto_update_before_launch};
use crate::config::{
    api_key_expiry_warning, load_tokevo_config, save_tokevo_config, saved_config_for_update,
    TokevoConfig,
};
use crate::launch::agents::{
    build_client_otel_env, ensure_pi_home_dir, normalize_api_endpoint, write_pi_models_json,
    write_pi_settings_json, PI_HOME_UNSET_ENV,
};
use crate::launch::args::{parse_launch_invocation, ClaudeLaunchOptions};
use crate::launch::preflight::{print_preflight, ClaudePinPreflight, PreflightInfo};
use crate::launch::slug::{
    match_model_slug, probe_tokevo_models, ModelsProbeResult, ModelsProbeStatus,
};
use crate::process::{ensure_agent_installed, ensure_agent_installed_with_version, spawn_agent};
use crate::skills::{install_tokevo_skill_for_claude, install_tokevo_skill_for_codex};
use crate::ui::logger::{
    log_error, log_info, log_step, log_step_quiet, log_steps_done, log_success, log_warning,
    set_debug_enabled, StepStatus,
};
use crate::ui::select::{opt, prompt_select, SelectConfig};

const MODELS_PROBE_TIMEOUT: Duration = Duration::from_secs(5);

const AUTH_ME_TIMEOUT: Duration = Duration::from_secs(5);

pub fn ensure_api_access_for_launch(config: TokevoConfig) -> (TokevoConfig, ModelsProbeResult) {
    let probe = probe_tokevo_models(&config.api_endpoint, &config.api_key, MODELS_PROBE_TIMEOUT);

    match probe.status {
        ModelsProbeStatus::Unreachable => {
            log_warning(&format!(
                "Tokevo API not reachable at {} — skipping API key check.",
                config.api_endpoint
            ));
            return (config, probe);
        }
        ModelsProbeStatus::Ok => {
            if let Some(warning) = api_key_expiry_warning(&config, chrono::Utc::now()) {
                log_warning(&warning);
            }
            return (config, probe);
        }
        ModelsProbeStatus::Unauthorized => {}
    }

    log_warning("Tokevo rejected the saved API key (expired or revoked).");

    if !std::io::IsTerminal::is_terminal(&std::io::stdin()) {
        log_info("Run `tokevo auth` to refresh credentials. Continuing with the saved key...");
        return (config, probe);
    }

    let choice = prompt_select(SelectConfig::new(
        "Re-authenticate now?",
        vec![
            opt("Yes — open browser login", "reauth"),
            opt("No — continue with the saved key", "continue"),
        ],
    ))
    .unwrap_or("continue");
    if choice != "reauth" {
        return (config, probe);
    }

    let _lock = match crate::organizations::lock() {
        Ok(lock) => lock,
        Err(e) => {
            log_warning(&e);
            return (config, probe);
        }
    };
    match reacquire_for_launch(&config) {
        Ok(creds) => {
            let mut refreshed = config;
            apply_credentials(&mut refreshed, &creds);

            let mut to_save = saved_config_for_update().unwrap_or_else(|| refreshed.clone());
            apply_credentials(&mut to_save, &creds);
            if let Err(err) = crate::organizations::remember(&mut to_save)
                .and_then(|()| save_tokevo_config(&to_save))
            {
                log_warning(&format!("Could not persist refreshed credentials: {err}"));
            } else {
                log_success("Credentials refreshed.");
            }
            let probe = probe_tokevo_models(
                &refreshed.api_endpoint,
                &refreshed.api_key,
                MODELS_PROBE_TIMEOUT,
            );
            (refreshed, probe)
        }
        Err(err) => {
            log_warning(&format!(
                "Re-authentication failed: {err}. Continuing with the saved key..."
            ));
            (config, probe)
        }
    }
}

pub(crate) fn apply_credentials(config: &mut TokevoConfig, creds: &AcquiredCredentials) {
    config.extra.insert(
        "organization_id".into(),
        serde_json::json!(creds.organization_id),
    );
    config.extra.remove("organization_name");
    config.api_endpoint = creds.api_url.clone();
    config.api_key = creds.api_key.clone();
    config.key_id = creds.key_id.clone();
    config.key_expires_at = creds.key_expires_at.clone();
    if let Some(user_id) = &creds.user_id {
        config.user_id = Some(user_id.clone());
    }
    if !creds.email.is_empty() {
        config.email = creds.email.clone();
    }
}

fn describe_pin_action(status: &ClaudePinStatus) -> String {
    match status.action {
        PinAction::Installed => format!("installed {}", status.pinned_version),
        PinAction::Reconciled => format!("reinstalled pinned {}", status.pinned_version),
        PinAction::Skipped => format!(
            "pin disabled — using {}",
            status
                .installed_version
                .clone()
                .unwrap_or_else(|| "current install".to_string())
        ),
        PinAction::Ok => format!("{} (already pinned)", status.pinned_version),
    }
}

fn compute_compact_threshold(plan: &ClaudeEnvPlan) -> Option<i64> {
    match (plan.context_window, plan.compact_pct) {
        (Some(window), Some(pct)) => Some((window as f64 * pct as f64 / 100.0).round() as i64),
        _ => None,
    }
}

#[allow(clippy::type_complexity)]
pub struct ClaudeLaunchDeps<'a> {
    pub select_routed_model: Box<dyn Fn(&TokevoConfig) -> Result<Option<String>, String> + 'a>,
    pub resolve_claude_pinned_version: Box<dyn Fn(Option<&str>) -> ResolvedClaudePin + 'a>,
    pub ensure_claude_at_pinned_version: Box<dyn Fn(&EnsurePinOpts) -> ClaudePinStatus + 'a>,
    pub spawn_agent: Box<dyn FnMut(&str, &[String], &IndexMap<String, String>, &[String]) + 'a>,
    pub load_tokevo_config: Box<dyn Fn() -> Result<TokevoConfig, String> + 'a>,
    pub run_claude_model_selection: Box<dyn Fn(&TokevoConfig) -> TokevoConfig + 'a>,
    pub run_claude_advanced_mode: Box<dyn Fn(ClaudeEnvPlan) -> ClaudeEnvPlan + 'a>,
    pub prepare_claude_settings:
        Box<dyn FnMut(&IndexMap<String, String>, &Map<String, Value>) + 'a>,
    pub build_claude_env_plan: Box<dyn Fn(ClaudeMode, Option<&TokevoConfig>) -> ClaudeEnvPlan + 'a>,
    pub fetch_prompt_capture_enabled: Box<dyn Fn(&TokevoConfig) -> bool + 'a>,
    pub hydrate_claude_model_metadata: Box<dyn Fn(&mut TokevoConfig, &[String]) -> bool + 'a>,
    pub save_tokevo_config: Box<dyn FnMut(&TokevoConfig) + 'a>,
    pub saved_config_for_update: Box<dyn Fn() -> Option<TokevoConfig> + 'a>,
    pub install_skill: Box<dyn Fn() + 'a>,
}

pub fn default_claude_launch_deps<'a>() -> ClaudeLaunchDeps<'a> {
    let settings = std::rc::Rc::new(std::cell::RefCell::new(Map::new()));
    let settings_for_prepare = settings.clone();
    ClaudeLaunchDeps {
        select_routed_model: Box::new(crate::claude::routing::select_launch_model),
        resolve_claude_pinned_version: Box::new(resolve_claude_pinned_version),
        ensure_claude_at_pinned_version: Box::new(ensure_claude_at_pinned_version),
        spawn_agent: Box::new(move |command, passthrough, env, unset| {
            let plan =
                crate::claude::settings::prepare(env, unset, &settings.borrow(), passthrough)
                    .unwrap_or_else(|e| exit_with(&e));
            let temporary = plan.temporary;
            spawn_agent(
                command,
                &plan.args,
                &plan.env,
                &plan.unset,
                Some(Box::new(move |_| drop(temporary))),
            )
        }),
        load_tokevo_config: Box::new(load_tokevo_config),
        run_claude_model_selection: Box::new(run_claude_model_selection),
        run_claude_advanced_mode: Box::new(|plan| {
            run_claude_advanced_mode(plan).unwrap_or_else(|err| {
                log_error(&format!("Advanced mode failed: {err}"));
                std::process::exit(1);
            })
        }),
        prepare_claude_settings: Box::new(move |env, top_level| {
            let mut value = top_level.clone();
            value.insert(
                "env".into(),
                Value::Object(
                    env.iter()
                        .map(|(k, v)| (k.clone(), Value::String(v.clone())))
                        .collect(),
                ),
            );
            *settings_for_prepare.borrow_mut() = value;
        }),
        build_claude_env_plan: Box::new(build_claude_env_plan),
        fetch_prompt_capture_enabled: Box::new(fetch_prompt_capture_enabled),
        hydrate_claude_model_metadata: Box::new(|config, models| {
            hydrate_claude_model_metadata(config, models, Duration::from_millis(2_500))
        }),
        save_tokevo_config: Box::new(|config| {
            if let Err(err) = save_tokevo_config(config) {
                log_warning(&format!("Could not save config: {err}"));
            }
        }),
        saved_config_for_update: Box::new(saved_config_for_update),
        install_skill: Box::new(install_tokevo_skill_for_claude),
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum FirstUsePick {
    NotNeeded,
    Ask,
    NoTerminal,
    NoCatalog,
}

impl FirstUsePick {
    fn warning(self) -> Option<&'static str> {
        match self {
            FirstUsePick::NotNeeded | FirstUsePick::Ask => None,
            FirstUsePick::NoTerminal => Some(
                "No default model is saved; launching without one. Pass --model <catalog-id>, or run it once in an interactive terminal to choose one.",
            ),
            FirstUsePick::NoCatalog => Some(
                "Could not read the model catalog to choose a default model; launching without one. Pass --model <catalog-id> to pick one.",
            ),
        }
    }
}

fn first_use_pick_decision(wanted: bool, catalog_ready: bool, tty: bool) -> FirstUsePick {
    match (wanted, catalog_ready, tty) {
        (false, _, _) => FirstUsePick::NotNeeded,
        (true, false, _) => FirstUsePick::NoCatalog,
        (true, true, false) => FirstUsePick::NoTerminal,
        (true, true, true) => FirstUsePick::Ask,
    }
}

const BUILTIN_TOOLS: [&str; 4] = ["claude", "codex", "opencode", "pi"];

pub fn tool_names() -> Vec<&'static str> {
    BUILTIN_TOOLS
        .into_iter()
        .chain(external::SUPPORTED)
        .collect()
}

const RENAMED_TOOLS: [(&str, &str); 1] = [("claude-cowork", "claude-desktop")];

fn canonical_tool(word: String) -> (String, Option<&'static str>) {
    match RENAMED_TOOLS.iter().find(|(old, _)| *old == word) {
        Some((old, new)) => (new.to_string(), Some(old)),
        None => (word, None),
    }
}

fn is_known_tool(tool: &str) -> bool {
    BUILTIN_TOOLS.contains(&tool) || external::supported(tool)
}

fn unknown_tool_message(word: &str) -> String {
    format!(
        "Unknown tool '{word}'. Tools: {}. To run Claude Code on a catalog model: tokevo launch claude --model <id>",
        tool_names().join(", ")
    )
}

fn reviewed_client(tool: Option<&str>) -> Option<&'static client_versions::ReviewedClient> {
    match tool? {
        "codex" => Some(&client_versions::CODEX_CLI),
        "codex-app" => Some(&client_versions::CODEX_APP),
        "claude-desktop" => Some(&client_versions::CLAUDE_DESKTOP),
        _ => None,
    }
}

fn needs_catalog_model(tool: &str) -> bool {
    matches!(tool, "codex" | "opencode" | "pi")
        || (external::supported(tool) && tool != "claude-desktop")
}

fn saved_default_in_catalog(saved: &str, models: &[crate::claude::runtime::ModelInfo]) -> bool {
    fn base(id: &str) -> String {
        let id = id.trim();
        let id = match id.rfind('[') {
            Some(at) if id.ends_with(']') => &id[..at],
            _ => id,
        };
        id.to_lowercase()
    }
    let saved = base(saved);
    models.iter().any(|model| base(&model.id) == saved)
}

fn codex_session_pick(
    tool: Option<&str>,
    model_given: bool,
    catalog_ready: bool,
    tty: bool,
    passthrough: &[String],
) -> bool {
    tool == Some("codex")
        && !model_given
        && catalog_ready
        && tty
        && !codex::names_model(passthrough)
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum StaleDefault {
    NotStale,
    Ask,
    Warn,
    Refuse,
}

fn stale_default_decision(
    tool: Option<&str>,
    model_given: bool,
    saved: Option<&str>,
    catalog: Option<&[crate::claude::runtime::ModelInfo]>,
    tty: bool,
    passthrough: &[String],
) -> StaleDefault {
    let codex = tool == Some("codex");
    let stale = !model_given
        && tool.is_some_and(needs_catalog_model)
        && !(codex && codex::names_model(passthrough))
        && saved
            .filter(|model| !model.trim().is_empty())
            .zip(catalog)
            .is_some_and(|(saved, models)| !saved_default_in_catalog(saved, models));
    match (stale, tty, codex) {
        (false, _, _) => StaleDefault::NotStale,
        (true, true, _) => StaleDefault::Ask,
        (true, false, true) => StaleDefault::Refuse,
        (true, false, false) => StaleDefault::Warn,
    }
}

#[derive(Debug, PartialEq, Eq)]
enum CodexModelProblem {
    Refuse(String),
    Warn(String),
}

fn codex_model_problem(
    launch_model: &str,
    passthrough: &[String],
    user_config: Option<&str>,
    models_probe: Option<&ModelsProbeResult>,
) -> Option<CodexModelProblem> {
    let probe = models_probe
        .filter(|probe| probe.status == ModelsProbeStatus::Ok && !probe.models.is_empty())?;
    let (model, source) = codex::requested_model(launch_model, passthrough, user_config)?;
    if saved_default_in_catalog(&model, &probe.models) {
        return None;
    }
    match source {
        codex::ModelSource::Launch => None,
        codex::ModelSource::ClientArgs => Some(CodexModelProblem::Warn(format!(
            "'{model}' (from the Codex arguments) is not in the model catalog — using it as-is."
        ))),
        codex::ModelSource::Profile(_) | codex::ModelSource::UserConfig => Some(
            CodexModelProblem::Refuse(codex::unlisted_model_message(&model, &source)),
        ),
    }
}

fn save_default_model(model: &str, launch_config: Option<&mut TokevoConfig>) {
    if let Some(config) = launch_config {
        config.default_model = model.to_string();
    }
    if crate::config::config_exists() {
        match crate::config::update_saved(|saved| saved.default_model = model.to_string()) {
            Ok(()) => log_success(&format!("Saved {model} as the default model")),
            Err(err) => log_warning(&format!("Could not save the default model: {err}")),
        }
    }
}

fn resolve_claude_launch_mode(opts: &ClaudeLaunchOptions) -> Result<ClaudeMode, String> {
    if opts.tokevo && opts.native {
        return Err("Choose only one Claude launch mode: Tokevo or native.".to_string());
    }
    if opts.native {
        if opts.model.is_some()
            || opts.model_picker
            || opts.model_selection
            || opts.advanced_mode
            || opts.agent_type.is_some()
        {
            return Err(
                "--model/--model-selection/--advanced-mode/--agent-type select a routed model via the Tokevo router — they cannot be combined with --native."
                    .to_string(),
            );
        }
        return Ok(ClaudeMode::Native);
    }
    if opts.model.is_some()
        || opts.model_selection
        || opts
            .agent_type
            .as_deref()
            .and_then(get_agent_type_default_models)
            .is_some()
    {
        Ok(ClaudeMode::TokevoModels)
    } else {
        Ok(ClaudeMode::Tokevo)
    }
}

fn claude_session_args(mode: ClaudeMode, passthrough: &[String]) -> Vec<String> {
    let explicit_model = passthrough
        .iter()
        .take_while(|arg| arg.as_str() != "--")
        .any(|arg| arg == "--model" || arg.starts_with("--model="));
    let mut args = Vec::new();
    if mode == ClaudeMode::Tokevo && !explicit_model {
        args.extend(["--model".to_string(), "default".to_string()]);
    }
    args.extend_from_slice(passthrough);
    args
}

pub fn launch_claude_tool(
    opts: &ClaudeLaunchOptions,
    passthrough_args: &[String],
    deps: &mut ClaudeLaunchDeps,
) -> Result<(), String> {
    let mut opts = opts.clone();
    let mut mode = resolve_claude_launch_mode(&opts)?;
    if mode != ClaudeMode::Native {
        crate::claude::settings::validate_args(passthrough_args)?;
    }
    log_step_quiet("Pin Claude Code version", StepStatus::Active);
    let skip_pin =
        opts.no_pin_claude || std::env::var("TOKEVO_SKIP_CLAUDE_PIN").as_deref() == Ok("1");
    if !skip_pin {
        std::env::set_var("DISABLE_AUTOUPDATER", "1");
    }
    let resolved_pin = (deps.resolve_claude_pinned_version)(opts.claude_version.as_deref());
    let pin_status = (deps.ensure_claude_at_pinned_version)(&EnsurePinOpts {
        pinned_version: resolved_pin.version.clone(),
        skip: skip_pin,
    });
    let claude_command = pin_status.command.clone();
    let claude_pin_preflight = ClaudePinPreflight {
        pinned_version: resolved_pin.version.clone(),
        installed_version: pin_status.installed_version.clone(),
        source: resolved_pin.source,
        skipped: skip_pin,
    };
    let pin_enforcement_env: IndexMap<String, String> = if skip_pin {
        IndexMap::new()
    } else {
        IndexMap::from([
            ("DISABLE_AUTOUPDATER".to_string(), "1".to_string()),
            ("DISABLE_UPDATES".to_string(), "1".to_string()),
        ])
    };
    let pin_line = format!(
        "Pin Claude Code version — {}",
        describe_pin_action(&pin_status)
    );
    if matches!(
        pin_status.action,
        PinAction::Installed | PinAction::Reconciled
    ) {
        log_step(&pin_line, StepStatus::Done);
    } else {
        log_step_quiet(&pin_line, StepStatus::Done);
    }

    if !opts.no_install_skills {
        (deps.install_skill)();
    }

    if let Some(agent_type) = &opts.agent_type {
        if !VALID_AGENT_TYPES.contains(&agent_type.as_str()) {
            log_steps_done();
            return Err(format!(
                "Invalid agent type: {agent_type}. Valid types: {}",
                VALID_AGENT_TYPES.join(", ")
            ));
        }
    }

    if mode == ClaudeMode::Native {
        log_step("Launch Claude Code (native auth)", StepStatus::Active);
        log_steps_done();
        print_preflight(&PreflightInfo {
            tokevo_mode: false,
            api_endpoint: None,
            model_label: None,
            subagent_model: None,
            claude_pin: Some(claude_pin_preflight),
            tags: Vec::new(),
        });
        let native_plan = (deps.build_claude_env_plan)(ClaudeMode::Native, None);
        let mut env = native_plan.env.clone();
        for (key, value) in &pin_enforcement_env {
            env.insert(key.clone(), value.clone());
        }
        (deps.spawn_agent)(
            &claude_command,
            passthrough_args,
            &env,
            &native_plan.unset_env,
        );
        return Ok(());
    }

    log_step_quiet("Load Tokevo configuration", StepStatus::Active);
    let base_config = match (deps.load_tokevo_config)() {
        Ok(config) => config,
        Err(err) => {
            log_steps_done();
            return Err(err);
        }
    };
    log_step_quiet("Load Tokevo configuration", StepStatus::Done);

    if mode == ClaudeMode::Tokevo {
        if let Some(model) = (deps.select_routed_model)(&base_config)? {
            opts.model = Some(model);
            mode = ClaudeMode::TokevoModels;
        }
    }

    let mut config = base_config.clone();

    if let Some(agent_type) = &opts.agent_type {
        if opts.model.is_none() {
            if let Some(defaults) = get_agent_type_default_models(agent_type) {
                config.default_model = defaults.default_model;
                config.opus_model = Some(defaults.opus_model);
                config.sonnet_model = Some(defaults.sonnet_model);
                config.haiku_model = Some(defaults.haiku_model);
                config.claude_subagent_model = Some(defaults.subagent_model);
            }
        }
    }

    if let Some(model) = &opts.model {
        config.default_model = model.clone();
        config.opus_model = Some(model.clone());
        config.sonnet_model = Some(model.clone());
        config.haiku_model = Some(model.clone());
        config.claude_subagent_model = Some(model.clone());
    }

    if let Some(model) = &opts.model {
        if get_stored_claude_model_metadata(&config, model)
            .and_then(|meta| meta.context_length)
            .is_none_or(|length| length <= 0)
        {
            log_step_quiet("Fetch model metadata", StepStatus::Active);
            let mut hydrated = config.clone();
            (deps.hydrate_claude_model_metadata)(&mut hydrated, std::slice::from_ref(model));
            let fetched_meta = get_stored_claude_model_metadata(&hydrated, model);
            if let Some(meta) = &fetched_meta {
                if let Some(mut persisted) = (deps.saved_config_for_update)() {
                    upsert_claude_model_metadata(&mut persisted, model, meta);
                    (deps.save_tokevo_config)(&persisted);
                }
            }
            config = hydrated;
            log_step(
                &match fetched_meta.and_then(|meta| meta.context_length) {
                    Some(length) => {
                        format!("Fetch model metadata — {length} token context")
                    }
                    None => "Fetch model metadata — context window unknown".to_string(),
                },
                StepStatus::Done,
            );
        }
    }

    if opts.model_selection && opts.model.is_none() {
        log_step("Select models interactively", StepStatus::Active);
        log_steps_done();
        config = (deps.run_claude_model_selection)(&config);
        log_step("Select models interactively", StepStatus::Done);
    }

    let model_label = if mode == ClaudeMode::TokevoModels {
        config.default_model.clone()
    } else if claude_session_args(mode, passthrough_args) == passthrough_args {
        "Explicit Claude Code model (passed through)".to_string()
    } else {
        "Claude Code default (saved selection reset for this session)".to_string()
    };
    log_step_quiet("Resolve Claude runtime", StepStatus::Active);
    let mut tokevo_plan = (deps.build_claude_env_plan)(mode, Some(&config));
    if mode == ClaudeMode::TokevoModels && tokevo_plan.models.is_none() {
        log_step_quiet("Resolve Claude runtime", StepStatus::Failed);
        log_steps_done();
        return Err("Could not resolve Claude runtime configuration.".to_string());
    }

    let prompt_capture = mode != ClaudeMode::Native
        && tokevo_plan.env.contains_key("CLAUDE_CODE_ENABLE_TELEMETRY")
        && (deps.fetch_prompt_capture_enabled)(&config);
    apply_prompt_capture(&mut tokevo_plan, prompt_capture);

    if opts.advanced_mode {
        log_step("Review advanced Claude settings", StepStatus::Active);
        log_steps_done();
        tokevo_plan = (deps.run_claude_advanced_mode)(tokevo_plan);
        log_step("Review advanced Claude settings", StepStatus::Done);
    }

    let compact_threshold = compute_compact_threshold(&tokevo_plan);
    let context_label = match tokevo_plan.context_window {
        Some(window) => format!("{window} tokens ({})", tokevo_plan.context_source.as_str()),
        None => "unknown".to_string(),
    };

    log_step_quiet("Resolve Claude runtime", StepStatus::Done);

    log_step_quiet("Prepare Claude Code session settings", StepStatus::Active);
    (deps.prepare_claude_settings)(
        &tokevo_plan.claude_settings_env,
        tokevo_plan.claude_settings.as_ref().unwrap_or(&Map::new()),
    );
    log_step_quiet("Prepare Claude Code session settings", StepStatus::Done);

    log_step("Launch Claude Code (Tokevo router)", StepStatus::Active);
    log_steps_done();
    print_preflight(&PreflightInfo {
        tokevo_mode: true,
        api_endpoint: Some(config.api_endpoint.clone()),
        model_label: Some(model_label),
        subagent_model: None,
        claude_pin: Some(claude_pin_preflight),
        tags: telemetry::attribution().tags,
    });
    if prompt_capture {
        log_info(telemetry::PROMPT_CAPTURE_NOTICE);
    }
    if mode == ClaudeMode::TokevoModels {
        log_info(&format!("  Context:   {context_label}"));
        log_info(&match (compact_threshold, tokevo_plan.compact_pct) {
            (Some(threshold), _) => format!(
                "  Compact:   {threshold} tokens ({}%)",
                tokevo_plan.compact_pct.unwrap_or_default()
            ),
            (None, Some(pct)) => format!("  Compact:   {pct}% (no stored context window)"),
            (None, None) => "  Compact:   disabled".to_string(),
        });
    }
    let mut env = tokevo_plan.env.clone();
    for (key, value) in &pin_enforcement_env {
        env.insert(key.clone(), value.clone());
    }
    (deps.spawn_agent)(
        &claude_command,
        &claude_session_args(mode, passthrough_args),
        &env,
        &tokevo_plan.unset_env,
    );
    Ok(())
}

fn resolve_tokevo_user_id(config: &TokevoConfig) -> Result<String, String> {
    if let Some(user_id) = config
        .user_id
        .as_deref()
        .map(str::trim)
        .filter(|id| !id.is_empty())
    {
        return Ok(user_id.to_string());
    }
    let response = timing::phase("auth/me", || {
        crate::http::shared_get_raw(&auth_me_url(config), &config.api_key, AUTH_ME_TIMEOUT)
    })?;
    let user_id = match response.get("id") {
        Some(Value::String(id)) if !id.trim().is_empty() => id.trim().to_string(),
        Some(Value::Number(id)) => id.to_string(),
        _ => return Err("Tokevo did not return a user ID from /auth/me".to_string()),
    };
    timing::phase("config write (user id)", || {
        cache_resolved_user_id(config, &user_id)
    });
    Ok(user_id)
}

fn auth_me_url(config: &TokevoConfig) -> String {
    format!("{}/auth/me", normalize_api_endpoint(&config.api_endpoint))
}

fn has_user_id(config: &TokevoConfig) -> bool {
    config
        .user_id
        .as_deref()
        .is_some_and(|id| !id.trim().is_empty())
}

fn resolves_identity(tool: Option<&str>) -> bool {
    matches!(
        tool,
        Some(
            "codex"
                | "pi"
                | "opencode"
                | "copilot"
                | "codex-app"
                | "claude-desktop"
                | "oh-my-pi"
                | "jan-agent"
        )
    )
}

fn probed_agent(tool: Option<&str>) -> Option<adapter::AgentName> {
    use adapter::AgentName;
    Some(match tool? {
        "codex" => AgentName::Codex,
        "pi" => AgentName::Pi,
        "opencode" => AgentName::Opencode,
        "droid" => AgentName::Droid,
        "deepseek-harness" => AgentName::Deepseek,
        "copilot" => AgentName::Copilot,
        _ => return None,
    })
}

fn cache_resolved_user_id(config: &TokevoConfig, user_id: &str) {
    let Ok(_lock) = crate::organizations::lock() else {
        return;
    };
    if let Some(mut saved) = saved_config_for_update() {
        if saved.api_key != config.api_key || saved.api_endpoint != config.api_endpoint {
            return;
        }
        saved.user_id = Some(user_id.to_string());
        if let Err(err) = save_tokevo_config(&saved) {
            log_warning(&format!("Could not cache the Tokevo user id: {err}"));
        }
    }
}

fn prompt_capture_for(config: &TokevoConfig) -> bool {
    let identified = config
        .user_id
        .as_deref()
        .is_some_and(|id| !id.trim().is_empty());
    let enabled = identified && fetch_prompt_capture_enabled(config);
    if enabled {
        log_info(telemetry::PROMPT_CAPTURE_NOTICE);
    }
    enabled
}

fn ensure_telemetry_identity(config: &mut TokevoConfig) {
    if config
        .user_id
        .as_deref()
        .is_none_or(|id| id.trim().is_empty())
    {
        match resolve_tokevo_user_id(config) {
            Ok(id) => config.user_id = Some(id),
            Err(_) => log_warning("Client telemetry unavailable: no user identity. Server API metering is unaffected."),
        }
    }
}

fn exit_with(message: &str) -> ! {
    log_error(message);
    std::process::exit(1);
}

fn load_config_or_exit() -> TokevoConfig {
    match load_tokevo_config() {
        Ok(config) => config,
        Err(err) => exit_with(&err),
    }
}

fn is_tty() -> bool {
    std::io::IsTerminal::is_terminal(&std::io::stdin())
}

fn auto_repair_enabled() -> bool {
    std::env::var("TOKEVO_AUTO_RECONCILE")
        .is_ok_and(|value| matches!(value.trim(), "1" | "true" | "yes"))
}

struct Repair<'a> {
    detail: &'a str,
    question: &'a str,
    accept: &'a str,
    done: &'a str,
    remedy: &'a str,
}

impl Repair<'_> {
    fn resolve(self, fix: impl FnOnce() -> Result<(), String>) {
        log_warning(self.detail);
        let accepted = if auto_repair_enabled() {
            log_info("TOKEVO_AUTO_RECONCILE is set; repairing without asking.");
            true
        } else if is_tty() {
            prompt_select(SelectConfig::new(
                self.question,
                vec![
                    opt(self.accept, true),
                    opt("No — leave every file untouched and exit", false),
                ],
            ))
            .unwrap_or(false)
        } else {
            exit_with(&format!(
                "{}\nNo terminal to ask at. Run `{}` to repair it and continue.",
                self.detail, self.remedy
            ));
        };
        if !accepted {
            exit_with(&format!(
                "Left every file untouched. Run `{}` when you are ready.",
                self.remedy
            ));
        }
        if let Err(error) = fix() {
            exit_with(&error);
        }
        log_success(self.done);
    }
}

fn resolve_model_reference(
    input: &str,
    strict: bool,
    models_probe: Option<&ModelsProbeResult>,
    default_model: Option<&str>,
) -> String {
    if let Some(probe) =
        models_probe.filter(|p| p.status == ModelsProbeStatus::Ok && !p.models.is_empty())
    {
        let result = match_model_slug(input, &probe.models);
        if let Some(matched) = result.matched {
            return matched;
        }
        if result.candidates.len() > 1 {
            if is_tty() {
                let default_idx = default_model
                    .and_then(|model| result.candidates.iter().position(|id| id == model))
                    .unwrap_or(0);
                let options = result
                    .candidates
                    .iter()
                    .map(|id| opt(id.clone(), id.clone()))
                    .collect();
                return prompt_select(SelectConfig {
                    default_index: default_idx,
                    ..SelectConfig::new(
                        format!("'{input}' matches several models — pick one"),
                        options,
                    )
                })
                .unwrap_or_else(|_| std::process::exit(1));
            }
            exit_with(&format!(
                "'{input}' is ambiguous. Matching models: {}",
                result.candidates.join(", ")
            ));
        }
        if strict {
            log_error(&format!("Unknown model '{input}'"));
            println!();
            println!("  {}", crate::ui::style::bold("Models:"));
            for model in &probe.models {
                println!("    {}", crate::ui::style::cyan(&model.id));
            }
            std::process::exit(1);
        }
        log_warning(&format!(
            "'{input}' is not in the model catalog — using it as-is."
        ));
        return input.to_string();
    }
    log_warning(&format!(
        "Could not verify '{input}' against the model catalog — using it as-is."
    ));
    input.to_string()
}

fn prefetch_launch_reads(
    tool: Option<&str>,
    routes_to_claude: bool,
    opts: &ClaudeLaunchOptions,
    config: &TokevoConfig,
) {
    if routes_to_claude
        && opts
            .claude_version
            .as_deref()
            .is_none_or(|v| v.trim().is_empty())
        && std::env::var("TOKEVO_CLAUDE_VERSION")
            .ok()
            .is_none_or(|v| v.trim().is_empty())
    {
        crate::claude::pin::prefetch_manifest();
    }
    crate::launch::slug::prefetch_models_listing(
        &config.api_endpoint,
        &config.api_key,
        MODELS_PROBE_TIMEOUT,
    );
    crate::claude::runtime::prefetch_prompt_capture_enabled(config);
    if resolves_identity(tool) && !has_user_id(config) {
        crate::http::prefetch_get_raw(auth_me_url(config), &config.api_key, AUTH_ME_TIMEOUT);
    }
    if let Some(agent) = probed_agent(tool) {
        crate::process::prefetch_command_probe(adapter::agent_install(agent).bin);
    }
}

fn launch_claude_or_exit(opts: &ClaudeLaunchOptions, passthrough: &[String]) -> ! {
    let mut deps = default_claude_launch_deps();
    match launch_claude_tool(opts, passthrough, &mut deps) {
        Ok(()) => std::process::exit(0),
        Err(message) => exit_with(&message),
    }
}

pub fn run(raw_args: &[String]) -> ! {
    timing::start();
    let mut full_args = vec!["launch".to_string()];
    full_args.extend(raw_args.iter().cloned());

    let (tool, parsed) = parse_launch_invocation(raw_args);
    let tool = tool.map(|word| {
        let (tool, former) = canonical_tool(word);
        if let Some(former) = former {
            eprintln!("Note: `tokevo launch {former}` is now `tokevo launch {tool}`.");
        }
        tool
    });

    if tool.is_none()
        && parsed
            .passthrough_args
            .iter()
            .any(|arg| arg == "-h" || arg == "--help")
    {
        print!("{}", crate::cli::render_launch_help());
        std::process::exit(0);
    }

    if !parsed.errors.is_empty() {
        for message in &parsed.errors {
            log_error(message);
        }
        std::process::exit(1);
    }

    if let Some(name @ ("cline" | "goose")) = tool.as_deref() {
        exit_with(&format!(
            "{name} is no longer supported by Tokevo. Run tokevo launch --help for supported agents."
        ));
    }
    if let Some(word) = tool.as_deref().filter(|word| !is_known_tool(word)) {
        auto_update_for_unknown_launch(&full_args);
        exit_with(&unknown_tool_message(word));
    }

    let mut launch_opts = parsed.launch_options;
    let passthrough_args = parsed.passthrough_args;
    set_debug_enabled(launch_opts.debug);

    if tool.as_deref().is_some_and(|t| t != "claude")
        && (launch_opts.native
            || launch_opts.advanced_mode
            || launch_opts.model_selection
            || launch_opts.agent_type.is_some()
            || launch_opts.claude_version.is_some()
            || launch_opts.no_pin_claude)
    {
        exit_with("Claude-specific options are not supported for this agent. Use --model and pass client options after --.");
    }

    let loaded_config = timing::phase("config load", load_tokevo_config);
    let attribution = timing::phase("attribution", || {
        telemetry::init_attribution(
            &launch_opts.tags,
            launch_opts.capture,
            loaded_config.as_ref().ok(),
        )
    });

    if tool.as_deref() == Some("jan-agent") {
        jan::classify(&passthrough_args).unwrap_or_else(|e| exit_with(&e));
    }

    if tool.as_deref() == Some("claude-desktop")
        && (launch_opts.model.is_some() || launch_opts.model_picker)
    {
        exit_with("Claude Desktop discovers models from Tokevo /v1/models. Omit --model and select a model in Claude's picker.");
    }

    if matches!(tool.as_deref(), Some("codex-app" | "claude-desktop"))
        && !passthrough_args.is_empty()
        && passthrough_args != ["--restore"]
    {
        if tool.as_deref() == Some("claude-desktop") {
            exit_with("Claude Desktop accepts --check and --restore; native CLI flags belong to Claude Code");
        }
        exit_with(
            "Codex App accepts --model, --check and --restore; other flags belong to Codex CLI",
        );
    }

    let routes_to_claude = tool.as_deref().is_none_or(|tool| tool == "claude");
    if routes_to_claude && !launch_opts.native {
        crate::claude::settings::validate_args(&passthrough_args).unwrap_or_else(|e| exit_with(&e));
    }

    if launch_opts.check {
        if tool.is_none()
            && launch_opts.model.is_none()
            && !launch_opts.model_picker
            && !launch_opts.model_selection
            && !launch_opts.advanced_mode
        {
            exit_with("Specify a tool or --model for offline inspection.");
        }
        if let Some(agent_type) = &launch_opts.agent_type {
            if !VALID_AGENT_TYPES.contains(&agent_type.as_str()) {
                exit_with(&format!("Invalid agent type: {agent_type}"));
            }
        }
        if tool.as_deref() == Some("claude") || tool.is_none() {
            resolve_claude_launch_mode(&launch_opts).unwrap_or_else(|e| exit_with(&e));
        }
        let native = tool.as_deref() == Some("claude") && launch_opts.native;
        let config = if native {
            None
        } else {
            Some(loaded_config.clone().unwrap_or_else(|err| exit_with(&err)))
        };
        let model = if tool.as_deref() == Some("claude-desktop") {
            Some("Discovered from Tokevo /v1/models; select in Claude".into())
        } else {
            launch_opts
                .model
                .clone()
                .or_else(|| config.as_ref().map(|c| c.default_model.clone()))
        };
        print_preflight(&PreflightInfo {
            tokevo_mode: !native,
            api_endpoint: config.as_ref().map(|c| c.api_endpoint.clone()),
            model_label: model,
            subagent_model: None,
            claude_pin: None,
            tags: attribution.tags.clone(),
        });
        if (tool.as_deref() == Some("claude") || tool.is_none())
            && !launch_opts.no_pin_claude
            && std::env::var("TOKEVO_SKIP_CLAUDE_PIN").as_deref() != Ok("1")
        {
            let env_pin = std::env::var("TOKEVO_CLAUDE_VERSION").ok();
            let pin = launch_opts
                .claude_version
                .as_deref()
                .filter(|s| !s.trim().is_empty())
                .or(env_pin.as_deref().filter(|s| !s.trim().is_empty()))
                .unwrap_or(crate::version::CLAUDE_CODE_PINNED_VERSION);
            log_info(&format!("Claude local pin: {pin}; installed version and server manifest not queried (offline)."));
        }
        if let Some(client) = reviewed_client(tool.as_deref()) {
            log_info(&format!(
                "  Client:    {}",
                client_versions::check_line(client)
            ));
        }
        log_info("Local configuration only; no API, installation, settings writes or agent launch performed.");
        std::process::exit(0);
    }
    if tool.as_deref() == Some("codex-app") && passthrough_args == ["--restore"] {
        let settings = codex::config_home().join("config.toml");
        if let Err(error) = codex_app::restore(&settings) {
            Repair {
                detail: &error,
                question: "Remove the Tokevo Codex settings anyway?",
                accept: "Yes — hand the settings back to your saved baseline",
                done: "Codex configuration recovered from your saved baseline.",
                remedy: "TOKEVO_AUTO_RECONCILE=1 tokevo launch codex-app --restore",
            }
            .resolve(|| codex_app::force_restore(&settings));
            std::process::exit(0);
        }
        log_success("Original Codex configuration restored. Reopen the app to apply it.");
        std::process::exit(0);
    }
    if tool.as_deref() == Some("claude-desktop") && passthrough_args == ["--restore"] {
        let (normal, third) = cowork::data_roots().unwrap_or_else(|e| exit_with(&e));
        if let Err(error) = cowork::restore(&normal, &third) {
            Repair {
                detail: &error,
                question: "Remove the Tokevo Claude Desktop settings anyway?",
                accept: "Yes — hand the files back to your saved baseline",
                done: "Claude desktop configuration recovered from your saved baseline.",
                remedy: "TOKEVO_AUTO_RECONCILE=1 tokevo launch claude-desktop --restore",
            }
            .resolve(|| cowork::force_restore(&normal, &third));
            std::process::exit(0);
        }
        log_success("Original Claude desktop configuration restored. Reopen the app to apply it.");
        std::process::exit(0);
    }
    let native_claude = tool.as_deref() == Some("claude") && launch_opts.native;
    let api_config = loaded_config.as_ref().ok().filter(|_| !native_claude);
    if let Some(config) = api_config {
        prefetch_launch_reads(tool.as_deref(), routes_to_claude, &launch_opts, config);
    }
    timing::phase("self-update check", || {
        maybe_auto_update_before_launch(&full_args)
    });

    let mut models_probe: Option<ModelsProbeResult> = None;
    let mut probed_config: Option<TokevoConfig> = None;
    if let Some(config) = api_config.cloned() {
        let (config, probe) =
            timing::phase("models catalog", || ensure_api_access_for_launch(config));
        crate::organizations::display(&config);
        if tool.as_deref().is_some_and(|t| t != "claude") && !attribution.tags.is_empty() {
            log_info(&format!("  Tags:      {}", attribution.tags_label()));
        }
        let features = timing::phase("org features", || {
            crate::claude::runtime::fetch_org_features(&config)
        });
        if let Some(notice) = telemetry::capture_notice(features.data_capture, &attribution) {
            eprintln!("{notice}");
        }
        probed_config = Some(config);
        models_probe = Some(probe);
    }
    let default_model = probed_config
        .as_ref()
        .map(|config| config.default_model.clone());

    let wants_first_use_pick = launch_opts.model.is_none()
        && !launch_opts.model_picker
        && default_model
            .as_deref()
            .is_some_and(|model| model.trim().is_empty())
        && tool.as_deref().is_some_and(needs_catalog_model);
    let catalog_ready = models_probe
        .as_ref()
        .is_some_and(|probe| probe.status == ModelsProbeStatus::Ok && !probe.models.is_empty());
    let first_use = first_use_pick_decision(wants_first_use_pick, catalog_ready, is_tty());
    if let Some(warning) = first_use.warning() {
        log_warning(warning);
    }
    let stale_default = stale_default_decision(
        tool.as_deref(),
        launch_opts.model.is_some() || launch_opts.model_picker,
        default_model.as_deref(),
        models_probe
            .as_ref()
            .filter(|_| catalog_ready)
            .map(|probe| probe.models.as_slice()),
        is_tty(),
        &passthrough_args,
    );
    let saved = default_model.as_deref().unwrap_or_default();
    match stale_default {
        StaleDefault::NotStale => {}
        StaleDefault::Ask => log_warning(&format!(
            "Your default model '{saved}' is not in the model catalog; choose another."
        )),
        StaleDefault::Refuse => exit_with(&codex::unlisted_model_message(
            saved,
            &codex::ModelSource::Launch,
        )),
        StaleDefault::Warn => log_warning(&format!(
            "Your default model '{saved}' is not in the model catalog; launching with it anyway. \
             Pass --model <catalog-id>, or run once in a terminal to choose a new default."
        )),
    }
    let first_use_pick = first_use == FirstUsePick::Ask || stale_default == StaleDefault::Ask;
    if first_use_pick
        || codex_session_pick(
            tool.as_deref(),
            launch_opts.model.is_some(),
            catalog_ready,
            is_tty(),
            &passthrough_args,
        )
    {
        launch_opts.model_picker = true;
    }

    if launch_opts.model_picker && launch_opts.model.is_none() {
        let usable = models_probe
            .as_ref()
            .filter(|probe| probe.status == ModelsProbeStatus::Ok && !probe.models.is_empty());
        let Some(probe) = usable else {
            exit_with("Could not fetch the model catalog to pick from. Pass a model explicitly: --model <catalog-id>.");
        };
        if !is_tty() {
            exit_with("--model without a value needs an interactive terminal. Pass a model explicitly: --model <catalog-id>.");
        }
        let saved = default_model.as_deref().unwrap_or("");
        let (options, default_idx) =
            crate::claude::model_picker::picker_options(&probe.models, saved, |model| {
                (model.id == saved).then(|| "(saved default)".to_string())
            });
        let title = if first_use_pick {
            "Choose a default model (saved for next time)"
        } else {
            "Select a model (Tokevo router)"
        };
        let picked = prompt_select(SelectConfig {
            default_index: default_idx.unwrap_or(0),
            ..SelectConfig::new(title, options)
        })
        .unwrap_or_else(|_| std::process::exit(1));
        if first_use_pick {
            save_default_model(&picked, probed_config.as_mut());
        }
        launch_opts.model = Some(picked);
    } else if tool.as_deref() != Some("codex-app") {
        if let Some(model) = launch_opts.model.clone() {
            launch_opts.model = Some(resolve_model_reference(
                &model,
                false,
                models_probe.as_ref(),
                default_model.as_deref(),
            ));
        }
    }

    let Some(tool) = tool else {
        if launch_opts.model.is_some() || launch_opts.model_selection || launch_opts.advanced_mode {
            launch_claude_or_exit(&launch_opts, &passthrough_args);
        }
        exit_with("Specify an agent: tokevo launch <agent> [--model <id>] (see tokevo launch --help), or `tokevo launch --model` to pick a model for Claude Code.");
    };

    match tool.as_str() {
        "claude" => launch_claude_or_exit(&launch_opts, &passthrough_args),

        "codex" => {
            let mut config = probed_config.unwrap_or_else(load_config_or_exit);
            ensure_telemetry_identity(&mut config);
            let install = adapter::agent_install(adapter::AgentName::Codex);
            let (command, probed) = timing::phase("client install check", || {
                ensure_agent_installed_with_version(
                    install.pkg,
                    &[install.bin],
                    Some(install.version),
                )
            });
            let installed = timing::phase("client version probe", || match probed {
                Some(output) => client_versions::parse_codex_cli_version(&output),
                None => client_versions::codex_cli_version(&command),
            });
            client_versions::log(&client_versions::CODEX_CLI, installed.as_deref());
            let model = launch_opts
                .model
                .as_deref()
                .unwrap_or(&config.default_model);
            let prompt_capture = timing::phase("prompt capture", || prompt_capture_for(&config));
            let context_window = models_probe
                .as_ref()
                .and_then(|probe| codex::catalog_context_window(&probe.models, model));
            let user_config = timing::phase("client config read", || {
                std::fs::read_to_string(codex::config_home().join("config.toml")).ok()
            });
            if let Some(message) = codex_model_problem(
                model,
                &passthrough_args,
                user_config.as_deref(),
                models_probe.as_ref(),
            ) {
                match message {
                    CodexModelProblem::Refuse(message) => exit_with(&message),
                    CodexModelProblem::Warn(message) => log_warning(&message),
                }
            }
            let (args, env, unset) = codex::launch_plan(
                &config,
                model,
                &passthrough_args,
                prompt_capture,
                context_window,
                user_config.as_deref(),
            );
            if !launch_opts.no_install_skills {
                timing::phase("skill install", || {
                    install_tokevo_skill_for_codex(&codex::config_home())
                });
            }
            spawn_agent(&command, &args, &env, &unset, None)
        }

        "pi" => {
            let mut config = probed_config.unwrap_or_else(load_config_or_exit);
            ensure_telemetry_identity(&mut config);
            let pi_model = launch_opts
                .model
                .clone()
                .unwrap_or_else(|| config.default_model.clone());
            if pi_model.trim().is_empty() {
                exit_with("Select a Pi model with --model or configure a default model");
            }
            let install = adapter::agent_install(adapter::AgentName::Pi);
            let pi_command =
                ensure_agent_installed(install.pkg, &[install.bin], Some(install.version));
            let configure = || -> Result<std::path::PathBuf, String> {
                let pi_home = ensure_pi_home_dir().map_err(|err| err.to_string())?;
                let tokevo_base_url =
                    format!("{}/v1/", normalize_api_endpoint(&config.api_endpoint));
                write_pi_models_json(&pi_home, &tokevo_base_url, &pi_model)?;
                write_pi_settings_json(&pi_home, "tokevo", &pi_model)?;
                Ok(pi_home)
            };
            match configure() {
                Ok(pi_home) => {
                    log_success(&format!(
                        "Wrote Pi config: {}",
                        pi_home.join("models.json").display()
                    ));
                    log_success(&format!(
                        "Wrote Pi settings: {}",
                        pi_home.join("settings.json").display()
                    ));
                }
                Err(message) => {
                    log_step("Configure Pi", StepStatus::Failed);
                    log_steps_done();
                    exit_with(&format!("Failed to configure Pi: {message}"));
                }
            }

            log_step("Launch Pi (Tokevo router)", StepStatus::Active);
            log_steps_done();
            let mut env_pairs: Vec<(String, String)> =
                build_client_otel_env(&config, "pi").into_iter().collect();
            env_pairs.push(("TOKEVO_API_KEY".to_string(), config.api_key.clone()));
            let unset: Vec<String> = PI_HOME_UNSET_ENV.iter().map(|k| k.to_string()).collect();
            spawn_agent(&pi_command, &passthrough_args, &env_pairs, &unset, None)
        }

        "opencode" => {
            let mut config = probed_config.unwrap_or_else(load_config_or_exit);
            ensure_telemetry_identity(&mut config);
            let opencode_model = launch_opts
                .model
                .clone()
                .unwrap_or_else(|| config.default_model.clone());
            let inline = std::env::var("OPENCODE_CONFIG_CONTENT").ok();
            let opencode_config = agents::merge_opencode_launch_config(
                inline.as_deref(),
                &config.api_endpoint,
                &opencode_model,
            )
            .unwrap_or_else(|err| exit_with(&err));
            let install = adapter::agent_install(adapter::AgentName::Opencode);
            let opencode_command =
                ensure_agent_installed(install.pkg, &[install.bin], Some(install.version));

            log_step("Launch Opencode (Tokevo router)", StepStatus::Active);
            log_steps_done();
            let mut env_pairs = vec![
                ("TOKEVO_API_KEY".to_string(), config.api_key.clone()),
                (
                    "OPENCODE_CONFIG_CONTENT".to_string(),
                    opencode_config.to_string(),
                ),
            ];
            env_pairs.extend(agents::build_opencode_otel_env(&config));
            let unset: Vec<String> = telemetry::exporter_env_keys()
                .into_iter()
                .filter(|key| !env_pairs.iter().any(|(set, _)| set == key))
                .collect();
            spawn_agent(
                &opencode_command,
                &passthrough_args,
                &env_pairs,
                &unset,
                None,
            )
        }

        name if external::supported(name) => {
            if name == "codex-app" {
                let input = launch_opts
                    .model
                    .as_deref()
                    .or(default_model.as_deref())
                    .unwrap_or("");
                if input.trim().is_empty() {
                    exit_with("Select a model with --model <catalog-id>");
                }
                launch_opts.model = Some(resolve_model_reference(
                    input,
                    true,
                    models_probe.as_ref(),
                    default_model.as_deref(),
                ));
            }
            let mut config = probed_config.unwrap_or_else(load_config_or_exit);
            let exports_telemetry = matches!(
                name,
                "copilot" | "codex-app" | "claude-desktop" | "oh-my-pi" | "jan-agent"
            );
            if exports_telemetry {
                ensure_telemetry_identity(&mut config);
            }
            let model = launch_opts
                .model
                .as_deref()
                .unwrap_or(&config.default_model);
            let prompt_capture = matches!(
                name,
                "copilot" | "codex-app" | "claude-desktop" | "jan-agent"
            ) && prompt_capture_for(&config);
            if name == "codex-app" {
                let context_window = models_probe
                    .as_ref()
                    .and_then(|probe| codex::catalog_context_window(&probe.models, model));
                codex_app::launch(
                    &config,
                    model,
                    &passthrough_args,
                    prompt_capture,
                    context_window,
                );
            }
            external::launch(name, &config, model, &passthrough_args, prompt_capture)
        }

        other => exit_with(&unknown_tool_message(other)),
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn ordinary_launch_uses_selected_catalog_model_for_every_tier() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        deps.select_routed_model = Box::new(|_| Ok(Some("vendor/chosen".into())));
        deps.build_claude_env_plan = Box::new(|mode, config| {
            assert_eq!(mode, ClaudeMode::TokevoModels);
            let config = config.unwrap();
            assert_eq!(config.default_model, "vendor/chosen");
            for tier in [
                &config.opus_model,
                &config.sonnet_model,
                &config.haiku_model,
                &config.claude_subagent_model,
            ] {
                assert_eq!(tier.as_deref(), Some("vendor/chosen"));
            }
            stub_plan(mode)
        });
        deps.save_tokevo_config =
            Box::new(|_| panic!("launch selection must not overwrite defaults"));
        let opts = ClaudeLaunchOptions {
            no_pin_claude: true,
            ..Default::default()
        };
        launch_claude_tool(&opts, &[], &mut deps).unwrap();
        assert_eq!(spy.spawns.borrow().len(), 1);
        assert!(opts.model.is_none());
    }

    #[test]
    fn desktop_model_resolution_uses_the_catalog_id() {
        let probe = ModelsProbeResult {
            status: ModelsProbeStatus::Ok,
            models: vec![crate::claude::runtime::ModelInfo {
                id: "openai/example-model".into(),
                owned_by: Some("openai".into()),
                ..Default::default()
            }],
        };
        for input in ["example-model", "openai/example-model"] {
            assert_eq!(
                resolve_model_reference(input, true, Some(&probe), Some(input)),
                "openai/example-model"
            );
        }
    }

    #[test]
    fn claude_model_flag_still_resolves_ids_short_forms_and_family_prefixes() {
        let model = |id: &str| crate::claude::runtime::ModelInfo {
            id: id.into(),
            ..Default::default()
        };
        let probe = ModelsProbeResult {
            status: ModelsProbeStatus::Ok,
            models: vec![model("minimaxai/minimax-m2.7"), model("qwen/qwen3-coder")],
        };
        for input in [
            "minimaxai/minimax-m2.7",
            "minimax-m2.7",
            "minimax",
            "MiniMax",
        ] {
            assert_eq!(
                resolve_model_reference(input, false, Some(&probe), None),
                "minimaxai/minimax-m2.7",
                "{input}"
            );
        }
    }

    #[test]
    fn the_tool_list_has_one_source_and_excludes_models_and_retired_agents() {
        let tools = tool_names();
        assert_eq!(
            tools,
            [
                "claude",
                "codex",
                "opencode",
                "pi",
                "copilot",
                "deepseek-harness",
                "droid",
                "oh-my-pi",
                "codex-app",
                "claude-desktop",
                "jan-agent",
            ]
        );
        for tool in &tools {
            assert!(is_known_tool(tool), "{tool}");
        }
        for word in [
            "minimax",
            "minimaxai/minimax-m2.7",
            "cline",
            "goose",
            "Claude",
            "jan",
        ] {
            assert!(!is_known_tool(word), "{word}");
        }
    }

    #[test]
    fn a_renamed_tool_resolves_to_its_current_name() {
        assert_eq!(
            canonical_tool("claude-cowork".into()),
            ("claude-desktop".to_string(), Some("claude-cowork"))
        );
        assert_eq!(
            canonical_tool("claude-desktop".into()),
            ("claude-desktop".to_string(), None)
        );
        for (old, new) in RENAMED_TOOLS {
            assert!(!is_known_tool(old), "{old} is listed only by its new name");
            assert!(is_known_tool(new), "{new}");
        }
    }

    #[test]
    fn the_unknown_tool_error_lists_the_tools_and_the_model_flag() {
        assert_eq!(
            unknown_tool_message("minimax"),
            "Unknown tool 'minimax'. Tools: claude, codex, opencode, pi, copilot, deepseek-harness, droid, oh-my-pi, codex-app, claude-desktop, jan-agent. To run Claude Code on a catalog model: tokevo launch claude --model <id>"
        );
    }

    #[test]
    fn identity_cache_requires_the_same_saved_credential_and_endpoint() {
        let _home = crate::config::tests::isolated_home();
        let saved = TokevoConfig {
            api_key: "saved-key".into(),
            api_endpoint: "https://saved.example.test".into(),
            user_id: Some("saved-user".into()),
            default_model: "preferred-model".into(),
            ..Default::default()
        };
        for effective in [
            TokevoConfig {
                api_key: "override-key".into(),
                ..saved.clone()
            },
            TokevoConfig {
                api_endpoint: "https://override.example.test".into(),
                ..saved.clone()
            },
        ] {
            save_tokevo_config(&saved).unwrap();
            cache_resolved_user_id(&effective, "override-user");
            let after = saved_config_for_update().unwrap();
            assert_eq!(after.user_id, saved.user_id);
            assert_eq!(after.api_key, saved.api_key);
            assert_eq!(after.api_endpoint, saved.api_endpoint);
        }
        cache_resolved_user_id(&saved, "resolved-user");
        let after = saved_config_for_update().unwrap();
        assert_eq!(after.user_id.as_deref(), Some("resolved-user"));
        assert_eq!(after.default_model, saved.default_model);

        let replacement = TokevoConfig {
            api_key: "new-login".into(),
            ..saved.clone()
        };
        save_tokevo_config(&replacement).unwrap();
        cache_resolved_user_id(&saved, "stale-result");
        assert_eq!(
            saved_config_for_update().unwrap().user_id,
            replacement.user_id
        );
    }

    use super::*;

    #[test]
    fn a_missing_default_never_blocks_a_launch() {
        use FirstUsePick::*;
        assert_eq!(first_use_pick_decision(false, false, false), NotNeeded);
        assert_eq!(first_use_pick_decision(false, true, true), NotNeeded);
        assert_eq!(first_use_pick_decision(true, true, true), Ask);
        assert_eq!(first_use_pick_decision(true, true, false), NoTerminal);
        assert_eq!(
            first_use_pick_decision(true, false, true),
            NoCatalog,
            "an unreadable catalog launches, it does not exit"
        );
        assert_eq!(first_use_pick_decision(true, false, false), NoCatalog);
        assert!(Ask.warning().is_none() && NotNeeded.warning().is_none());
        assert!(NoTerminal
            .warning()
            .unwrap()
            .contains("--model <catalog-id>"));
        assert!(NoCatalog
            .warning()
            .unwrap()
            .contains("launching without one"));
    }

    #[test]
    fn a_saved_default_is_checked_against_the_catalog_up_to_its_context_suffix() {
        let models: Vec<crate::claude::runtime::ModelInfo> =
            ["anthropic/claude-opus-5-5[1m]", "tokevo/auto"]
                .iter()
                .map(|id| crate::claude::runtime::ModelInfo {
                    id: id.to_string(),
                    ..Default::default()
                })
                .collect();
        assert!(saved_default_in_catalog(
            "anthropic/claude-opus-5-5[1m]",
            &models
        ));
        assert!(saved_default_in_catalog(
            "anthropic/claude-opus-5-5",
            &models
        ));
        assert!(saved_default_in_catalog("Tokevo/Auto", &models));
        assert!(saved_default_in_catalog("tokevo/auto[1m]", &models));
        assert!(!saved_default_in_catalog(
            "anthropic/claude-opus-5",
            &models
        ));
        assert!(!saved_default_in_catalog(
            "anthropic/claude-opus-5[1m]",
            &models
        ));
    }

    #[test]
    fn codex_lists_the_catalog_for_each_interactive_session() {
        let none: Vec<String> = Vec::new();
        assert!(codex_session_pick(Some("codex"), false, true, true, &none));
        assert!(!codex_session_pick(Some("codex"), true, true, true, &none));
        assert!(!codex_session_pick(
            Some("codex"),
            false,
            false,
            true,
            &none
        ));
        assert!(!codex_session_pick(
            Some("codex"),
            false,
            true,
            false,
            &none
        ));
        assert!(!codex_session_pick(Some("pi"), false, true, true, &none));
        for pass in [
            &["-m", "x"][..],
            &["-c", "model=x"],
            &["resume", "--model=x"],
        ] {
            let pass: Vec<String> = pass.iter().map(|a| a.to_string()).collect();
            assert!(!codex_session_pick(Some("codex"), false, true, true, &pass));
        }
        let resume: Vec<String> = vec!["resume".into(), "--last".into()];
        assert!(codex_session_pick(
            Some("codex"),
            false,
            true,
            true,
            &resume
        ));
    }

    #[test]
    fn a_stale_saved_default_is_checked_only_when_the_agent_sends_it() {
        let catalog = vec![crate::claude::runtime::ModelInfo {
            id: "vendor/live".into(),
            ..Default::default()
        }];
        let decide = |tool: &str, given: bool, saved: &str, tty: bool, pass: &[&str]| {
            let pass: Vec<String> = pass.iter().map(|a| a.to_string()).collect();
            stale_default_decision(Some(tool), given, Some(saved), Some(&catalog), tty, &pass)
        };
        assert_eq!(
            decide("codex", false, "retired", true, &[]),
            StaleDefault::Ask
        );
        assert_eq!(decide("pi", false, "retired", true, &[]), StaleDefault::Ask);
        assert_eq!(
            decide("codex", false, "retired", false, &[]),
            StaleDefault::Refuse
        );
        assert_eq!(
            decide("pi", false, "retired", false, &[]),
            StaleDefault::Warn
        );
        for (saved, given) in [("vendor/live[1m]", false), ("", false), ("retired", true)] {
            assert_eq!(
                decide("codex", given, saved, false, &[]),
                StaleDefault::NotStale
            );
        }
        assert_eq!(
            decide("claude", false, "retired", false, &[]),
            StaleDefault::NotStale
        );
        for pass in [
            &["-m", "vendor/live"][..],
            &["-c", "model=vendor/live"],
            &["resume", "--model=vendor/live"],
        ] {
            for tty in [false, true] {
                assert_eq!(
                    decide("codex", false, "retired", tty, pass),
                    StaleDefault::NotStale
                );
            }
        }
        assert_eq!(
            decide("codex", false, "retired", false, &["resume", "--last"]),
            StaleDefault::Refuse
        );
        let none: Vec<String> = Vec::new();
        assert_eq!(
            stale_default_decision(Some("codex"), false, Some("retired"), None, false, &none),
            StaleDefault::NotStale
        );
    }

    #[test]
    fn codex_refuses_a_retired_model_inherited_from_its_own_settings() {
        let probe = ModelsProbeResult {
            status: ModelsProbeStatus::Ok,
            models: vec![crate::claude::runtime::ModelInfo {
                id: "vendor/live".into(),
                ..Default::default()
            }],
        };
        let check = |launch: &str, pass: &[&str], user: &str| {
            let pass: Vec<String> = pass.iter().map(|a| a.to_string()).collect();
            codex_model_problem(launch, &pass, Some(user), Some(&probe))
        };
        let stale = "model = \"tokevo-1-preview\"\n";
        assert!(matches!(
            check("", &[], stale),
            Some(CodexModelProblem::Refuse(message)) if message.contains("tokevo-1-preview")
        ));
        assert_eq!(check("vendor/live", &[], stale), None);
        assert_eq!(check("", &[], "model = \"vendor/live\"\n"), None);
        let profile = "profile = \"a.b\"\n[profiles.\"a.b\"]\nmodel = \"tokevo-1-preview\"\n";
        assert!(matches!(
            check("vendor/live", &[], profile),
            Some(CodexModelProblem::Refuse(_))
        ));
        assert!(matches!(
            check("vendor/live", &["-m", "old"], ""),
            Some(CodexModelProblem::Warn(_))
        ));
        let pass: Vec<String> = Vec::new();
        assert_eq!(codex_model_problem("", &pass, Some(stale), None), None);
    }

    #[test]
    fn first_use_pick_applies_to_agents_that_send_a_catalog_model() {
        for tool in [
            "codex",
            "opencode",
            "pi",
            "copilot",
            "codex-app",
            "droid",
            "oh-my-pi",
            "deepseek-harness",
            "jan-agent",
        ] {
            assert!(
                needs_catalog_model(tool),
                "{tool} falls back to the saved default"
            );
        }
        for tool in ["claude", "claude-desktop", "unknown-tool"] {
            assert!(!needs_catalog_model(tool), "{tool} picks for itself");
        }
    }
    use crate::claude::pin::PinSource;
    use crate::claude::runtime::ClaudeContextSource;
    use std::cell::RefCell;

    #[test]
    fn routing_probe_failure_stops_before_settings_or_spawn() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        deps.select_routed_model = Box::new(|_| Err("native routing unavailable".into()));
        let err = launch_claude_tool(&ClaudeLaunchOptions::default(), &[], &mut deps).unwrap_err();
        assert_eq!(err, "native routing unavailable");
        assert!(spy.spawns.borrow().is_empty());
        assert_eq!(*spy.settings_writes.borrow(), 0);
    }

    #[test]
    fn explicit_catalog_and_native_auth_launches_do_not_require_native_routing() {
        for opts in [
            ClaudeLaunchOptions {
                model: Some("catalog/chosen".into()),
                ..Default::default()
            },
            ClaudeLaunchOptions {
                native: true,
                ..Default::default()
            },
        ] {
            let spy = Spy::new();
            let mut deps = make_deps(&spy, opts.native, false);
            deps.select_routed_model = Box::new(|_| {
                panic!("explicit catalog/native auth must bypass the native-routing gate")
            });
            launch_claude_tool(&opts, &[], &mut deps).unwrap();
            assert_eq!(spy.spawns.borrow().len(), 1);
        }
    }

    fn base_config() -> TokevoConfig {
        TokevoConfig {
            api_endpoint: "https://gateway.example.com".to_string(),
            api_key: "tok_test_key".to_string(),
            default_model: "minimaxai/minimax-m2.7".to_string(),
            email: "user@example.com".to_string(),
            logging_enabled: true,
            created_at: crate::config::now_iso(),
            ..Default::default()
        }
    }

    fn stub_plan(mode: ClaudeMode) -> ClaudeEnvPlan {
        ClaudeEnvPlan {
            mode,
            env: IndexMap::new(),
            claude_settings_env: IndexMap::new(),
            unset_env: Vec::new(),
            models: Some(crate::claude::runtime::ClaudeResolvedModels {
                default_model: "minimaxai/minimax-m2.7".to_string(),
                opus_model: "minimaxai/minimax-m2.7".to_string(),
                sonnet_model: "minimaxai/minimax-m2.7".to_string(),
                haiku_model: "minimaxai/minimax-m2.7".to_string(),
                subagent_model: "minimaxai/minimax-m2.7".to_string(),
            }),
            context_window: Some(200_000),
            compact_pct: Some(80),
            context_source: ClaudeContextSource::Builtin,
            claude_settings: None,
        }
    }

    struct Spy {
        #[allow(clippy::type_complexity)]
        spawns: RefCell<Vec<(String, Vec<String>, IndexMap<String, String>, Vec<String>)>>,
        loads: RefCell<usize>,
        settings_writes: RefCell<usize>,
        planned_modes: RefCell<Vec<ClaudeMode>>,
        planned_models: RefCell<Vec<String>>,
        advanced_calls: RefCell<usize>,
    }

    impl Spy {
        fn new() -> Spy {
            Spy {
                spawns: RefCell::new(Vec::new()),
                loads: RefCell::new(0),
                settings_writes: RefCell::new(0),
                planned_modes: RefCell::new(Vec::new()),
                planned_models: RefCell::new(Vec::new()),
                advanced_calls: RefCell::new(0),
            }
        }
    }

    fn make_deps<'a>(spy: &'a Spy, native_only: bool, advanced: bool) -> ClaudeLaunchDeps<'a> {
        ClaudeLaunchDeps {
            select_routed_model: Box::new(|_| Ok(None)),
            resolve_claude_pinned_version: Box::new(|_| ResolvedClaudePin {
                version: "2.1.153".to_string(),
                source: PinSource::Default,
            }),
            ensure_claude_at_pinned_version: Box::new(|opts| ClaudePinStatus {
                command: "claude".to_string(),
                pinned_version: opts.pinned_version.clone(),
                installed_version: Some("2.1.153".to_string()),
                action: PinAction::Ok,
            }),
            spawn_agent: Box::new(move |command, args, env, unset| {
                spy.spawns.borrow_mut().push((
                    command.to_string(),
                    args.to_vec(),
                    env.clone(),
                    unset.to_vec(),
                ));
            }),
            load_tokevo_config: Box::new(move || {
                *spy.loads.borrow_mut() += 1;
                Ok(base_config())
            }),
            run_claude_model_selection: Box::new(|config| config.clone()),
            run_claude_advanced_mode: Box::new(move |plan| {
                *spy.advanced_calls.borrow_mut() += 1;
                if !advanced {
                    return plan;
                }
                let mut env = plan.env.clone();
                env.shift_remove("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC");
                env.shift_remove("CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS");
                env.insert("API_TIMEOUT_MS".to_string(), "6000000".to_string());
                let mut settings_env = plan.claude_settings_env.clone();
                settings_env.insert(
                    "CLAUDE_CODE_ATTRIBUTION_HEADER".to_string(),
                    "1".to_string(),
                );
                let mut unset = plan.unset_env.clone();
                unset.push("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC".to_string());
                unset.push("CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS".to_string());
                ClaudeEnvPlan {
                    env,
                    claude_settings_env: settings_env,
                    unset_env: unset,
                    compact_pct: None,
                    context_source: ClaudeContextSource::Override,
                    ..plan
                }
            }),
            prepare_claude_settings: Box::new(move |settings_env, _top| {
                *spy.settings_writes.borrow_mut() += 1;
                if advanced {
                    assert_eq!(settings_env["CLAUDE_CODE_ATTRIBUTION_HEADER"], "1");
                }
                if native_only {
                    panic!("Claude settings should not be written for --native");
                }
            }),
            build_claude_env_plan: Box::new(move |mode, config| {
                spy.planned_modes.borrow_mut().push(mode);
                if native_only && mode == ClaudeMode::Tokevo {
                    panic!("Tokevo plan should not be built for --native");
                }
                if let Some(config) = config {
                    spy.planned_models
                        .borrow_mut()
                        .push(config.default_model.clone());
                }
                if mode == ClaudeMode::Native {
                    let mut plan = stub_plan(ClaudeMode::Native);
                    plan.models = None;
                    plan.context_window = None;
                    plan.compact_pct = None;
                    plan.context_source = ClaudeContextSource::None;
                    plan.unset_env = vec!["ANTHROPIC_BASE_URL".to_string()];
                    plan
                } else if advanced {
                    let mut plan = stub_plan(ClaudeMode::Tokevo);
                    plan.env = IndexMap::from([
                        (
                            "ANTHROPIC_BASE_URL".to_string(),
                            "https://gateway.example.com".to_string(),
                        ),
                        ("API_TIMEOUT_MS".to_string(), "3000000".to_string()),
                        (
                            "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC".to_string(),
                            "1".to_string(),
                        ),
                        (
                            "CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS".to_string(),
                            "1".to_string(),
                        ),
                    ]);
                    plan.claude_settings_env = IndexMap::from([(
                        "CLAUDE_CODE_ATTRIBUTION_HEADER".to_string(),
                        "0".to_string(),
                    )]);
                    plan
                } else {
                    stub_plan(ClaudeMode::Tokevo)
                }
            }),
            fetch_prompt_capture_enabled: Box::new(|_| false),
            hydrate_claude_model_metadata: Box::new(|_, _| false),
            save_tokevo_config: Box::new(|_| {}),
            saved_config_for_update: Box::new(|| Some(base_config())),
            install_skill: Box::new(|| {}),
        }
    }

    #[test]
    fn native_never_falls_through_into_tokevo_mode() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, true, false);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                native: true,
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();

        assert_eq!(spy.spawns.borrow().len(), 1);
        assert_eq!(*spy.loads.borrow(), 0);
        assert_eq!(*spy.planned_modes.borrow(), vec![ClaudeMode::Native]);
    }

    #[test]
    fn real_runtime_only_pins_models_for_explicit_catalog_launches() {
        for (opts, expected_model) in [
            (ClaudeLaunchOptions::default(), None),
            (
                ClaudeLaunchOptions {
                    tokevo: true,
                    ..Default::default()
                },
                None,
            ),
            (
                ClaudeLaunchOptions {
                    advanced_mode: true,
                    ..Default::default()
                },
                None,
            ),
            (
                ClaudeLaunchOptions {
                    agent_type: Some("claude".to_string()),
                    ..Default::default()
                },
                None,
            ),
            (
                ClaudeLaunchOptions {
                    model: Some("qwen/qwen3.6-35b-a3b".to_string()),
                    ..Default::default()
                },
                Some("qwen/qwen3.6-35b-a3b"),
            ),
            (
                ClaudeLaunchOptions {
                    model_selection: true,
                    ..Default::default()
                },
                Some("minimaxai/minimax-m2.7"),
            ),
            (
                ClaudeLaunchOptions {
                    agent_type: Some("minimax".to_string()),
                    ..Default::default()
                },
                Some("minimaxai/minimax-m2.7"),
            ),
            (
                ClaudeLaunchOptions {
                    agent_type: Some("claude".to_string()),
                    model: Some("custom/model".to_string()),
                    ..Default::default()
                },
                Some("custom/model"),
            ),
        ] {
            let spy = Spy::new();
            let mut deps = make_deps(&spy, false, false);
            deps.build_claude_env_plan = Box::new(build_claude_env_plan);
            let passthrough = vec!["--model".to_string(), "sonnet".to_string()];
            launch_claude_tool(&opts, &passthrough, &mut deps).unwrap();
            let spawns = spy.spawns.borrow();
            let (_, args, env, unset) = &spawns[0];
            assert_eq!(args, &passthrough);
            assert_eq!(env["ANTHROPIC_BASE_URL"], base_config().api_endpoint);
            assert_eq!(env["ANTHROPIC_AUTH_TOKEN"], base_config().api_key);
            assert!(!env.contains_key("ANTHROPIC_API_KEY"));
            assert!(unset.iter().any(|key| key == "ANTHROPIC_API_KEY"));
            for key in crate::claude::runtime::TOKEVO_CLAUDE_MODEL_ENV_KEYS {
                assert_eq!(
                    env.get(key).map(String::as_str),
                    expected_model,
                    "{opts:?}: {key}"
                );
                assert_eq!(unset.iter().any(|k| k == key), expected_model.is_none());
            }
        }
    }

    #[test]
    fn rehydrates_a_cached_row_that_has_no_context_window() {
        use crate::config::ClaudeModelMetadata;
        let model = "anthropic/claude-example";
        let stale = ClaudeModelMetadata {
            context_length: None,
            supports_tools: Some(false),
            validated_at: Some("2026-09-14T14:18:29.983Z".to_string()),
            source: Some("api".to_string()),
        };
        let seeded = || {
            let mut config = base_config();
            config.set_model_metadata(model, &stale);
            config
        };
        let hydrate_calls = RefCell::new(Vec::<String>::new());
        let saved = RefCell::new(None::<TokevoConfig>);
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        deps.load_tokevo_config = Box::new(move || Ok(seeded()));
        deps.saved_config_for_update = Box::new(move || Some(seeded()));
        deps.hydrate_claude_model_metadata = Box::new(|config, models| {
            hydrate_calls.borrow_mut().extend(models.iter().cloned());
            config.set_model_metadata(
                models[0].as_str(),
                &ClaudeModelMetadata {
                    context_length: Some(1_000_000),
                    supports_tools: Some(false),
                    validated_at: Some(crate::config::now_iso()),
                    source: Some("api".to_string()),
                },
            );
            true
        });
        deps.save_tokevo_config = Box::new(|config| {
            *saved.borrow_mut() = Some(config.clone());
        });
        deps.build_claude_env_plan = Box::new(build_claude_env_plan);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                model: Some(model.to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();
        assert_eq!(hydrate_calls.borrow().as_slice(), [model.to_string()]);
        let saved = saved.borrow();
        let persisted = saved
            .as_ref()
            .expect("the refreshed window is written back to the saved config")
            .model_metadata_for(model)
            .expect("the model keeps a row");
        assert_eq!(persisted.context_length, Some(1_000_000));
        let spawns = spy.spawns.borrow();
        let (_, _, env, _) = &spawns[0];
        assert_eq!(env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"], "1000000");
    }

    #[test]
    fn hydrates_a_known_anthropic_id_that_has_no_stored_row() {
        use crate::config::ClaudeModelMetadata;
        let model = "anthropic/claude-opus-5";
        assert!(
            crate::claude::runtime::get_known_claude_model_metadata(model).is_some(),
            "the test needs an id the built-in default covers"
        );
        let hydrate_calls = RefCell::new(0usize);
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        deps.hydrate_claude_model_metadata = Box::new(|config, models| {
            *hydrate_calls.borrow_mut() += 1;
            config.set_model_metadata(
                models[0].as_str(),
                &ClaudeModelMetadata {
                    context_length: Some(1_000_000),
                    supports_tools: None,
                    validated_at: Some(crate::config::now_iso()),
                    source: Some("api".to_string()),
                },
            );
            true
        });
        deps.build_claude_env_plan = Box::new(build_claude_env_plan);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                model: Some(model.to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();
        assert_eq!(*hydrate_calls.borrow(), 1);
        let spawns = spy.spawns.borrow();
        let (_, _, env, _) = &spawns[0];
        assert_eq!(env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"], "1000000");
    }

    #[test]
    fn a_failed_fetch_for_a_known_anthropic_id_still_pins_the_builtin_window() {
        let model = "anthropic/claude-opus-5";
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        deps.hydrate_claude_model_metadata = Box::new(|_, _| false);
        deps.build_claude_env_plan = Box::new(build_claude_env_plan);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                model: Some(model.to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();
        let spawns = spy.spawns.borrow();
        let (_, _, env, _) = &spawns[0];
        assert_eq!(
            env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"],
            crate::claude::runtime::DEFAULT_ANTHROPIC_CONTEXT_WINDOW.to_string()
        );
    }

    #[test]
    fn does_not_rehydrate_a_cached_row_that_has_a_context_window() {
        use crate::config::ClaudeModelMetadata;
        let model = "anthropic/claude-example";
        let hydrate_calls = RefCell::new(0usize);
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        deps.load_tokevo_config = Box::new(move || {
            let mut config = base_config();
            config.set_model_metadata(
                model,
                &ClaudeModelMetadata {
                    context_length: Some(1_000_000),
                    supports_tools: None,
                    validated_at: Some(crate::config::now_iso()),
                    source: Some("api".to_string()),
                },
            );
            Ok(config)
        });
        deps.hydrate_claude_model_metadata = Box::new(|_, _| {
            *hydrate_calls.borrow_mut() += 1;
            false
        });
        launch_claude_tool(
            &ClaudeLaunchOptions {
                model: Some(model.to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();
        assert_eq!(*hydrate_calls.borrow(), 0);
    }

    #[test]
    fn defaults_to_tokevo_router_mode() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        launch_claude_tool(&ClaudeLaunchOptions::default(), &[], &mut deps).unwrap();
        assert_eq!(
            spy.planned_modes.borrow().last().copied(),
            Some(ClaudeMode::Tokevo)
        );
        assert_eq!(spy.spawns.borrow()[0].1, ["--model", "default"]);
    }

    #[test]
    fn pool_session_reset_preserves_explicit_choices_and_other_modes() {
        let resume = vec!["--resume".to_string(), "session-id".to_string()];
        assert_eq!(
            claude_session_args(ClaudeMode::Tokevo, &resume),
            ["--model", "default", "--resume", "session-id"]
        );
        for args in [
            vec!["--model".to_string(), "haiku".to_string()],
            vec!["--model=haiku".to_string()],
        ] {
            assert_eq!(claude_session_args(ClaudeMode::Tokevo, &args), args);
        }
        for mode in [ClaudeMode::Native, ClaudeMode::TokevoModels] {
            assert_eq!(claude_session_args(mode, &resume), resume);
        }
        let prompt = vec!["--".to_string(), "--model=fable".to_string()];
        assert_eq!(
            claude_session_args(ClaudeMode::Tokevo, &prompt),
            ["--model", "default", "--", "--model=fable"]
        );
    }

    #[test]
    fn freezes_claude_codes_self_update_when_the_pin_is_enforced() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                model: Some("minimaxai/minimax-m2.7".to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();
        let spawns = spy.spawns.borrow();
        let (_, _, env, _) = &spawns[0];
        assert_eq!(
            env.get("DISABLE_AUTOUPDATER").map(String::as_str),
            Some("1")
        );
        assert_eq!(env.get("DISABLE_UPDATES").map(String::as_str), Some("1"));
    }

    #[test]
    fn leaves_claude_code_updates_alone_when_pin_enforcement_is_skipped() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                model: Some("minimaxai/minimax-m2.7".to_string()),
                no_pin_claude: true,
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();
        let spawns = spy.spawns.borrow();
        let (_, _, env, _) = &spawns[0];
        assert!(!env.contains_key("DISABLE_AUTOUPDATER"));
        assert!(!env.contains_key("DISABLE_UPDATES"));
    }

    #[test]
    fn model_flag_pins_every_tier_through_the_tokevo_router() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                model: Some("qwen/qwen3.6-35b-a3b".to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap();
        assert_eq!(
            spy.planned_models.borrow().last().map(String::as_str),
            Some("qwen/qwen3.6-35b-a3b")
        );
    }

    #[test]
    fn applies_advanced_mode_overrides_before_launching() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, true);
        launch_claude_tool(
            &ClaudeLaunchOptions {
                advanced_mode: true,
                ..Default::default()
            },
            &["--resume".to_string()],
            &mut deps,
        )
        .unwrap();

        assert_eq!(*spy.advanced_calls.borrow(), 1);
        assert_eq!(*spy.settings_writes.borrow(), 1);
        let spawns = spy.spawns.borrow();
        assert_eq!(spawns.len(), 1);
        let (command, spawn_args, env, unset) = &spawns[0];
        assert_eq!(command, "claude");
        assert_eq!(
            spawn_args,
            &vec![
                "--model".to_string(),
                "default".to_string(),
                "--resume".to_string()
            ]
        );
        assert_eq!(
            env.get("API_TIMEOUT_MS").map(String::as_str),
            Some("6000000")
        );
        assert!(!env.contains_key("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"));
        assert!(!env.contains_key("CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS"));
        assert!(unset
            .iter()
            .any(|k| k == "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"));
        assert!(unset
            .iter()
            .any(|k| k == "CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS"));
    }

    #[test]
    fn rejects_conflicting_mode_and_agent_type_combinations() {
        let spy = Spy::new();
        let mut deps = make_deps(&spy, false, false);
        let err = launch_claude_tool(
            &ClaudeLaunchOptions {
                native: true,
                tokevo: true,
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap_err();
        assert!(err.contains("only one Claude launch mode"));

        let err = launch_claude_tool(
            &ClaudeLaunchOptions {
                native: true,
                model: Some("m".to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap_err();
        assert!(err.contains("cannot be combined with --native"));

        let err = launch_claude_tool(
            &ClaudeLaunchOptions {
                agent_type: Some("bogus".to_string()),
                ..Default::default()
            },
            &[],
            &mut deps,
        )
        .unwrap_err();
        assert!(err.contains("Invalid agent type: bogus"));
    }
}
