use std::collections::BTreeMap;
use std::path::Path;

use indexmap::IndexMap;
use serde::Deserialize;

use super::admin::{self, Plan, Price, ProviderOptions};
use super::routing::Routing;
use super::Failure;

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct Document {
    #[serde(default)]
    providers: Vec<ProviderEntry>,
    #[serde(default)]
    limits: Limits,
    routing: Option<Routing>,
    #[serde(default)]
    summaries: bool,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct ProviderEntry {
    preset: Option<String>,
    name: Option<String>,
    base_url: Option<String>,
    key_env: Option<String>,
    #[serde(default)]
    suggested: bool,
    #[serde(default)]
    auto: bool,
    #[serde(default)]
    models: IndexMap<String, Option<ModelPrice>>,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct ModelPrice {
    input: Amount,
    output: Amount,
    cached_input: Option<Amount>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(deny_unknown_fields)]
struct Limits {
    each_person: Option<Amount>,
    organization: Option<Amount>,
}

#[derive(Debug, Deserialize)]
#[serde(untagged)]
enum Amount {
    Number(serde_yaml::Number),
    Text(String),
}

impl Amount {
    fn text(&self) -> String {
        match self {
            Self::Number(n) => n.to_string(),
            Self::Text(t) => t.trim().to_string(),
        }
    }
}

#[derive(Debug)]
pub struct SetupFile {
    pub(super) providers: Vec<Plan>,
    pub(super) limits: Vec<(&'static str, String)>,
    pub(super) routing: Option<Routing>,
    pub(super) summaries: bool,
}

pub fn read(path: &Path) -> Result<SetupFile, Failure> {
    let text = std::fs::read_to_string(path).map_err(|err| {
        Failure::new(
            format!("could not read {}: {err}", path.display()),
            "Pass the path of a setup file such as tokevo.yaml",
        )
    })?;
    parse(&text, &|name| std::env::var(name).ok())
        .map_err(|err| Failure::new(format!("{}: {}", path.display(), err.message), err.hint))
}

pub(super) fn parse(
    text: &str,
    env: &dyn Fn(&str) -> Option<String>,
) -> Result<SetupFile, Failure> {
    let document: Document = serde_yaml::from_str(text).map_err(|err| {
        let message = err.to_string();
        let hint = match message.contains("unknown field `api_key`") {
            true => "Keys do not belong in the file: put them in the environment and name the variable with key_env",
            false => "The format is described in docs/deployment.md, under \"Setup file\"",
        };
        Failure::new(message, hint)
    })?;
    let mut providers: Vec<Plan> = Vec::new();
    for (n, entry) in document.providers.iter().enumerate() {
        let what =
            |err: Failure| Failure::new(format!("provider {}: {}", n + 1, err.message), err.hint);
        let options = ProviderOptions {
            preset: entry.preset.clone(),
            base_url: entry.base_url.clone(),
            name: entry.name.clone(),
            api_key_env: entry.key_env.clone(),
            models: entry.models.keys().cloned().collect(),
            suggested: entry.suggested,
            auto: entry.auto,
            ..Default::default()
        };
        let mut plan = admin::plan(&options, env).map_err(what)?;
        for (model, price) in &entry.models {
            if let Some(price) = price {
                plan.prices
                    .insert(model.clone(), price.lines().map_err(what)?);
            }
        }
        if providers.iter().any(|other| other.name == plan.name) {
            return Err(what(Failure::new(
                format!("there are two providers named \"{}\"", plan.name),
                "Give each its own name",
            )));
        }
        providers.push(plan);
    }
    if document.summaries && !providers.iter().any(|p| p.auto) {
        return Err(Failure::new(
            "summaries needs a provider with auto: true",
            "The format is described in docs/deployment.md, under \"Setup file\"",
        ));
    }
    let mut limits = Vec::new();
    for (allocation, limit) in [
        ("per_user", &document.limits.each_person),
        ("shared", &document.limits.organization),
    ] {
        if let Some(limit) = limit {
            limits.push((allocation, usd(&limit.text())?));
        }
    }
    Ok(SetupFile {
        providers,
        limits,
        routing: document.routing,
        summaries: document.summaries,
    })
}

impl ModelPrice {
    fn lines(&self) -> Result<Price, Failure> {
        let mut price = admin::price_of(&self.input.text(), &self.output.text())?;
        if let Some(cached) = &self.cached_input {
            price.insert(
                "per_1k_cache_read_tokens".into(),
                admin::micro_per_1k(&cached.text())?,
            );
        }
        Ok(price)
    }
}

pub(super) fn usd(text: &str) -> Result<String, Failure> {
    let (whole, cents) = text.split_once('.').unwrap_or((text, ""));
    let digits = |s: &str| s.bytes().all(|b| b.is_ascii_digit());
    if whole.is_empty() || !digits(whole) || !digits(cents) {
        return Err(Failure::new(
            format!("'{text}' is not a limit"),
            "Limits are US dollars per calendar month, like 50",
        ));
    }
    let whole = whole.trim_start_matches('0');
    let whole = if whole.is_empty() { "0" } else { whole };
    let cents = cents.trim_end_matches('0');
    Ok(match cents {
        "" => whole.to_string(),
        _ => format!("{whole}.{cents}"),
    })
}

pub(super) type Prices = BTreeMap<String, Price>;

#[cfg(test)]
mod tests {
    use super::*;

    fn env(name: &str) -> Option<String> {
        (name == "OPENAI_API_KEY").then(|| "sk-proj-secret".to_string())
    }

    #[test]
    fn a_file_names_providers_prices_and_limits() {
        let file = parse(
            "
providers:
  - preset: openai
    suggested: true
  - name: Local
    base_url: http://localhost:11434/v1
    models:
      qwen3: {input: 0, output: 0}
      other: {input: 0.075, output: '1.50', cached_input: 0.01}
      unpriced:
limits:
  each_person: 50.00
",
            &env,
        )
        .unwrap();
        assert_eq!(file.limits, [("per_user", "50".to_string())]);
        assert_eq!(
            file.providers[1].models,
            ["qwen3", "other", "unpriced"],
            "in the order they are written"
        );
        let other = &file.providers[1].prices["other"];
        assert_eq!(
            other.values().copied().collect::<Vec<_>>(),
            [10, 1500, 75],
            "{other:?}"
        );
        assert!(!file.providers[1].prices.contains_key("unpriced"));
    }

    #[test]
    fn mistakes_are_named_before_anything_happens() {
        for (text, message, hint) in [
            (
                "providers: [{preset: openai, api_key: x}]",
                "unknown field `api_key`",
                "environment",
            ),
            (
                "providers: [{preset: anthropic}]",
                "ANTHROPIC_API_KEY is not set",
                "export",
            ),
            (
                "providers: [{preset: openai, models: {m: {input: 1}}}]",
                "missing field `output`",
                "Setup file",
            ),
            (
                "providers: [{preset: openai, models: {m: {input: -1, output: 1}}}]",
                "provider 1: '-1' is not a price",
                "USD",
            ),
            (
                "providers: [{preset: openai}, {preset: openai}]",
                "two providers named",
                "own name",
            ),
            (
                "limits: {each_person: lots}",
                "'lots' is not a limit",
                "month",
            ),
            (
                "{summaries: true, providers: [{preset: openai, suggested: true}]}",
                "summaries needs a provider with auto",
                "Setup file",
            ),
            ("model: x", "unknown field `model`", "Setup file"),
        ] {
            let err = parse(text, &env).unwrap_err();
            assert!(err.message.contains(message), "{text}: {}", err.message);
            assert!(err.hint.contains(hint), "{text}: {}", err.hint);
        }
    }

    #[test]
    fn amounts_compare_in_one_form() {
        for (text, same) in [("50.00", "50"), ("0.50", "0.5"), ("007", "7"), ("0", "0")] {
            assert_eq!(usd(text).unwrap(), same);
        }
        for bad in ["", "-1", "1e3", ".5"] {
            assert!(usd(bad).is_err(), "{bad}");
        }
    }
}
