use indexmap::IndexMap;
use serde::{Deserialize, Serialize};
use serde_json::{json, Map, Value};

use super::Failure;

const SERVER_FIELDS: [&str; 8] = [
    "virtual_model",
    "scope",
    "organization_id",
    "organization_name",
    "version",
    "updated_by",
    "created_at",
    "updated_at",
];

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct Routing {
    enabled: Option<bool>,
    classifier: Option<String>,
    fallback_tier: Option<String>,
    escalate_on_tool_failures: Option<Escalation>,
    #[serde(default)]
    tiers: IndexMap<String, Tier>,
    rules: Option<Vec<Rule>>,
}

#[derive(Debug, Deserialize)]
#[serde(untagged)]
enum Escalation {
    Switch(bool),
    Limits(EscalationLimits),
}

#[derive(Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct EscalationLimits {
    failures: u32,
    #[serde(default)]
    max_turns: u32,
    #[serde(default)]
    max_spend_share: f64,
}

#[derive(Debug, Deserialize)]
#[serde(untagged)]
enum Tier {
    Models(Vec<String>),
    Described {
        models: Vec<String>,
        description: String,
    },
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct Rule {
    name: String,
    mode: String,
    percent: Option<u32>,
    #[serde(default)]
    when: When,
    #[serde(rename = "use")]
    target: Target,
}

#[derive(Debug, Default, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct When {
    #[serde(skip_serializing)]
    team: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    tag: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    api: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    tools: Option<bool>,
    #[serde(skip_serializing_if = "Option::is_none")]
    min_input_tokens: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    max_input_tokens: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    tier: Option<Vec<String>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    task: Option<Vec<String>>,
}

#[derive(Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct Target {
    #[serde(skip_serializing_if = "Option::is_none")]
    tier: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    models: Option<Vec<String>>,
}

impl Routing {
    pub(super) fn names_teams(&self) -> bool {
        self.rules
            .iter()
            .flatten()
            .any(|rule| rule.when.team.is_some())
    }

    pub(super) fn policy(&self, stored: &Value, teams: &[Value]) -> Result<Value, Failure> {
        let platform = &stored["platform"];
        let base = match platform.is_object() {
            true => platform,
            false => &stored["defaults"],
        };
        let mut policy: Map<String, Value> = base.as_object().cloned().unwrap_or_default();
        policy.retain(|field, _| !SERVER_FIELDS.contains(&field.as_str()));
        if !platform.is_object() {
            policy.insert("enabled".into(), json!(true));
            policy.insert("prefer_native_api".into(), json!(true));
        }
        if let Some(enabled) = self.enabled {
            policy.insert("enabled".into(), json!(enabled));
        }
        for (field, value) in [
            ("classifier_model", &self.classifier),
            ("fallback_tier", &self.fallback_tier),
        ] {
            if let Some(value) = value {
                policy.insert(field.into(), json!(lower(value)));
            }
        }
        if let Some(escalation) = &self.escalate_on_tool_failures {
            let value = match escalation {
                Escalation::Switch(false) => Value::Null,
                Escalation::Switch(true) => stored["defaults"]["escalate_on_tool_failures"].clone(),
                Escalation::Limits(limits) => json!(limits),
            };
            policy.insert("escalate_on_tool_failures".into(), value);
        }
        policy.insert("tiers".into(), self.tiers(platform, &stored["defaults"])?);
        policy.insert(
            "rules".into(),
            match &self.rules {
                Some(rules) => rules
                    .iter()
                    .map(|rule| rule.body(teams))
                    .collect::<Result<Vec<_>, _>>()?
                    .into(),
                None => platform.get("rules").cloned().unwrap_or(json!([])),
            },
        );
        Ok(Value::Object(policy))
    }

    fn tiers(&self, platform: &Value, defaults: &Value) -> Result<Value, Failure> {
        if self.tiers.is_empty() {
            return match platform["tiers"].is_array() {
                true => Ok(platform["tiers"].clone()),
                false => Err(Failure::new(
                    "routing has no tiers",
                    "Name them cheapest first, each with its models: tiers: {fast: [vendor/model], frontier: [vendor/model]}",
                )),
            };
        }
        let known = |name: &str| {
            [platform, defaults].into_iter().find_map(|policy| {
                let tiers = policy["tiers"].as_array()?;
                tiers.iter().find(|t| t["name"] == name).cloned()
            })
        };
        self.tiers
            .iter()
            .map(|(name, tier)| {
                let name = lower(name);
                let (models, description) = match tier {
                    Tier::Models(models) => (models, None),
                    Tier::Described {
                        models,
                        description,
                    } => (models, Some(description.trim().to_string())),
                };
                let mut entry = known(&name).unwrap_or_else(|| json!({"name": name}));
                entry["models"] = json!(models.iter().map(|m| lower(m)).collect::<Vec<_>>());
                if let Some(description) = description {
                    entry["description"] = json!(description);
                }
                if entry["description"].as_str().is_none_or(str::is_empty) {
                    return Err(Failure::new(
                        format!("routing tier {name} needs a description"),
                        "The classifier reads it: {models: [...], description: when this tier is enough}",
                    ));
                }
                Ok(entry)
            })
            .collect::<Result<Vec<_>, _>>()
            .map(Value::from)
    }
}

impl Rule {
    fn body(&self, teams: &[Value]) -> Result<Value, Failure> {
        let mut when = lower_all(serde_json::to_value(&self.when).unwrap_or_default());
        if let Some(names) = &self.when.team {
            when["team"] = names
                .iter()
                .map(|name| {
                    teams
                        .iter()
                        .find(|t| t["archived"] != true && t["name"] == name.trim())
                        .map(|t| t["id"].clone())
                        .ok_or_else(|| {
                            Failure::new(
                                format!(
                                    "rule {}: the organization has no team named \"{name}\"",
                                    self.name
                                ),
                                "Create it under Organization, or correct the name",
                            )
                        })
                })
                .collect::<Result<Vec<_>, _>>()?
                .into();
        }
        let mut rule = json!({
            "name": lower(&self.name), "mode": lower(&self.mode), "when": when,
            "use": lower_all(serde_json::to_value(&self.target).unwrap_or_default()),
        });
        if let Some(percent) = self.percent {
            rule["percent"] = json!(percent);
        }
        Ok(rule)
    }
}

pub(super) fn ignored(policy: &Value, saved: &Value) -> Vec<String> {
    policy
        .as_object()
        .into_iter()
        .flatten()
        .filter(|(field, value)| saved.get(field).is_none() && !is_unset(value))
        .map(|(field, _)| field.clone())
        .collect()
}

pub(super) fn differs(policy: &Value, platform: &Value) -> bool {
    policy.as_object().is_none_or(|fields| {
        fields
            .iter()
            .any(|(field, value)| !same(value, platform.get(field).unwrap_or(&Value::Null)))
    })
}

fn is_unset(value: &Value) -> bool {
    match value {
        Value::Null => true,
        Value::Bool(on) => !on,
        Value::Number(n) => n.as_f64() == Some(0.0),
        Value::String(text) => text.is_empty(),
        Value::Array(items) => items.is_empty(),
        Value::Object(fields) => fields.values().all(is_unset),
    }
}

fn same(a: &Value, b: &Value) -> bool {
    if is_unset(a) && is_unset(b) {
        return true;
    }
    match (a, b) {
        (Value::Number(a), Value::Number(b)) => a.as_f64() == b.as_f64(),
        (Value::Array(a), Value::Array(b)) => {
            a.len() == b.len() && a.iter().zip(b).all(|(a, b)| same(a, b))
        }
        (Value::Object(a), Value::Object(b)) => a.keys().chain(b.keys()).all(|key| {
            same(
                a.get(key).unwrap_or(&Value::Null),
                b.get(key).unwrap_or(&Value::Null),
            )
        }),
        _ => a == b,
    }
}

fn lower(text: &str) -> String {
    text.trim().to_lowercase()
}

fn lower_all(value: Value) -> Value {
    match value {
        Value::String(text) => json!(lower(&text)),
        Value::Array(items) => items.into_iter().map(lower_all).collect(),
        Value::Object(fields) => Value::Object(
            fields
                .into_iter()
                .map(|(key, value)| (key, lower_all(value)))
                .collect(),
        ),
        other => other,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn defaults() -> Value {
        json!({"platform": null, "defaults": {
            "virtual_model": "tokevo/auto", "classifier_model": "jev/jev-latest", "min_confidence": 0.5,
            "tiers": [{"name": "fast", "description": "Easy work", "models": []}],
        }})
    }

    fn read(text: &str) -> Routing {
        serde_yaml::from_str(text).unwrap()
    }

    #[test]
    fn a_policy_the_server_stored_without_its_empty_values_is_unchanged() {
        let ours = json!({"escalate": {"failures": 3, "max_spend_share": 0, "off": false},
            "rules": [{"name": "nightly", "when": {"tag": ["job:nightly"], "team": []}}]});
        let stored = json!({"id": 1, "escalate": {"failures": 3.0},
            "rules": [{"name": "nightly", "when": {"tag": ["job:nightly"]}}]});
        assert!(!differs(&ours, &stored));
        let mut other = stored.clone();
        other["rules"][0]["percent"] = json!(10);
        assert!(differs(&ours, &other));
        other = stored.clone();
        other["escalate"]["failures"] = json!(4);
        assert!(differs(&ours, &other));
    }

    #[test]
    fn a_new_policy_starts_from_the_defaults() {
        let routing = read(
            "
tiers:
  Fast: [Local/Small]
  deep: {models: [local/large], description: Hard work}
rules:
  - name: nightly
    mode: canary
    percent: 10
    when: {team: [Search], tag: ['Job:*'], tools: false}
    use: {tier: fast}
",
        );
        assert!(routing.names_teams());
        let policy = routing
            .policy(&defaults(), &[json!({"id": 7, "name": "Search"})])
            .unwrap();
        assert_eq!(policy["enabled"], true);
        assert_eq!(policy["classifier_model"], "jev/jev-latest");
        assert_eq!(
            policy["tiers"],
            json!([
                {"name": "fast", "description": "Easy work", "models": ["local/small"]},
                {"name": "deep", "models": ["local/large"], "description": "Hard work"},
            ])
        );
        assert_eq!(
            policy["rules"],
            json!([{"name": "nightly", "mode": "canary", "percent": 10,
                "when": {"tag": ["job:*"], "tools": false, "team": [7]}, "use": {"tier": "fast"}}])
        );
        assert!(policy.get("virtual_model").is_none());
        assert!(differs(&policy, &Value::Null));
    }

    #[test]
    fn what_the_file_leaves_out_stays() {
        let mut stored = defaults();
        stored["platform"] = json!({
            "enabled": false, "classifier_model": "jev/other", "min_confidence": 0.7, "tasks": [], "version": 4,
            "tiers": [{"name": "fast", "description": "Mine", "models": ["a/b"], "strengths": {"a/b": ["coding"]}}],
            "rules": [{"name": "old", "mode": "on", "when": {}, "use": {"tier": "fast"}}],
        });
        let same = read("enabled: false").policy(&stored, &[]).unwrap();
        assert!(!differs(&same, &stored["platform"]));
        let cleared = read("rules: []").policy(&stored, &[]).unwrap();
        assert_eq!(cleared["rules"], json!([]));
        assert_eq!(cleared["min_confidence"], 0.7);
        assert_eq!(cleared["tiers"][0]["strengths"]["a/b"][0], "coding");
        assert!(differs(&cleared, &stored["platform"]));
    }

    #[test]
    fn tool_failure_escalation_can_be_set_switched_and_left_alone() {
        let limits = json!({"failures": 3, "max_turns": 5, "max_spend_share": 0.25});
        let mut stored = defaults();
        stored["defaults"]["escalate_on_tool_failures"] = limits.clone();
        for (text, want) in [
            ("", limits.clone()),
            ("escalate_on_tool_failures: true", limits.clone()),
            ("escalate_on_tool_failures: false", Value::Null),
            (
                "escalate_on_tool_failures: {failures: 4}",
                json!({"failures": 4, "max_turns": 0, "max_spend_share": 0.0}),
            ),
        ] {
            let text = format!("tiers: {{fast: [a/b]}}\n{text}");
            let policy = read(&text).policy(&stored, &[]).unwrap();
            assert_eq!(policy["escalate_on_tool_failures"], want, "{text}");
        }
    }

    #[test]
    fn a_setting_the_server_does_not_know_is_reported() {
        let policy = json!({"rules": [], "tiers": [1], "escalate_on_tool_failures": {"failures": 3}, "fallback_tier": ""});
        assert_eq!(
            ignored(&policy, &json!({"tiers": [1]})),
            ["escalate_on_tool_failures"]
        );
        assert!(ignored(&policy, &policy).is_empty());
    }

    #[test]
    fn mistakes_are_named() {
        for (text, message) in [
            ("rules: []", "no tiers"),
            ("tiers: {odd: [a/b]}", "tier odd needs a description"),
            (
                "{tiers: {fast: [a/b]}, rules: [{name: r, mode: on, when: {team: [Gone]}, use: {tier: fast}}]}",
                "no team named \"Gone\"",
            ),
        ] {
            let err = read(text).policy(&defaults(), &[]).unwrap_err();
            assert!(err.message.contains(message), "{text}: {}", err.message);
        }
        let err = serde_yaml::from_str::<Routing>(
            "rules: [{name: r, mode: shadow, when: {tags: [a]}, use: {tier: fast}}]",
        )
        .unwrap_err();
        assert!(err.to_string().contains("unknown field `tags`"), "{err}");
    }
}
