use std::collections::HashSet;
use std::path::Path;

use serde::Deserialize;
use serde_json::{json, Map, Value};
use sha2::{Digest, Sha256};

use super::eval_checks::{compile, Check};
use super::Failure;

const MAX_CASES: usize = 500;
const MAX_NAME: usize = 120;
const MAX_ID: usize = 80;
const FIXED_PARAMETERS: [&str; 4] = ["model", "messages", "stream", "stream_options"];

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct Document {
    name: String,
    #[serde(default)]
    models: Vec<String>,
    system: Option<String>,
    #[serde(default)]
    parameters: Map<String, Value>,
    judge: Option<String>,
    cases: Vec<CaseEntry>,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct CaseEntry {
    id: String,
    prompt: Option<String>,
    messages: Option<Vec<Message>>,
    expect: Expect,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct Message {
    pub(super) role: String,
    pub(super) content: String,
}

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
pub(super) struct Expect {
    pub(super) exact: Option<String>,
    pub(super) contains: Option<Texts>,
    pub(super) not_contains: Option<Texts>,
    pub(super) regex: Option<String>,
    pub(super) json_schema: Option<Value>,
    pub(super) judge: Option<String>,
}

#[derive(Debug, Deserialize)]
#[serde(untagged)]
pub(super) enum Texts {
    One(String),
    Many(Vec<String>),
}

impl Texts {
    pub(super) fn list(self) -> Vec<String> {
        match self {
            Self::One(text) => vec![text],
            Self::Many(texts) => texts,
        }
    }
}

#[derive(Debug)]
pub(super) struct Case {
    pub(super) id: String,
    pub(super) messages: Vec<Message>,
    pub(super) checks: Vec<Check>,
}

impl Case {
    pub(super) fn prompts(&self) -> (String, Vec<String>) {
        let mut asked: Vec<String> = self
            .messages
            .iter()
            .filter(|m| m.role == "user")
            .map(|m| m.content.clone())
            .collect();
        let last = asked.pop().unwrap_or_default();
        (last, asked.split_off(asked.len().saturating_sub(5)))
    }
}

#[derive(Debug)]
pub(super) struct EvalSet {
    pub(super) name: String,
    pub(super) models: Vec<String>,
    pub(super) parameters: Map<String, Value>,
    pub(super) judge: Option<String>,
    pub(super) cases: Vec<Case>,
    pub(super) digest: String,
}

pub(super) fn read(path: &Path) -> Result<EvalSet, Failure> {
    let text = std::fs::read_to_string(path).map_err(|err| {
        Failure::new(
            format!("could not read {}: {err}", path.display()),
            "Pass the path of a test set such as evals.yaml",
        )
    })?;
    parse(&text).map_err(|message| {
        Failure::new(
            format!("{}: {message}", path.display()),
            "`tokevo admin eval --help` shows the format",
        )
    })
}

pub(super) fn parse(text: &str) -> Result<EvalSet, String> {
    let digest = digest(text)?;
    let document: Document = serde_yaml::from_str(text).map_err(|err| err.to_string())?;
    let name = document.name.trim().to_string();
    if name.is_empty() || name.chars().count() > MAX_NAME {
        return Err(format!("name must be 1 to {MAX_NAME} characters"));
    }
    if document.cases.is_empty() || document.cases.len() > MAX_CASES {
        return Err(format!("a test set has 1 to {MAX_CASES} cases"));
    }
    if let Some(field) = FIXED_PARAMETERS
        .iter()
        .find(|field| document.parameters.contains_key(**field))
    {
        return Err(format!("parameters cannot set {field}"));
    }
    let mut seen = HashSet::new();
    let mut cases = Vec::new();
    for entry in document.cases {
        let id = entry.id.trim().to_string();
        if id.is_empty() || id.chars().count() > MAX_ID {
            return Err(format!("a case's id must be 1 to {MAX_ID} characters"));
        }
        if !seen.insert(id.clone()) {
            return Err(format!("there are two cases with the id \"{id}\""));
        }
        let what = |message: String| format!("case {id}: {message}");
        let mut messages = match (entry.prompt, entry.messages) {
            (Some(prompt), None) => vec![Message {
                role: "user".into(),
                content: prompt,
            }],
            (None, Some(messages)) => messages,
            _ => return Err(what("give either prompt or messages".into())),
        };
        if messages.last().is_none_or(|m| m.role != "user") {
            return Err(what("the last message must be from the user".into()));
        }
        if let Some(system) = &document.system {
            messages.insert(
                0,
                Message {
                    role: "system".into(),
                    content: system.clone(),
                },
            );
        }
        let checks = compile(entry.expect).map_err(what)?;
        if document.judge.is_none() && checks.iter().any(|c| matches!(c, Check::Judge(_))) {
            return Err(what(
                "a judge check needs a model: set judge at the top of the file".into(),
            ));
        }
        cases.push(Case {
            id,
            messages,
            checks,
        });
    }
    Ok(EvalSet {
        name,
        models: document.models,
        parameters: document.parameters,
        judge: document.judge,
        cases,
        digest,
    })
}

fn digest(text: &str) -> Result<String, String> {
    let mut content: Value = serde_yaml::from_str(text).map_err(|err| err.to_string())?;
    if let Some(map) = content.as_object_mut() {
        map.remove("models");
    }
    let hash = Sha256::digest(sorted(&content).to_string());
    Ok(hash.iter().map(|byte| format!("{byte:02x}")).collect())
}

fn sorted(value: &Value) -> Value {
    match value {
        Value::Object(map) => {
            let mut fields: Vec<_> = map.iter().collect();
            fields.sort_by_key(|(name, _)| name.as_str());
            fields
                .into_iter()
                .map(|(name, value)| (name.clone(), sorted(value)))
                .collect::<Map<_, _>>()
                .into()
        }
        Value::Array(items) => json!(items.iter().map(sorted).collect::<Vec<_>>()),
        other => other.clone(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const SET: &str = "
name: support
models: [a/small]
system: Be brief.
parameters: {max_tokens: 200}
judge: a/judge
cases:
  - id: refund
    prompt: How do I get a refund?
    expect: {contains: [refund, days], judge: Says how long it takes}
  - id: follow-up
    messages:
      - {role: user, content: one}
      - {role: assistant, content: two}
      - {role: user, content: three}
    expect: {regex: '^\\d+$'}
";

    #[test]
    fn a_test_set_is_read() {
        let set = parse(SET).unwrap();
        assert_eq!((set.name.as_str(), set.cases.len()), ("support", 2));
        assert_eq!(set.cases[0].messages[0].content, "Be brief.");
        assert_eq!(set.cases[0].checks.len(), 3);
        assert_eq!(
            set.cases[1].prompts(),
            ("three".to_string(), vec!["one".to_string()])
        );
    }

    #[test]
    fn the_digest_follows_what_is_tested_not_who_is_tested() {
        let digest = |text: &str| parse(text).unwrap().digest;
        let base = digest(SET);
        assert_eq!(base.len(), 64);
        assert_eq!(base, digest(&SET.replace("[a/small]", "[a/large, b/c]")));
        assert_eq!(
            base,
            digest(
                &SET.replace("name: support\n", "")
                    .replace("cases:", "name: support\ncases:")
            )
        );
        assert_ne!(base, digest(&SET.replace("three", "four")));
        assert_ne!(base, digest(&SET.replace("a/judge", "a/other")));
    }

    #[test]
    fn mistakes_are_named_before_anything_is_sent() {
        for (from, to, expected) in [
            (
                "id: follow-up",
                "id: refund",
                "two cases with the id \"refund\"",
            ),
            ("judge: a/judge\n", "", "case refund: a judge check needs"),
            ("prompt: How", "promt: How", "unknown field `promt`"),
            ("max_tokens: 200", "stream: true", "cannot set stream"),
            ("role: assistant", "role: user", ""),
            (
                "{role: user, content: three}",
                "{role: system, content: x}",
                "last message",
            ),
            ("regex: '^\\d+$'", "regex: '('", "case follow-up: regex"),
            ("{regex: '^\\d+$'}", "{}", "at least one check"),
        ] {
            let changed = SET.replace(from, to);
            assert_ne!(changed, SET, "{from}");
            match parse(&changed) {
                Ok(_) => assert_eq!(expected, "", "{from}"),
                Err(message) => assert!(
                    !expected.is_empty() && message.contains(expected),
                    "{message}"
                ),
            }
        }
    }
}
