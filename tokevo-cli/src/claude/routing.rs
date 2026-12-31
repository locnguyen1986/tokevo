use std::time::Duration;

use crate::config::TokevoConfig;
use crate::launch::slug::fetch_models_listing;

fn probe_native_routing(
    config: &TokevoConfig,
) -> Result<Option<Vec<super::runtime::ModelInfo>>, String> {
    let shared = fetch_models_listing(
        &config.api_endpoint,
        &config.api_key,
        Duration::from_secs(5),
    );
    let response = shared.as_ref().as_ref().map_err(|_| {
        "Could not verify native Claude routing. Check the Tokevo endpoint and retry.".to_string()
    })?;
    if !response.ok() {
        return Err(format!("Could not verify native Claude routing (HTTP {}). Check connectivity and run `tokevo auth` if the key was rejected.", response.status));
    }
    if response
        .headers
        .get("x-tokevo-native-claude-routing")
        .map(String::as_str)
        != Some("configured")
    {
        return Ok(Some(crate::launch::slug::parse_models(
            &response.json_or_empty(),
        )));
    }
    Ok(None)
}

pub fn ensure_native_routing(config: &TokevoConfig) -> Result<(), String> {
    match probe_native_routing(config)? {
        None => Ok(()),
        Some(_) => Err("This server has not enabled native Claude routing. Select a catalog model explicitly with --model <catalog-id> or in the orchestrator profile.".into()),
    }
}

pub fn select_launch_model(config: &TokevoConfig) -> Result<Option<String>, String> {
    select_launch_model_with(config, |models, default| {
        use crate::ui::select::{prompt_select, SelectConfig};
        use std::io::IsTerminal;
        if crate::commands::run::inside() {
            return default_for_run(models, default);
        }
        if !std::io::stdin().is_terminal() {
            return Err(format!("Select a Tokevo catalog model: {} launch claude --model <catalog-id>. Run in an interactive terminal to choose from the catalog.", crate::band::current().cli_name()));
        }
        crate::ui::logger::log_steps_done();
        crate::ui::logger::log_info("Choose a Tokevo model for this Claude Code session.");
        let (options, default_index) =
            super::model_picker::picker_options(models, default, |model| {
                (model.id == default).then(|| "(saved default)".to_string())
            });
        prompt_select(SelectConfig {
            default_index: default_index.unwrap_or(0),
            ..SelectConfig::new("Select a Tokevo model", options)
        })
        .map_err(|_| "Model selection cancelled; Claude Code was not launched.".to_string())
    })
}

fn default_for_run(models: &[super::runtime::ModelInfo], default: &str) -> Result<String, String> {
    models
        .iter()
        .find(|m| m.id == default)
        .map(|m| m.id.clone())
        .ok_or_else(|| {
            "Claude Code needs a model from your Tokevo catalog. Give the run one: tokevo run --model <catalog-id> -- <command>".into()
        })
}

fn select_launch_model_with(
    config: &TokevoConfig,
    select: impl FnOnce(&[super::runtime::ModelInfo], &str) -> Result<String, String>,
) -> Result<Option<String>, String> {
    let Some(models) = probe_native_routing(config)? else {
        return Ok(None);
    };
    if models.is_empty() {
        return Err("No Tokevo catalog models are available for this account. Ask an administrator to make a model available, then retry.".into());
    }
    let model = select(&models, &config.default_model)?;
    if !models.iter().any(|m| m.id == model) {
        return Err(
            "The selected model is not in the Tokevo catalog; retry model selection.".into(),
        );
    }
    Ok(Some(model))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::{json, serve};

    #[test]
    fn unconfigured_launch_offers_catalog_and_preserves_saved_default() {
        let server = serve(|_| {
            json(
                200,
                r#"{"data":[{"id":"anthropic/example-claude"},{"id":"vendor/other"}]}"#,
            )
        });
        let config = TokevoConfig {
            api_endpoint: server.url.clone(),
            default_model: "vendor/other".into(),
            ..Default::default()
        };
        let chosen = select_launch_model_with(&config, |models, default| {
            assert_eq!(models.len(), 2);
            assert_eq!(default, "vendor/other");
            Ok(models[0].id.clone())
        })
        .unwrap();
        assert_eq!(chosen.as_deref(), Some("anthropic/example-claude"));
        assert_eq!(config.default_model, "vendor/other");
        assert!(select_launch_model_with(&config, |_, _| Err("cancelled".into())).is_err());
        assert!(select_launch_model_with(&config, |_, _| Ok("not-in-catalog".into())).is_err());
    }

    #[test]
    fn a_run_uses_the_saved_default_and_never_asks() {
        let models = [super::super::runtime::ModelInfo {
            id: "vendor/other".into(),
            ..Default::default()
        }];
        assert_eq!(
            default_for_run(&models, "vendor/other").as_deref(),
            Ok("vendor/other")
        );
        for default in ["", "vendor/gone"] {
            assert!(default_for_run(&models, default)
                .unwrap_err()
                .contains("tokevo run --model"));
        }
    }

    #[test]
    fn configured_routing_errors_and_empty_catalog_never_prompt() {
        for (status, configured, body, succeeds) in [
            (200, true, r#"{"data":[]}"#, true),
            (200, false, r#"{"data":[]}"#, false),
            (401, false, r#"{"data":[{"id":"vendor/model"}]}"#, false),
            (503, false, r#"{"data":[{"id":"vendor/model"}]}"#, false),
        ] {
            let server = serve(move |_| {
                let mut response = json(status, body);
                if configured {
                    response
                        .headers
                        .push(("X-Tokevo-Native-Claude-Routing".into(), "configured".into()));
                }
                response
            });
            let config = TokevoConfig {
                api_endpoint: server.url.clone(),
                ..Default::default()
            };
            let result = select_launch_model_with(&config, |_, _| panic!("must not prompt"));
            assert_eq!(result.is_ok(), succeeds);
            if succeeds {
                assert_eq!(result.unwrap(), None);
            }
        }
        let config = TokevoConfig {
            api_endpoint: "http://127.0.0.1:1".into(),
            ..Default::default()
        };
        assert!(select_launch_model_with(&config, |_, _| panic!("must not prompt")).is_err());
    }

    #[test]
    fn routing_probe_requires_an_explicit_successful_server_signal() {
        for (status, signal, succeeds) in [
            (200, Some("configured"), true),
            (200, None, false),
            (200, Some("unconfigured"), false),
            (200, Some("true"), false),
            (401, Some("configured"), false),
            (503, Some("configured"), false),
        ] {
            let server = serve(move |req| {
                assert_eq!(req.method, "GET");
                assert_eq!(req.path, "/v1/models");
                let mut response = json(status, r#"{"data":[]}"#);
                if let Some(value) = signal {
                    response
                        .headers
                        .push(("X-Tokevo-Native-Claude-Routing".into(), value.into()));
                }
                response
            });
            let config = TokevoConfig {
                api_endpoint: format!("{}/", server.url),
                api_key: "test-only".into(),
                default_model: "must-not-be-selected".into(),
                ..Default::default()
            };
            assert_eq!(
                ensure_native_routing(&config).is_ok(),
                succeeds,
                "{status}/{signal:?}"
            );
        }
        let config = TokevoConfig {
            api_endpoint: "http://127.0.0.1:1".into(),
            ..Default::default()
        };
        assert!(ensure_native_routing(&config)
            .unwrap_err()
            .contains("Could not verify"));
    }
}
