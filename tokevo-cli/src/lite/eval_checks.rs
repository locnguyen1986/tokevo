use regex::Regex;
use serde_json::{Map, Value};

use super::eval_set::Expect;

const NOTES: [&str; 6] = [
    "title",
    "description",
    "$schema",
    "$id",
    "default",
    "examples",
];

#[derive(Debug)]
pub(super) enum Check {
    Exact(String),
    Contains(String),
    NotContains(String),
    Pattern(Regex),
    Schema(Value),
    Judge(String),
}

pub(super) fn compile(expect: Expect) -> Result<Vec<Check>, String> {
    let mut checks = Vec::new();
    checks.extend(expect.exact.map(Check::Exact));
    for (texts, check) in [
        (expect.contains, Check::Contains as fn(String) -> Check),
        (expect.not_contains, Check::NotContains),
    ] {
        for text in texts.map(|t| t.list()).unwrap_or_default() {
            if text.is_empty() {
                return Err("contains and not_contains need some text".into());
            }
            checks.push(check(text));
        }
    }
    if let Some(pattern) = expect.regex {
        checks.push(Check::Pattern(
            Regex::new(&pattern).map_err(|err| format!("regex: {err}"))?,
        ));
    }
    if let Some(schema) = expect.json_schema {
        check_schema(&schema, "json_schema")?;
        checks.push(Check::Schema(schema));
    }
    if let Some(criterion) = expect.judge {
        if criterion.trim().is_empty() {
            return Err("judge needs what to look for".into());
        }
        checks.push(Check::Judge(criterion));
    }
    match checks.is_empty() {
        true => Err("expect needs at least one check".into()),
        false => Ok(checks),
    }
}

impl Check {
    pub(super) fn name(&self) -> &'static str {
        match self {
            Self::Exact(_) => "exact",
            Self::Contains(_) => "contains",
            Self::NotContains(_) => "not_contains",
            Self::Pattern(_) => "regex",
            Self::Schema(_) => "json_schema",
            Self::Judge(_) => "judge",
        }
    }

    pub(super) fn problem(&self, answer: &str) -> Option<String> {
        match self {
            Self::Exact(text) => {
                (answer.trim() != text.trim()).then(|| format!("is not \"{}\"", text.trim()))
            }
            Self::Contains(text) => {
                (!answer.contains(text.as_str())).then(|| format!("does not contain \"{text}\""))
            }
            Self::NotContains(text) => answer
                .contains(text.as_str())
                .then(|| format!("contains \"{text}\"")),
            Self::Pattern(pattern) => {
                (!pattern.is_match(answer)).then(|| format!("does not match {pattern}"))
            }
            Self::Schema(schema) => match serde_json::from_str::<Value>(unfenced(answer)) {
                Ok(value) => against(schema, &value, "answer").err(),
                Err(err) => Some(format!("is not JSON: {err}")),
            },
            Self::Judge(_) => None,
        }
    }
}

pub(super) fn unfenced(answer: &str) -> &str {
    let text = answer.trim();
    let Some(inner) = text
        .strip_prefix("```")
        .and_then(|rest| rest.strip_suffix("```"))
    else {
        return text;
    };
    match inner.split_once('\n') {
        Some((first, rest)) if first.trim().chars().all(char::is_alphanumeric) => rest.trim(),
        _ => inner.trim(),
    }
}

fn check_schema(schema: &Value, at: &str) -> Result<(), String> {
    if schema.is_boolean() {
        return Ok(());
    }
    let Some(fields) = schema.as_object() else {
        return Err(format!("{at} must be an object"));
    };
    for (keyword, value) in fields {
        let at = format!("{at}.{keyword}");
        let good = match keyword.as_str() {
            "type" => kinds(value).is_some(),
            "enum" => value.is_array(),
            "const" => true,
            "required" => value
                .as_array()
                .is_some_and(|names| names.iter().all(Value::is_string)),
            "minimum" | "maximum" => value.is_number(),
            "minItems" | "maxItems" | "minLength" | "maxLength" => value.is_u64(),
            "pattern" => match value.as_str() {
                Some(pattern) => {
                    Regex::new(pattern).map_err(|err| format!("{at}: {err}"))?;
                    true
                }
                None => false,
            },
            "items" | "additionalProperties" => {
                check_schema(value, &at)?;
                true
            }
            "properties" => match value.as_object() {
                Some(properties) => {
                    for (name, schema) in properties {
                        check_schema(schema, &format!("{at}.{name}"))?;
                    }
                    true
                }
                None => false,
            },
            note if NOTES.contains(&note) => true,
            _ => return Err(format!("{at} is not supported here")),
        };
        if !good {
            return Err(format!("{at} has the wrong kind of value"));
        }
    }
    Ok(())
}

fn kinds(value: &Value) -> Option<Vec<&str>> {
    let names: Vec<&str> = match value {
        Value::String(name) => vec![name],
        Value::Array(names) => names.iter().map(Value::as_str).collect::<Option<_>>()?,
        _ => return None,
    };
    let known = [
        "string", "number", "integer", "boolean", "object", "array", "null",
    ];
    names
        .iter()
        .all(|name| known.contains(name))
        .then_some(names)
}

fn is_kind(value: &Value, kind: &str) -> bool {
    match kind {
        "string" => value.is_string(),
        "number" => value.is_number(),
        "integer" => {
            value.is_i64() || value.is_u64() || value.as_f64().is_some_and(|n| n.fract() == 0.0)
        }
        "boolean" => value.is_boolean(),
        "object" => value.is_object(),
        "array" => value.is_array(),
        _ => value.is_null(),
    }
}

fn same(a: &Value, b: &Value) -> bool {
    match (a.as_f64(), b.as_f64()) {
        (Some(a), Some(b)) => a == b,
        _ => a == b,
    }
}

fn against(schema: &Value, value: &Value, at: &str) -> Result<(), String> {
    let none = Map::new();
    let fields = match schema {
        Value::Bool(false) => return Err(format!("{at} is not allowed")),
        Value::Object(fields) => fields,
        _ => &none,
    };
    if let Some(kinds) = fields.get("type").and_then(kinds) {
        if !kinds.iter().any(|kind| is_kind(value, kind)) {
            return Err(format!("{at} is not of type {}", kinds.join(" or ")));
        }
    }
    if let Some(allowed) = fields.get("enum").and_then(Value::as_array) {
        if !allowed.iter().any(|one| same(one, value)) {
            return Err(format!("{at} is not one of the allowed values"));
        }
    }
    if fields.get("const").is_some_and(|one| !same(one, value)) {
        return Err(format!("{at} is not the expected value"));
    }
    let limit = |name: &str| fields.get(name).and_then(Value::as_f64);
    let range = |low: &str, high: &str, size: Option<f64>, what: &str| match size {
        Some(size) if limit(low).is_some_and(|l| size < l) => {
            Err(format!("{at}{what} is under {low}"))
        }
        Some(size) if limit(high).is_some_and(|h| size > h) => {
            Err(format!("{at}{what} is over {high}"))
        }
        _ => Ok(()),
    };
    range("minimum", "maximum", value.as_f64(), "")?;
    let length = value.as_str().map(|text| text.chars().count() as f64);
    range("minLength", "maxLength", length, "'s length")?;
    let items = value.as_array();
    range(
        "minItems",
        "maxItems",
        items.map(|items| items.len() as f64),
        "'s item count",
    )?;
    if let (Some(pattern), Some(text)) = (
        fields.get("pattern").and_then(Value::as_str),
        value.as_str(),
    ) {
        if !Regex::new(pattern).is_ok_and(|pattern| pattern.is_match(text)) {
            return Err(format!("{at} does not match the pattern"));
        }
    }
    if let (Some(schema), Some(items)) = (fields.get("items"), items) {
        for (n, item) in items.iter().enumerate() {
            against(schema, item, &format!("{at}[{n}]"))?;
        }
    }
    let Some(object) = value.as_object() else {
        return Ok(());
    };
    for name in fields
        .get("required")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
    {
        if !object.contains_key(name) {
            return Err(format!("{at} has no \"{name}\""));
        }
    }
    let properties = fields
        .get("properties")
        .and_then(Value::as_object)
        .unwrap_or(&none);
    for (name, value) in object {
        let schema = properties
            .get(name)
            .or_else(|| fields.get("additionalProperties"));
        if let Some(schema) = schema {
            against(schema, value, &format!("{at}.{name}"))?;
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn problems(expect: Value, answer: &str) -> Vec<String> {
        compile(serde_json::from_value(expect).unwrap())
            .unwrap()
            .iter()
            .filter_map(|check| check.problem(answer))
            .collect()
    }

    #[test]
    fn text_checks_all_have_to_hold() {
        assert!(problems(json!({"exact": "42"}), " 42\n").is_empty());
        assert_eq!(problems(json!({"exact": "42"}), "42.").len(), 1);
        let expect = json!({"contains": ["refund", "14 days"], "not_contains": "sorry", "regex": "(?i)^YOU"});
        assert!(problems(expect.clone(), "You get a refund in 14 days").is_empty());
        assert_eq!(problems(expect, "sorry, no refund").len(), 3);
    }

    #[test]
    fn an_answer_is_held_against_a_schema() {
        let schema = json!({"json_schema": {
            "type": "object", "required": ["name", "tags"], "additionalProperties": false,
            "properties": {
                "name": {"type": "string", "minLength": 2, "pattern": "^[A-Z]"},
                "age": {"type": ["integer", "null"], "minimum": 0, "maximum": 150},
                "tags": {"type": "array", "minItems": 1, "items": {"enum": ["a", "b"]}},
            },
        }});
        for good in [
            r#"{"name":"Ada","age":36.0,"tags":["a"]}"#,
            "```json\n{\"name\":\"Ada\",\"age\":null,\"tags\":[\"a\",\"b\"]}\n```",
        ] {
            assert_eq!(problems(schema.clone(), good), Vec::<String>::new());
        }
        for (bad, expected) in [
            ("Ada", "not JSON"),
            ("[]", "type object"),
            (r#"{"name":"Ada"}"#, "no \"tags\""),
            (r#"{"name":"A","tags":["a"]}"#, "length is under"),
            (r#"{"name":"ada","tags":["a"]}"#, "pattern"),
            (r#"{"name":"Ada","tags":[]}"#, "item count is under"),
            (r#"{"name":"Ada","tags":["c"]}"#, "tags[0] is not one of"),
            (
                r#"{"name":"Ada","tags":["a"],"age":1.5}"#,
                "integer or null",
            ),
            (r#"{"name":"Ada","tags":["a"],"age":200}"#, "over maximum"),
            (r#"{"name":"Ada","tags":["a"],"x":1}"#, "x is not allowed"),
        ] {
            let found = problems(schema.clone(), bad);
            assert!(found[0].contains(expected), "{found:?}");
        }
    }

    #[test]
    fn a_schema_keyword_this_check_ignores_is_refused() {
        for schema in [
            json!({"oneOf": []}),
            json!({"properties": {"a": {"$ref": "#/x"}}}),
            json!({"type": "text"}),
            json!({"minItems": "2"}),
            json!({"items": {"pattern": "("}}),
        ] {
            let expect = serde_json::from_value(json!({"json_schema": schema})).unwrap();
            assert!(compile(expect).is_err());
        }
    }
}
