use std::collections::BTreeMap;
use std::path::Path;
use std::time::Duration;

use serde_json::{json, Map, Value};

use super::eval::{self, EvalOptions};
use super::routing::{self, Routing};
use super::setup_file::{self, Prices, SetupFile};
use super::{Failure, Install};
use crate::http::{http_request, is_loopback_url, HttpResponse};

const PRESETS: &str = include_str!("../../../scripts/onboard/presets.json");
const DEMO_URL: &str = "http://127.0.0.1:18876/v1";
const TIMEOUT: Duration = Duration::from_secs(90);
const MAX_WAIT: Duration = Duration::from_secs(90);
const SESSION_MARGIN: i64 = 20 * 60;
const ANSWER_TIMEOUT: Duration = Duration::from_secs(600);

#[derive(Debug, Clone, PartialEq)]
pub struct Preset {
    pub name: String,
    pub label: String,
    pub vendor: String,
    pub base_url: Option<String>,
    pub key_env: Option<String>,
    pub key_prefixes: Vec<String>,
    pub key_required: bool,
    pub fixed_key: Option<String>,
    pub price_help: String,
    pub models: Vec<(String, String, String)>,
}

pub fn presets() -> Vec<Preset> {
    let all: Map<String, Value> = serde_json::from_str(PRESETS).expect("presets.json parses");
    let text = |v: &Value, key: &str| v.get(key).and_then(Value::as_str).map(str::to_string);
    all.iter()
        .filter(|(name, _)| !name.starts_with('_'))
        .map(|(name, v)| Preset {
            name: name.clone(),
            label: text(v, "label").unwrap_or_default(),
            vendor: text(v, "vendor").unwrap_or_default(),
            base_url: if name == "demo" {
                Some(DEMO_URL.to_string())
            } else {
                text(v, "base_url")
            },
            key_env: text(v, "key_env"),
            key_prefixes: v["key_prefixes"]
                .as_array()
                .into_iter()
                .flatten()
                .filter_map(|p| p.as_str().map(str::to_string))
                .collect(),
            key_required: v["key_required"].as_bool().unwrap_or(false),
            fixed_key: text(v, "api_key"),
            price_help: text(v, "price_help").unwrap_or_default(),
            models: v["models"]
                .as_array()
                .into_iter()
                .flatten()
                .filter_map(|m| {
                    Some((
                        text(m, "id")?,
                        text(m, "price_in_per_million")?,
                        text(m, "price_out_per_million")?,
                    ))
                })
                .collect(),
        })
        .collect()
}

#[derive(Debug, Default, Clone)]
pub struct ProviderOptions {
    pub preset: Option<String>,
    pub base_url: Option<String>,
    pub name: Option<String>,
    pub api_key_env: Option<String>,
    pub models: Vec<String>,
    pub price_in: Option<String>,
    pub price_out: Option<String>,
    pub suggested: bool,
    pub auto: bool,
    pub summaries: bool,
}

impl ProviderOptions {
    fn any(&self) -> bool {
        self.preset.is_some()
            || self.base_url.is_some()
            || self.name.is_some()
            || self.api_key_env.is_some()
            || !self.models.is_empty()
            || self.price_in.is_some()
            || self.price_out.is_some()
            || self.suggested
            || self.auto
    }
}

#[derive(Debug)]
pub struct Plan {
    preset: Preset,
    base_url: String,
    pub(super) name: String,
    api_key: String,
    pub(super) models: Vec<String>,
    price: Option<Price>,
    pub(super) prices: Prices,
    suggested: bool,
    pub(super) auto: bool,
    summaries: bool,
    connected: Option<String>,
    explicit: bool,
    detected: Vec<String>,
}

pub fn plan(
    options: &ProviderOptions,
    env: &dyn Fn(&str) -> Option<String>,
) -> Result<Plan, Failure> {
    let env = |name: &str| env(name).filter(|v| !v.trim().is_empty());
    let all = presets();
    let detected: Vec<&Preset> = all
        .iter()
        .filter(|p| p.key_env.as_deref().is_some_and(|name| env(name).is_some()))
        .collect();
    let names = || all.iter().map(|p| p.name.as_str()).collect::<Vec<_>>();
    let preset = match &options.preset {
        Some(name) => all.iter().find(|p| &p.name == name).ok_or_else(|| {
            Failure::new(
                format!("unknown preset '{name}'"),
                format!("Choose one of: {}", names().join(", ")),
            )
        })?,
        None if options.base_url.is_some() => {
            all.iter().find(|p| p.name == "compatible").expect("preset")
        }
        None if options.api_key_env.is_some() => {
            let var = options.api_key_env.as_deref().unwrap_or_default();
            let key = env(var).unwrap_or_default();
            let whose = |p: &&Preset| {
                p.key_prefixes
                    .iter()
                    .any(|prefix| key.trim().starts_with(prefix))
            };
            all.iter().find(whose).ok_or_else(|| {
                if key.is_empty() {
                    return Failure::new(
                        format!("{var} is not set"),
                        format!("export {var}=..., and pass --preset or --base-url if the key does not name its provider"),
                    );
                }
                Failure::new(
                    format!("the key in {var} does not say which provider it is from"),
                    format!("Pass --preset ({}) or --base-url", names().join(", ")),
                )
            })?
        }
        None if options.any() => match detected.as_slice() {
            [one] => one,
            [] => {
                return Err(Failure::new(
                    "no provider to use those options with",
                    format!(
                        "Pass --preset ({}), or export one provider key",
                        names().join(", ")
                    ),
                ))
            }
            many => {
                return Err(Failure::new(
                    "several provider keys are set",
                    format!(
                        "Pass --preset with one of: {}",
                        many.iter()
                            .map(|p| p.name.as_str())
                            .collect::<Vec<_>>()
                            .join(", ")
                    ),
                ))
            }
        },
        None => all.iter().find(|p| p.name == "demo").expect("preset"),
    }
    .clone();

    let base_url = options
        .base_url
        .clone()
        .or_else(|| preset.base_url.clone())
        .ok_or_else(|| {
            Failure::new(
                format!("the '{}' preset needs a base URL", preset.name),
                "Pass --base-url https://host/v1",
            )
        })?
        .trim_end_matches('/')
        .to_string();
    let key_var = options.api_key_env.clone().or(preset.key_env.clone());
    let api_key = preset
        .fixed_key
        .clone()
        .or_else(|| key_var.as_deref().and_then(env))
        .unwrap_or_default();
    if api_key.is_empty() && (preset.key_required || options.api_key_env.is_some()) {
        let var = key_var.unwrap_or_default();
        return Err(Failure::new(
            format!("{var} is not set, so there is no {} key", preset.label),
            format!("export {var}=..., or name another variable with --api-key-env"),
        ));
    }
    let price = match (&options.price_in, &options.price_out) {
        (Some(input), Some(output)) => Some(price_of(input, output)?),
        (None, None) => None,
        _ => {
            return Err(Failure::new(
                "a price needs both directions",
                "Pass --price-in and --price-out (USD per 1M tokens; 0 is allowed)",
            ))
        }
    };
    let models = if options.models.is_empty() {
        preset.models.iter().map(|m| m.0.clone()).collect()
    } else {
        options.models.clone()
    };
    Ok(Plan {
        base_url,
        name: options
            .name
            .clone()
            .unwrap_or_else(|| format!("Tokevo onboarding - {}", preset.name)),
        api_key: api_key.trim().to_string(),
        models,
        price,
        prices: Prices::new(),
        suggested: options.suggested || options.auto,
        auto: options.auto,
        summaries: options.summaries,
        connected: None,
        explicit: options.any(),
        detected: detected
            .iter()
            .filter(|p| p.name != preset.name)
            .map(|p| p.name.clone())
            .collect(),
        preset,
    })
}

pub fn micro_per_1k(usd: &str) -> Result<u64, Failure> {
    let bad = || {
        Failure::new(
            format!("'{usd}' is not a price"),
            "Prices are USD per 1M tokens with at most three decimals, like 2.5",
        )
    };
    let text = usd.trim();
    let (whole, fraction) = text.split_once('.').unwrap_or((text, ""));
    let digits = |s: &str| s.bytes().all(|b| b.is_ascii_digit());
    let fraction = fraction.trim_end_matches('0');
    if whole.is_empty() || !digits(whole) || !digits(fraction) || fraction.len() > 3 {
        return Err(bad());
    }
    format!("{whole}{fraction:0<3}").parse().map_err(|_| bad())
}

fn usd_per_million(micro: u64) -> String {
    let text = format!("{}.{:03}", micro / 1000, micro % 1000);
    text.trim_end_matches('0').trim_end_matches('.').to_string()
}

pub(super) type Price = BTreeMap<String, u64>;

const INPUT: &str = "per_1k_prompt_tokens";
const OUTPUT: &str = "per_1k_completion_tokens";

pub(super) fn price_of(input: &str, output: &str) -> Result<Price, Failure> {
    Ok(Price::from([
        (INPUT.to_string(), micro_per_1k(input)?),
        (OUTPUT.to_string(), micro_per_1k(output)?),
    ]))
}

fn price_body(price: &Price) -> Value {
    let lines: Vec<Value> = price
        .iter()
        .map(|(unit, micro)| json!({"unit": unit, "amount_micro_usd": micro, "currency": "USD"}))
        .collect();
    json!({ "lines": lines })
}

fn read_price(price: &Value) -> Option<Price> {
    let lines: Price = price["lines"]
        .as_array()?
        .iter()
        .filter_map(|l| {
            Some((
                l["unit"].as_str()?.to_string(),
                l["amount_micro_usd"].as_u64()?,
            ))
        })
        .collect();
    (lines.contains_key(INPUT) && lines.contains_key(OUTPUT)).then_some(lines)
}

fn listed_price(price: &Value) -> Option<Price> {
    read_price(price).filter(|p| p[INPUT] > 0 || p[OUTPUT] > 0)
}

const REASON: &str = "tokevo CLI";

const TESTED_AT_ONCE: usize = 4;

const SAVED_AT_ONCE: usize = 50;

const UNCHANGED: &str = "none";

struct Checked<'a> {
    plan: &'a Plan,
    body: Value,
    existing: Option<String>,
    models: Vec<String>,
    public_ids: Vec<String>,
    prices: Vec<(Price, &'static str)>,
    current: Prices,
    listed: Prices,
    left_out: BTreeMap<String, usize>,
    refused: Vec<Value>,
    untested: Vec<String>,
}

struct Saved {
    provider_id: String,
    public_ids: Vec<String>,
}

impl Checked<'_> {
    fn refuse(&mut self, model: &str, message: &Value) {
        if let Some(n) = self.models.iter().position(|m| m == model) {
            self.models.remove(n);
            self.prices.remove(n);
            self.public_ids.remove(n);
        }
        self.refused
            .push(json!({"model": model, "message": message}));
    }

    fn change(&self, model: &str, price: &Price) -> &'static str {
        match self.current.get(model) {
            Some(now) if now == price => UNCHANGED,
            Some(_) => "repriced",
            None => "added",
        }
    }

    fn changes(&self) -> bool {
        self.existing.is_none()
            || self
                .models
                .iter()
                .zip(&self.prices)
                .any(|(model, (price, _))| self.change(model, price) != UNCHANGED)
    }

    fn expected(&self) -> Saved {
        Saved {
            provider_id: self.existing.clone().unwrap_or_default(),
            public_ids: self.public_ids.clone(),
        }
    }

    fn report(&self, saved: &Saved) -> Value {
        let plan = self.plan;
        let models: Vec<Value> = self
            .models
            .iter()
            .zip(&self.prices)
            .zip(&saved.public_ids)
            .map(|((model, (price, source)), public)| {
                let mut row = json!({
                    "model": public, "upstream_id": model, "price_source": source,
                    "price_in_per_million": usd_per_million(price[INPUT]),
                    "price_out_per_million": usd_per_million(price[OUTPUT]),
                    "change": self.change(model, price),
                });
                if let Some(listed) = self.listed.get(model).filter(|p| moved(price, p)) {
                    row["listed_in_per_million"] = json!(usd_per_million(listed[INPUT]));
                    row["listed_out_per_million"] = json!(usd_per_million(listed[OUTPUT]));
                }
                row
            })
            .collect();
        let mut report = json!({
            "provider": {"id": saved.provider_id, "name": plan.name, "preset": plan.preset.name, "base_url": plan.base_url,
                "change": if self.existing.is_none() { "added" } else { UNCHANGED }},
            "models": models,
        });
        if plan.auto {
            report["left_out"] = json!(self.left_out);
            report["refused"] = json!(self.refused);
            report["not_tested"] = json!(self.untested);
        }
        report
    }
}

fn moved(price: &Price, listed: &Price) -> bool {
    price[INPUT] != listed[INPUT] || price[OUTPUT] != listed[OUTPUT]
}

pub(super) type ProviderAnswer = (String, Result<(), Failure>);

pub struct Client {
    base: String,
    token: String,
}

fn items(value: &Value, key: &str) -> Vec<Value> {
    value
        .as_array()
        .or_else(|| value[key].as_array())
        .or_else(|| value["data"].as_array())
        .cloned()
        .unwrap_or_default()
}

fn send(
    base: &str,
    method: &str,
    path: &str,
    token: Option<&str>,
    body: Option<&Value>,
) -> Result<HttpResponse, Failure> {
    let mut headers = vec![("Accept".to_string(), "application/json".to_string())];
    if let Some(token) = token {
        headers.push(("Authorization".into(), format!("Bearer {token}")));
    }
    if body.is_some() {
        headers.push(("Content-Type".into(), "application/json".into()));
        headers.push(("Origin".into(), base.to_string()));
    }
    let url = format!("{base}{path}");
    let body = body.map(Value::to_string);
    let mut waited = Duration::ZERO;
    loop {
        let response = http_request(
            method,
            &url,
            headers.clone(),
            body.as_deref(),
            Some(TIMEOUT),
        )
        .map_err(|err| {
            Failure::new(
                format!("cannot reach {base}: {err}"),
                "Start it with `tokevo up`, or pass --url",
            )
        })?;
        let pause = retry_after(&response);
        if response.status != 429 || path == "/v1/chat/completions" || waited + pause > MAX_WAIT {
            return Ok(response);
        }
        std::thread::sleep(pause);
        waited += pause;
    }
}

fn retry_after(response: &HttpResponse) -> Duration {
    let seconds = response
        .headers
        .get("retry-after")
        .and_then(|v| v.trim().parse().ok());
    Duration::from_secs(seconds.unwrap_or(1))
}

fn refused(what: &str, response: &HttpResponse) -> Failure {
    let detail: String = response
        .text()
        .split_whitespace()
        .collect::<Vec<_>>()
        .join(" ")
        .chars()
        .take(300)
        .collect();
    Failure::new(format!("{what}: HTTP {} {detail}", response.status), "")
}

fn require_private(base: &str, secret: &str) -> Result<(), Failure> {
    if is_loopback_url(base) || base.starts_with("https://") {
        return Ok(());
    }
    Err(Failure::new(
        format!("refusing to send the administrator {secret} to {base} without TLS"),
        "Use an https:// address",
    ))
}

impl Client {
    #[cfg(test)]
    pub(super) fn at(url: &str) -> Self {
        Self {
            base: url.to_string(),
            token: "t".into(),
        }
    }

    fn sign_in(base: &str, email: &str, password: &str) -> Result<Self, Failure> {
        require_private(base, "password")?;
        let body = json!({"email": email, "password": password});
        let response = send(base, "POST", "/auth/password/login", None, Some(&body))?;
        let answer = response.json_or_empty();
        if let Some("second_factor" | "second_factor_setup") = answer["status"].as_str() {
            let what = match answer["status"].as_str() {
                Some("second_factor") => "uses an authenticator code to sign in",
                _ => "must set up an authenticator code before signing in",
            };
            return Err(Failure::new(
                format!("the administrator {email} {what}, which this command cannot do"),
                "Set TOKEVO_ADMIN_TOKEN to an administrator's token, and run the command again",
            ));
        }
        match answer["access_token"].as_str() {
            Some(token) if response.ok() => Ok(Self {
                base: base.to_string(),
                token: token.to_string(),
            }),
            _ => Err(Failure::new(
                format!("the administrator sign-in was refused ({})", response.status),
                "If the password was changed, set TOKEVO_LITE_ADMIN_EMAIL and TOKEVO_LITE_ADMIN_PASSWORD, \
                 or an administrator's token in TOKEVO_ADMIN_TOKEN",
            )),
        }
    }

    fn resume(base: &str, email: &str, file: &Path) -> Option<Self> {
        let saved: Value = serde_json::from_str(&std::fs::read_to_string(file).ok()?).ok()?;
        if saved["base"] != base || saved["email"] != email {
            return None;
        }
        let token = saved["token"].as_str()?.to_string();
        let expires = crate::login::decode_jwt_payload(&token).ok()?["exp"].as_i64()?;
        if expires < chrono::Utc::now().timestamp() + SESSION_MARGIN {
            return None;
        }
        let client = Self {
            base: base.to_string(),
            token,
        };
        let known = client.raw("GET", "/v1/me/identity", None).ok()?.ok();
        known.then_some(client)
    }

    pub fn connect(url: Option<&str>, install: &Install) -> Result<Self, Failure> {
        let env = |name: &str| std::env::var(name).ok().filter(|v| !v.trim().is_empty());
        let own = install.web_url();
        let base = url.unwrap_or(&own).trim_end_matches('/').to_string();
        if let Some(token) = env("TOKEVO_ADMIN_TOKEN") {
            require_private(&base, "token")?;
            return Ok(Self {
                base,
                token: token.trim().to_string(),
            });
        }
        if let (Some(email), Some(password)) = (
            env("TOKEVO_LITE_ADMIN_EMAIL"),
            env("TOKEVO_LITE_ADMIN_PASSWORD"),
        ) {
            return Self::sign_in(&base, &email, &password);
        }
        match install.admin_login() {
            Some((email, password)) if base == own => {
                if let Some(client) = Self::resume(&base, &email, &install.session_file()) {
                    return Ok(client);
                }
                let client = Self::sign_in(&base, &email, &password)?;
                let session = json!({"base": base, "email": email, "token": client.token});
                let _ = super::write_private(&install.session_file(), &session.to_string());
                Ok(client)
            }
            _ => Err(Failure::new(
                format!("no administrator sign-in for {base}"),
                "Run `tokevo up`, or set TOKEVO_ADMIN_TOKEN, or TOKEVO_LITE_ADMIN_EMAIL and TOKEVO_LITE_ADMIN_PASSWORD",
            )),
        }
    }

    fn raw(&self, method: &str, path: &str, body: Option<&Value>) -> Result<HttpResponse, Failure> {
        send(&self.base, method, path, Some(&self.token), body)
    }

    pub(super) fn infer(&self, tag: &str, body: &Value) -> Result<HttpResponse, Failure> {
        let headers = vec![
            ("Accept".to_string(), "application/json".to_string()),
            (
                "Authorization".to_string(),
                format!("Bearer {}", self.token),
            ),
            ("Content-Type".to_string(), "application/json".to_string()),
            ("Origin".to_string(), self.base.clone()),
            ("X-Tokevo-Tag".to_string(), tag.to_string()),
        ];
        let url = format!("{}/v1/chat/completions", self.base);
        let body = body.to_string();
        let mut waited = Duration::ZERO;
        loop {
            let response = http_request(
                "POST",
                &url,
                headers.clone(),
                Some(&body),
                Some(ANSWER_TIMEOUT),
            )
            .map_err(|err| Failure::new(err, ""))?;
            let pause = retry_after(&response);
            if response.status != 429 || waited + pause > MAX_WAIT {
                return Ok(response);
            }
            std::thread::sleep(pause);
            waited += pause;
        }
    }

    pub(super) fn call(
        &self,
        what: &str,
        method: &str,
        path: &str,
        body: Option<&Value>,
    ) -> Result<Value, Failure> {
        let response = self.raw(method, path, body)?;
        if !response.ok() {
            return Err(refused(what, &response));
        }
        Ok(response.json_or_empty())
    }

    pub(super) fn organization(&self, new_install: bool) -> Result<Value, Failure> {
        self.call(
            "create your account in core",
            "POST",
            "/v1/me/bootstrap",
            Some(&json!({})),
        )?;
        let find = || -> Result<Option<Value>, Failure> {
            let mut all = items(
                &self.call("list organizations", "GET", "/v1/me/organizations", None)?,
                "organizations",
            );
            let personal = |o: &Value| o["is_personal"] == true;
            if new_install {
                all.retain(|o| !personal(o));
            }
            Ok(all
                .into_iter()
                .min_by_key(|o| (personal(o), plain(&o["id"]).parse().unwrap_or(u64::MAX))))
        };
        let mut found = find()?;
        if found.is_none() {
            self.call(
                "create organization",
                "POST",
                "/v1/organizations",
                Some(&json!({"name": "Tokevo", "template": "api_only"})),
            )?;
            for _ in 0..300 {
                found = find()?;
                if found.is_some() {
                    break;
                }
                std::thread::sleep(Duration::from_millis(100));
            }
        }
        let organization = found.ok_or_else(|| {
            Failure::new("the new organization did not appear within 30s", "Rerun it")
        })?;
        self.call(
            "select organization",
            "PUT",
            "/v1/me/active-organization",
            Some(&json!({"organization_id": organization["id"]})),
        )?;
        Ok(organization)
    }

    fn add_provider(&self, plan: &Plan, dry_run: bool) -> Result<Value, Failure> {
        let checked = self.check_provider(plan)?;
        let saved = match dry_run {
            true => checked.expected(),
            false => self.save_provider(&checked)?,
        };
        Ok(checked.report(&saved))
    }

    fn test_models(&self, checked: &mut Checked, provider: &Value) -> Result<(), Failure> {
        let new: Vec<String> = checked
            .models
            .iter()
            .filter(|m| !checked.current.contains_key(*m))
            .cloned()
            .collect();
        for ids in new.chunks(TESTED_AT_ONCE) {
            let (path, body) = match &checked.plan.connected {
                Some(id) => (
                    format!("/v1/admin/providers/{id}/models/check"),
                    json!({"model_ids": ids}),
                ),
                None => (
                    "/v1/admin/providers/check-models".to_string(),
                    json!({"provider": provider, "model_ids": ids}),
                ),
            };
            let answer = self.call("test the models", "POST", &path, Some(&body))?;
            for row in items(&answer, "data") {
                let model = plain(&row["model_id"]);
                match row["result"].as_str() {
                    Some("refused") => checked.refuse(&model, &row["message"]),
                    Some("unknown") => checked.untested.push(model),
                    _ => {}
                }
            }
        }
        if checked.models.is_empty() {
            let why = checked
                .refused
                .first()
                .map_or(String::new(), |r| plain(&r["message"]));
            return Err(Failure::new(
                format!("none of the provider's models answered: {why}"),
                "Check that the key may use them and has credit. Nothing was saved.",
            ));
        }
        Ok(())
    }

    fn set_up_rest(
        &self,
        organization: &Value,
        summaries: bool,
        dry_run: bool,
    ) -> Result<(Map<String, Value>, bool), Failure> {
        let ask = |what: &str, path: &str, body: Value| {
            self.call(what, "POST", path, Some(&body)).map_err(|err| {
                Failure::new(
                    err.message,
                    "The models are saved. Run the same command again to finish.",
                )
            })
        };
        let groups = ask(
            "set up fallback models",
            "/v1/admin/models/routing-setup",
            json!({"dry_run": dry_run}),
        )?["groups"]
            .take();
        let insights = ask(
            "set up Insights",
            &format!(
                "/v1/admin/organizations/{}/insights-setup",
                plain(&organization["id"])
            ),
            json!({"dry_run": dry_run, "summaries": summaries}),
        )?;
        let changed = insights["writer_change"] == "added"
            || insights["changed"]
                .as_array()
                .is_some_and(|c| !c.is_empty())
            || items(&groups, "groups")
                .iter()
                .any(|g| g["change"] == "added");
        let rest = Map::from_iter([
            ("model_groups".to_string(), groups),
            ("insights".to_string(), insights),
        ]);
        Ok((rest, changed))
    }

    fn connected_plans(&self, summaries: bool) -> Result<Vec<Plan>, Failure> {
        let in_use = self.active_rows()?;
        let providers = items(
            &self.call("list providers", "GET", "/v1/admin/providers", None)?,
            "providers",
        );
        let compatible = presets()
            .into_iter()
            .find(|p| p.name == "compatible")
            .expect("preset");
        Ok(providers
            .iter()
            .filter(|p| {
                let url = p["base_url"].as_str().unwrap_or("").trim_end_matches('/');
                p["active"] == true && !url.is_empty() && url != DEMO_URL && p["vendor"] != "jev"
            })
            .map(|p| {
                let mut prices = in_use
                    .iter()
                    .filter(|r| r["provider_id"] == p["id"])
                    .filter_map(|r| read_price(&r["pricing"]))
                    .peekable();
                let free = prices.peek().is_some() && prices.all(|p| p[INPUT] + p[OUTPUT] == 0);
                Plan {
                    preset: Preset {
                        label: plain(&p["name"]),
                        ..compatible.clone()
                    },
                    base_url: plain(&p["base_url"]).trim_end_matches('/').to_string(),
                    name: plain(&p["name"]),
                    api_key: String::new(),
                    models: Vec::new(),
                    price: free.then(|| price_of("0", "0").expect("a price")),
                    prices: Prices::new(),
                    suggested: true,
                    auto: true,
                    summaries,
                    connected: Some(plain(&p["id"])),
                    explicit: true,
                    detected: Vec::new(),
                }
            })
            .collect())
    }

    fn auto(
        &self,
        organization: &Value,
        summaries: bool,
        dry_run: bool,
        say: &dyn Fn(&str),
    ) -> Result<Value, Failure> {
        let mut providers = Vec::new();
        let mut failed = Vec::new();
        let mut changed = false;
        for plan in self.connected_plans(summaries)? {
            say(&format!("Checking every model of {}", plan.name));
            match self.check_provider(&plan) {
                Ok(checked) => {
                    changed |= checked.changes();
                    providers.push(checked.report(&match dry_run {
                        true => checked.expected(),
                        false => self.save_provider(&checked)?,
                    }));
                }
                Err(err) => failed.push(json!({"name": plan.name, "error": err.message})),
            }
        }
        if providers.is_empty() {
            let why: Vec<String> = failed
                .iter()
                .map(|f| format!("{}: {}", plain(&f["name"]), plain(&f["error"])))
                .collect();
            return Err(Failure::new(
                match why.is_empty() {
                    true => "there is no model provider yet".to_string(),
                    false => why.join("; "),
                },
                "Add one: export OPENAI_API_KEY=... && tokevo admin provider add --preset openai --auto",
            ));
        }
        let (rest, more) = self.set_up_rest(organization, summaries, dry_run)?;
        let mut result = json!({
            "ok": true, "organization": organization["name"], "changed": changed || more,
            "providers": providers, "failed": failed,
        });
        result.as_object_mut().expect("object").extend(rest);
        Ok(result)
    }

    fn check_provider<'a>(&self, plan: &'a Plan) -> Result<Checked<'a>, Failure> {
        let body = json!({
            "name": plan.name, "vendor": plan.preset.vendor, "base_url": plan.base_url,
            "api_key": plan.api_key, "active": true, "category": "llm",
            "auto_enable_new_models": true, "selected_model_ids": plan.models,
        });
        let existing = items(
            &self.call("list providers", "GET", "/v1/admin/providers", None)?,
            "providers",
        );
        let found = existing.iter().find(|p| match &plan.connected {
            Some(id) => p["id"] == id.as_str(),
            None => p["name"] == plan.name.as_str(),
        });
        if let Some(url) = found.and_then(|p| p["base_url"].as_str()) {
            if url.trim_end_matches('/') != plan.base_url {
                return Err(Failure::new(
                    format!("provider \"{}\" already points at {url}", plan.name),
                    "Pass --name to register this endpoint as another provider",
                ));
            }
        }

        let (preview, about) = match &plan.connected {
            Some(id) => (
                format!("/v1/admin/providers/{id}/models/preview"),
                json!({}),
            ),
            None => (
                "/v1/admin/providers/preview-models".to_string(),
                body.clone(),
            ),
        };
        let offered = items(
            &self
                .call(
                    "the provider did not answer",
                    "POST",
                    &preview,
                    Some(&about),
                )
                .map_err(|err| {
                    Failure::new(
                        err.message,
                        "Check the key and the base URL (it must serve GET /models). Nothing was saved.",
                    )
                })?,
            "data",
        );
        let id_of = |m: &Value| {
            m["provider_original_model_id"]
                .as_str()
                .or_else(|| m["model_public_id"].as_str())
                .unwrap_or("")
                .to_string()
        };
        let ids: Vec<String> = offered.iter().map(id_of).collect();
        let some = |list: &[String]| {
            let more = if list.len() > 30 { ", ..." } else { "" };
            format!("{}{more}", list[..list.len().min(30)].join(", "))
        };
        let suggestions: Vec<&Value> = offered
            .iter()
            .filter(|m| m["suggested"] == json!(true))
            .collect();
        let current: BTreeMap<String, Price> = match found {
            Some(provider) => self
                .active_rows()?
                .iter()
                .filter(|r| r["provider_id"] == provider["id"])
                .filter_map(|r| {
                    Some((
                        r["provider_original_model_id"].as_str()?.to_string(),
                        read_price(&r["pricing"])?,
                    ))
                })
                .collect(),
            None => BTreeMap::new(),
        };
        let starting = || -> Vec<String> {
            let known = |m: &Value| {
                plan.price.is_some()
                    || listed_price(&m["pricing"]).is_some()
                    || listed_price(&m["reference_pricing"]).is_some()
            };
            let in_use = |m: &Value| current.contains_key(&id_of(m));
            offered
                .iter()
                .filter(|m| in_use(m) || (m["recommended"] == json!(true) && known(m)))
                .map(id_of)
                .collect()
        };
        let models = match (plan.models.is_empty(), plan.suggested) {
            (false, _) => plan.models.clone(),
            (true, true) if plan.auto && !starting().is_empty() => starting(),
            (true, true) if !suggestions.is_empty() => {
                suggestions.iter().map(|m| id_of(m)).collect()
            }
            _ => {
                return Err(Failure::new(
                    format!(
                        "{} serves {} models; say which to expose",
                        plan.preset.label,
                        ids.len()
                    ),
                    match suggestions.is_empty() {
                        true => format!("Pass --models id1,id2. It offers: {}", some(&ids)),
                        false => format!(
                            "Pass --suggested to add {}, or choose with --models id1,id2. It offers: {}",
                            suggestions
                                .iter()
                                .map(|m| describe(&id_of(m), m))
                                .collect::<Vec<_>>()
                                .join(", "),
                            some(&ids)
                        ),
                    },
                ))
            }
        };
        let missing: Vec<&String> = models.iter().filter(|m| !ids.contains(m)).collect();
        if !missing.is_empty() {
            return Err(Failure::new(
                format!("the provider does not list {missing:?}"),
                format!("It offers: {}", some(&ids)),
            ));
        }
        let mut prices = Vec::new();
        for model in &models {
            let listed = offered.iter().find(|m| &id_of(m) == model);
            let preset = plan.preset.models.iter().find(|m| &m.0 == model);
            let reference = listed.and_then(|m| listed_price(&m["reference_pricing"]));
            let price = match (plan.prices.get(model).or(plan.price.as_ref()), preset) {
                (Some(price), _) => Some((price.clone(), "given")),
                _ if current.contains_key(model) => Some((current[model].clone(), "current")),
                (None, Some(m)) => Some((price_of(&m.1, &m.2)?, "demo")),
                (None, None) => listed
                    .and_then(|m| listed_price(&m["pricing"]))
                    .map(|p| (p, "provider"))
                    .or_else(|| {
                        let source = match listed?["reference_pricing_source"].as_str() {
                            Some("provider") => "provider",
                            _ => "public_list",
                        };
                        let price = reference.clone().filter(|_| plan.suggested)?;
                        Some((price, source))
                    }),
            };
            prices.push(price.ok_or_else(|| {
                let suggestion = reference.as_ref().map_or(String::new(), |_| {
                    format!(
                        "Pass --suggested to accept {}, or give your own. ",
                        describe(model, listed.expect("it has a price"))
                    )
                });
                Failure::new(
                    format!("no price for {model}"),
                    format!(
                        "{suggestion}Pass --price-in and --price-out (USD per 1M tokens; 0 for a self-hosted model). Prices: {}. \
                         An unpriced model would be reported at an invented rate, so none is left unpriced.",
                        plan.preset.price_help
                    ),
                )
            })?);
        }
        let listed = models
            .iter()
            .filter(|m| current.contains_key(*m))
            .filter_map(|m| {
                let row = offered.iter().find(|o| &id_of(o) == m)?;
                let price = listed_price(&row["pricing"])
                    .or_else(|| listed_price(&row["reference_pricing"]))?;
                Some((m.clone(), price))
            })
            .collect();
        let mut left_out = BTreeMap::new();
        for row in offered.iter().filter(|m| !models.contains(&id_of(m))) {
            let reason = row["left_out"].as_str().unwrap_or("no_price");
            *left_out.entry(reason.to_string()).or_insert(0) += 1;
        }
        let provider = body.clone();
        let mut checked = Checked {
            plan,
            body,
            existing: found.map(|p| plain(&p["id"])),
            public_ids: models
                .iter()
                .map(|model| {
                    offered
                        .iter()
                        .find(|m| &id_of(m) == model)
                        .and_then(|m| m["model_public_id"].as_str())
                        .unwrap_or(model)
                        .to_string()
                })
                .collect(),
            models,
            prices,
            current,
            listed,
            left_out,
            refused: Vec::new(),
            untested: Vec::new(),
        };
        if plan.auto {
            self.test_models(&mut checked, &provider)?;
        }
        checked.body["selected_model_ids"] = json!(checked.models);
        Ok(checked)
    }

    fn save_provider(&self, checked: &Checked) -> Result<Saved, Failure> {
        let Checked {
            plan,
            body,
            models,
            prices,
            ..
        } = checked;
        let provider_id = match &checked.existing {
            Some(id) => {
                if plan.connected.is_none() {
                    self.call(
                        "update provider key",
                        "PATCH",
                        &format!("/v1/admin/providers/{id}"),
                        Some(&json!({"api_key": plan.api_key})),
                    )?;
                }
                self.call(
                    "sync provider models",
                    "POST",
                    &format!("/v1/admin/providers/{id}/sync"),
                    Some(&json!({"auto_enable_new_models": true, "selected_model_ids": models})),
                )?;
                id.clone()
            }
            None => {
                let created = self.call(
                    "register provider",
                    "POST",
                    "/v1/admin/providers",
                    Some(body),
                )?;
                created["id"]
                    .as_str()
                    .or_else(|| created["data"]["id"].as_str())
                    .ok_or_else(|| Failure::new("the new provider has no id", ""))?
                    .to_string()
            }
        };

        if plan.auto {
            let public_ids = self.publish_all(&provider_id, models, prices)?;
            return Ok(Saved {
                provider_id,
                public_ids,
            });
        }
        self.publish_discovered(&provider_id, models, prices)?;
        let mut public_ids = Vec::new();
        for (model, (price, _)) in models.iter().zip(prices) {
            public_ids.push(self.price_model(&provider_id, model, price)?);
        }
        Ok(Saved {
            provider_id,
            public_ids,
        })
    }

    fn apply(
        &self,
        file: &SetupFile,
        organization: &Value,
        dry_run: bool,
    ) -> Result<Map<String, Value>, Failure> {
        let checked: Vec<Checked> = file
            .providers
            .iter()
            .map(|plan| self.check_provider(plan))
            .collect::<Result<_, _>>()?;
        if let Some(routing) = &file.routing {
            self.check_classifier(organization, routing)?;
        }
        let mut changed = checked.iter().any(Checked::changes);
        let mut providers = Vec::new();
        for provider in &checked {
            providers.push(provider.report(&match dry_run {
                true => provider.expected(),
                false => self.save_provider(provider)?,
            }));
        }
        let mut limits = Vec::new();
        for (allocation, amount) in &file.limits {
            let change = self.set_limit(organization, allocation, amount, dry_run)?;
            changed |= change != UNCHANGED;
            limits.push(json!({
                "for": if *allocation == "per_user" { "each_person" } else { "organization" },
                "usd_per_month": amount, "change": change,
            }));
        }
        let mut result = Map::new();
        result.insert("organization".into(), organization["name"].clone());
        result.insert("changed".into(), json!(changed));
        result.insert("providers".into(), json!(providers));
        result.insert("limits".into(), json!(limits));
        if let Some(routing) = &file.routing {
            let change = self.set_routing(organization, routing, dry_run)?;
            result["changed"] = json!(changed || change != UNCHANGED);
            result.insert("routing".into(), json!({"change": change}));
        }
        if file.providers.iter().any(|p| p.auto) {
            let (rest, more) = self.set_up_rest(organization, file.summaries, dry_run)?;
            if more {
                result["changed"] = json!(true);
            }
            result.extend(rest);
        }
        Ok(result)
    }

    pub(super) fn routing_policy(
        &self,
        organization: &Value,
        routing: &Routing,
        stored: &Value,
    ) -> Result<Value, Failure> {
        let teams = match routing.names_teams() {
            true => {
                let path = format!(
                    "/v1/admin/organizations/{}/teams",
                    plain(&organization["id"])
                );
                items(&self.call("list teams", "GET", &path, None)?, "data")
            }
            false => Vec::new(),
        };
        routing.policy(stored, &teams)
    }

    fn check_classifier(&self, organization: &Value, routing: &Routing) -> Result<(), Failure> {
        let stored = self.call(
            "read the routing policy",
            "GET",
            "/v1/admin/models/router",
            None,
        )?;
        let policy = self.routing_policy(organization, routing, &stored)?;
        let classifier = plain(&policy["classifier_model"]);
        if self
            .provider_rows()?
            .iter()
            .any(|row| row["model_public_id"] == classifier.as_str())
        {
            return Ok(());
        }
        Err(Failure::new(
            format!("routing needs the classifier {classifier}, and no provider serves it"),
            "Add a provider of kind jev in the platform console, or name another classifier under routing",
        ))
    }

    fn set_routing(
        &self,
        organization: &Value,
        routing: &Routing,
        dry_run: bool,
    ) -> Result<&'static str, Failure> {
        let base = "/v1/admin/models/router";
        let stored = self.call("read the routing policy", "GET", base, None)?;
        let policy = self.routing_policy(organization, routing, &stored)?;
        let change = match &stored["platform"] {
            Value::Null => "added",
            platform if routing::differs(&policy, platform) => "updated",
            _ => return Ok(UNCHANGED),
        };
        if !dry_run {
            let saved = self.call(
                "save the routing policy",
                "PUT",
                &format!("{base}/platform"),
                Some(&policy),
            )?;
            let ignored = routing::ignored(&policy, &saved);
            if !ignored.is_empty() {
                return Err(Failure::new(
                    format!(
                        "this server is too old for {}: the policy was saved without it",
                        ignored.join(", ")
                    ),
                    "Upgrade the server (tokevo up --upgrade), then apply the file again",
                ));
            }
        }
        Ok(change)
    }

    fn set_limit(
        &self,
        organization: &Value,
        allocation: &str,
        amount: &str,
        dry_run: bool,
    ) -> Result<&'static str, Failure> {
        let base = "/v1/admin/active-org/usage-limits/policies";
        let scope = format!("expected_organization_id={}", plain(&organization["id"]));
        let policies = items(
            &self.call("list limits", "GET", &format!("{base}?{scope}"), None)?,
            "policies",
        );
        let unset = |p: &Value, key: &str| match &p[key] {
            Value::Null => true,
            Value::String(s) => s.is_empty(),
            Value::Array(a) => a.is_empty(),
            other => *other == json!(false),
        };
        let mine = policies.iter().find(|p| {
            p["scope_kind"] == "organization"
                && p["allocation"] == allocation
                && p["window_kind"] == "calendar_month"
                && p["enforcement_mode"] == "block"
                && p["enabled"] == true
                && !p["limit_usd"].is_null()
                && [
                    "exclude_org_key",
                    "model_ids",
                    "model_patterns",
                    "provider",
                    "model",
                    "source",
                    "tag_match",
                    "tag_key",
                ]
                .iter()
                .all(|key| unset(p, key))
        });
        let change = match mine {
            Some(p) if setup_file::usd(&plain(&p["limit_usd"])).is_ok_and(|now| now == amount) => {
                return Ok(UNCHANGED)
            }
            Some(_) => "updated",
            None => "added",
        };
        if dry_run {
            return Ok(change);
        }
        match mine {
            Some(p) => self.call(
                "change the limit",
                "PATCH",
                &format!("{base}/{}?{scope}", plain(&p["id"])),
                Some(&json!({"limit_usd": amount})),
            )?,
            None => {
                let name = match allocation {
                    "per_user" => "Monthly limit per person",
                    _ => "Monthly limit",
                };
                self.call(
                    "add the limit",
                    "POST",
                    &format!("{base}?{scope}"),
                    Some(&json!({
                        "scope_kind": "organization", "scope_id": organization["id"], "allocation": allocation,
                        "window_kind": "calendar_month", "time_zone": "UTC", "name": name,
                        "limit_usd": amount, "enforcement_mode": "block", "enabled": true,
                    })),
                )?
            }
        };
        Ok(change)
    }

    fn provider_rows(&self) -> Result<Vec<Value>, Failure> {
        const PAGE: usize = 100;
        let mut rows = Vec::new();
        loop {
            let path = format!(
                "/v1/admin/models/provider-models?order=asc&limit={PAGE}&offset={}",
                rows.len(),
            );
            let page = items(
                &self.call("list provider models", "GET", &path, None)?,
                "data",
            );
            let last = page.len() < PAGE;
            rows.extend(page);
            if last {
                return Ok(rows);
            }
        }
    }

    fn active_rows(&self) -> Result<Vec<Value>, Failure> {
        let mut rows = self.provider_rows()?;
        rows.retain(|r| r["active"] == true && r["provider_id"] != "prov_tokevoinhouse");
        Ok(rows)
    }

    fn served_model(&self) -> Result<Option<String>, Failure> {
        Ok(self
            .active_rows()?
            .iter()
            .find(|r| read_price(&r["pricing"]).is_some())
            .and_then(|r| r["model_public_id"].as_str().map(str::to_string)))
    }

    pub(super) fn unpriced_models(&self) -> Result<Vec<String>, Failure> {
        Ok(self
            .active_rows()?
            .iter()
            .filter(|r| r["pricing"]["lines"].as_array().is_none_or(Vec::is_empty))
            .map(|r| plain(&r["model_public_id"]))
            .collect())
    }

    pub(super) fn provider_answers(&self) -> Result<Vec<ProviderAnswer>, Failure> {
        let providers = items(
            &self.call("list providers", "GET", "/v1/admin/providers", None)?,
            "providers",
        );
        Ok(providers
            .iter()
            .filter(|p| {
                p["active"] == true && p["base_url"].as_str().is_some_and(|u| !u.is_empty())
            })
            .map(|p| {
                let path = format!("/v1/admin/providers/{}/models/preview", plain(&p["id"]));
                let answer = self.call("it did not answer", "POST", &path, Some(&json!({})));
                (plain(&p["name"]), answer.map(|_| ()))
            })
            .collect())
    }

    fn internal_id(&self, provider_id: &str) -> Result<Value, Failure> {
        Ok(items(
            &self.call("list providers", "GET", "/v1/admin/providers", None)?,
            "providers",
        )
        .into_iter()
        .find(|p| p["id"] == provider_id)
        .map(|p| p["internal_id"].clone())
        .unwrap_or_default())
    }

    fn publish_all(
        &self,
        provider_id: &str,
        models: &[String],
        prices: &[(Price, &str)],
    ) -> Result<Vec<String>, Failure> {
        let choices: Vec<Value> = models
            .iter()
            .zip(prices)
            .map(|(model, (price, _))| json!({"model_id": model, "price": price_body(price)}))
            .collect();
        let provider = self.internal_id(provider_id)?;
        let mut public_ids = Vec::new();
        for part in choices.chunks(SAVED_AT_ONCE) {
            let answer = self.call(
                "price and publish the models",
                "POST",
                "/v1/admin/models/manage/publish",
                Some(&json!({"provider_id": provider, "models": part, "reason": REASON})),
            )?;
            for row in items(&answer, "data") {
                match row["public_id"].as_str() {
                    Some(public) => public_ids.push(public.to_string()),
                    None => {
                        return Err(Failure::new(
                            format!(
                                "{} was not saved: {}",
                                plain(&row["model_id"]),
                                plain(&row["error"])
                            ),
                            "The models before it are saved. Run it again to continue.",
                        ))
                    }
                }
            }
        }
        Ok(public_ids)
    }

    fn publish_discovered(
        &self,
        provider_id: &str,
        models: &[String],
        prices: &[(Price, &str)],
    ) -> Result<(), Failure> {
        let rows = self.provider_rows()?;
        let offered = |model: &str| {
            rows.iter().any(|r| {
                r["provider_id"] == provider_id && r["provider_original_model_id"] == model
            })
        };
        let new: Vec<_> = models
            .iter()
            .zip(prices)
            .filter(|(m, _)| !offered(m))
            .collect();
        if new.is_empty() {
            return Ok(());
        }
        let provider = plain(&self.internal_id(provider_id)?);
        let manage = "/v1/admin/models/manage";
        let inbox = items(
            &self.call(
                "read the discovery inbox",
                "GET",
                &format!("{manage}/discovery?view=new&provider_id={provider}"),
                None,
            )?,
            "data",
        );
        for (model, (price, _)) in new {
            let found = inbox
                .iter()
                .find(|d| d["upstream_model_id"] == model.as_str())
                .ok_or_else(|| {
                    Failure::new(
                        format!("the catalog has no row for {model} after the sync"),
                        "",
                    )
                })?;
            let public = found["suggested_model_public_id"]
                .as_str()
                .unwrap_or(model)
                .to_string();
            let query: String = url::form_urlencoded::Serializer::new(String::new())
                .append_pair("q", &public)
                .finish();
            let known = items(
                &self.call(
                    "find model",
                    "GET",
                    &format!("{manage}/models?{query}"),
                    None,
                )?,
                "data",
            )
            .into_iter()
            .find(|m| m["public_id"] == public.as_str());
            let entry = match known {
                Some(entry) => entry,
                None => self.call(
                    "create model",
                    "POST",
                    &format!("{manage}/models"),
                    Some(&json!({
                        "public_id": public, "discovered_model_id": found["id"],
                        "default_price": price_body(price), "reason": REASON,
                    })),
                )?,
            };
            self.call(
                "add the provider's offering",
                "POST",
                &format!("{manage}/models/{}/offerings", plain(&entry["id"])),
                Some(
                    &json!({"discovered_model_id": found["id"], "active": false, "reason": REASON}),
                ),
            )?;
        }
        Ok(())
    }

    fn price_model(
        &self,
        provider_id: &str,
        model: &str,
        price: &Price,
    ) -> Result<String, Failure> {
        let mine = |row: &Value| {
            row["provider_id"] == provider_id && row["provider_original_model_id"] == model
        };
        let row = self
            .provider_rows()?
            .into_iter()
            .find(|r| mine(r))
            .ok_or_else(|| {
                Failure::new(
                    format!("the catalog has no row for {model} after the sync"),
                    "",
                )
            })?;
        let public = row["model_public_id"].as_str().unwrap_or("").to_string();
        let manage = "/v1/admin/models/manage";
        let query: String = url::form_urlencoded::Serializer::new(String::new())
            .append_pair("q", &public)
            .finish();
        let mut target = None;
        for candidate in items(
            &self.call(
                "find model",
                "GET",
                &format!("{manage}/models?{query}"),
                None,
            )?,
            "data",
        ) {
            let detail = self.call(
                "read model",
                "GET",
                &format!("{manage}/models/{}", plain(&candidate["id"])),
                None,
            )?;
            let offering = detail["offerings"]
                .as_array()
                .into_iter()
                .flatten()
                .find(|o| o["public_id"] == row["id"])
                .cloned();
            if let Some(offering) = offering {
                target = Some((detail["model"].clone(), offering));
                break;
            }
        }
        let (entry, offering) = target
            .ok_or_else(|| Failure::new(format!("{public} is not in the model catalog"), ""))?;
        let model_id = plain(&entry["id"]);
        let reason = REASON;
        let before = read_price(&row["pricing"]);
        if before.as_ref() != Some(price) {
            self.call(
                "price model",
                "POST",
                &format!("{manage}/models/{model_id}/prices"),
                Some(&json!({"offering_id": offering["id"], "price": price_body(price), "reason": reason})),
            )?;
        }
        let detail = self.call(
            "read model",
            "GET",
            &format!("{manage}/models/{model_id}"),
            None,
        )?;
        let cost = detail["offerings"]
            .as_array()
            .into_iter()
            .flatten()
            .find(|o| o["id"] == offering["id"])
            .map(|o| o["cost"].clone())
            .unwrap_or_default();
        let uncosted = cost["price"].is_null() && offering["active"] != json!(true);
        let follows = cost["source"] != "synced"
            && before.is_some()
            && read_price(&cost["price"]) == before
            && before.as_ref() != Some(price);
        if uncosted || follows {
            self.call(
                "set model cost",
                "POST",
                &format!("{manage}/offerings/{}/costs", plain(&offering["id"])),
                Some(&json!({"price": price_body(price), "reason": reason})),
            )?;
        }
        if offering["active"] != json!(true) {
            self.call(
                "switch model on",
                "PATCH",
                &format!("{manage}/offerings/{}", plain(&offering["id"])),
                Some(&json!({"active": true, "reason": reason})),
            )?;
        }
        if entry["lifecycle"].as_str().is_some_and(|l| l != "live") {
            self.call(
                "publish model",
                "POST",
                &format!("{manage}/models/{model_id}/lifecycle"),
                Some(&json!({"to": "live", "reason": reason})),
            )?;
        }
        let priced = self
            .provider_rows()?
            .into_iter()
            .find(|r| mine(r))
            .and_then(|r| read_price(&r["pricing"]));
        if priced.as_ref() != Some(price) {
            return Err(Failure::new(
                format!("{public} did not take its price"),
                "Set it in the console under Models",
            ));
        }
        Ok(public)
    }

    fn create_key(&self, organization: &Value, name: &str) -> Result<Value, Failure> {
        let created = self.call(
            "create API key",
            "POST",
            "/auth/api-keys",
            Some(
                &json!({"name": name, "organization_id": organization["id"], "kind": "inference"}),
            ),
        )?;
        if created["key"].as_str().is_none_or(str::is_empty) {
            return Err(Failure::new("the new API key came without its secret", ""));
        }
        Ok(created)
    }
}

fn describe(id: &str, listed: &Value) -> String {
    let price =
        listed_price(&listed["pricing"]).or_else(|| listed_price(&listed["reference_pricing"]));
    match price {
        Some(p) => format!(
            "{id} ({} in, {} out)",
            usd_per_million(p[INPUT]),
            usd_per_million(p[OUTPUT])
        ),
        None => format!("{id} (no price known)"),
    }
}

pub(super) fn plain(value: &Value) -> String {
    value
        .as_str()
        .map(str::to_string)
        .unwrap_or_else(|| value.to_string())
}

pub(super) fn key_models(base: &str, key: &str) -> Result<Option<Vec<String>>, Failure> {
    let response = send(base, "GET", "/v1/models", Some(key), None)?;
    if matches!(response.status, 401 | 403) {
        return Ok(None);
    }
    if !response.ok() {
        return Err(refused("list models", &response));
    }
    Ok(Some(
        items(&response.json_or_empty(), "data")
            .iter()
            .filter_map(|m| m["id"].as_str().map(str::to_string))
            .collect(),
    ))
}

fn open_wallet(install: &Install, key: Option<&str>) {
    if install.billing() {
        let _ = send(&install.web_url(), "GET", "/v1/billing/credits", key, None);
    }
}

pub fn onboard(
    install: &Install,
    plan: &Plan,
    file: Option<&SetupFile>,
    say: &dyn Fn(&str),
) -> Result<Map<String, Value>, Failure> {
    let base = install.web_url();
    let mut result = Map::new();
    let saved = install.saved_key();
    let serving = match saved.as_deref() {
        Some(key) => key_models(&base, key)?,
        None => None,
    };
    let mut key = saved.filter(|_| serving.is_some());
    let mut model = serving.and_then(|models| models.into_iter().next());
    if key.is_none() || model.is_none() || plan.explicit || file.is_some() {
        let client = Client::connect(None, install)?;
        let served = client.served_model()?;
        let organization = client.organization(key.is_none() && served.is_none())?;
        if let Some(file) = file {
            say("Applying the setup file");
            result.extend(client.apply(file, &organization, false)?);
        }
        let kept = match (plan.explicit, file) {
            (true, _) => None,
            (false, Some(_)) => client.served_model()?,
            (false, None) => served,
        };
        if kept.is_some() {
            model = kept;
        } else {
            say(&format!("Setting up {}", plan.preset.label));
            let added = client.add_provider(plan, false)?;
            model = added["models"][0]["model"].as_str().map(str::to_string);
            result.extend(added.as_object().cloned().unwrap_or_default());
            if plan.auto {
                say("Setting up fallback models and Insights");
                result.extend(client.set_up_rest(&organization, plan.summaries, false)?.0);
            }
        }
        if key.is_none() {
            let created = client.create_key(&organization, "tokevo-up")?;
            let secret = plain(&created["key"]);
            install.save_key(&secret)?;
            key = Some(secret);
        }
        open_wallet(install, key.as_deref());
        let probe = json!({"model": model, "messages": [{"role": "user", "content": "Say hello in five words."}], "max_tokens": 16});
        let reply = send(
            &base,
            "POST",
            "/v1/chat/completions",
            key.as_deref(),
            Some(&probe),
        )?;
        result.insert("verified".into(), json!(reply.ok()));
        if !reply.ok() {
            result.insert(
                "warning".into(),
                json!(refused("a test request to the model was refused", &reply).message),
            );
        }
    } else {
        open_wallet(install, key.as_deref());
    }
    let mut next = Vec::new();
    if !plan.explicit && file.is_none() {
        for name in &plan.detected {
            next.push(format!(
                "A key for '{name}' is set. Add it with its current models at list prices, fallback and Insights: tokevo admin provider add --preset {name} --auto"
            ));
        }
        if next.is_empty() && plan.preset.name == "demo" && result.contains_key("provider") {
            next.push(
                "Replies are synthetic until you add a provider: export OPENAI_API_KEY=... && tokevo admin provider add --preset openai --auto"
                    .to_string(),
            );
        }
    }
    result.insert("api_key".into(), json!(key));
    result.insert("model".into(), json!(model));
    result.insert("next".into(), json!(next));
    Ok(result)
}

pub fn serve_computer(base: &str, options: &ProviderOptions) -> Result<(), Failure> {
    let plan = plan(options, &|_| None)?;
    let client = Client::connect(Some(base), &Install::open(super::default_home())?)?;
    client.add_provider(&plan, false).map(|_| ())
}

pub enum AdminCommand {
    ProviderList,
    ProviderAdd {
        options: ProviderOptions,
        dry_run: bool,
    },
    Auto {
        summaries: bool,
        dry_run: bool,
    },
    Apply {
        file: std::path::PathBuf,
        dry_run: bool,
    },
    ModelList,
    Eval(EvalOptions),
    KeyList,
    KeyCreate(String),
    Api {
        method: String,
        path: String,
        data: Option<String>,
    },
}

pub fn run(url: Option<&str>, command: &AdminCommand) -> ! {
    let result =
        Install::open(super::default_home()).and_then(|install| execute(url, &install, command));
    match result {
        Ok(value) => {
            println!("{}", serde_json::to_string_pretty(&value).expect("json"));
            let failed = matches!(command, AdminCommand::Eval(_)) && value["ok"] == false;
            std::process::exit(i32::from(failed));
        }
        Err(err) => {
            println!(
                "{}",
                serde_json::to_string_pretty(&super::failure_json(&err)).expect("json")
            );
            std::process::exit(1);
        }
    }
}

fn execute(url: Option<&str>, install: &Install, command: &AdminCommand) -> Result<Value, Failure> {
    let planned = match command {
        AdminCommand::ProviderAdd { options, .. } => {
            if !options.any() {
                return Err(Failure::new(
                    "say which provider to add",
                    "Pass --preset, for example --preset openai --auto",
                ));
            }
            Some(plan(options, &|name| std::env::var(name).ok())?)
        }
        AdminCommand::Api { path, data, .. } => {
            if !path.starts_with('/') || path.starts_with("//") {
                return Err(Failure::new(
                    format!("'{path}' is not an API path"),
                    "Start it with /, as in /v1/admin/status. All paths: /openapi.json",
                ));
            }
            if let Some(data) = data {
                serde_json::from_str::<Value>(data)
                    .map_err(|err| Failure::new(format!("--data is not JSON: {err}"), ""))?;
            }
            None
        }
        _ => None,
    };
    let file = match command {
        AdminCommand::Apply { file, .. } => Some(setup_file::read(file)?),
        _ => None,
    };
    let evaluation = match command {
        AdminCommand::Eval(options) => Some(eval::prepare(options)?),
        _ => None,
    };
    let client = Client::connect(url, install)?;
    match command {
        AdminCommand::ProviderList => {
            client.call("list providers", "GET", "/v1/admin/providers", None)
        }
        AdminCommand::ProviderAdd { dry_run, .. } => {
            let plan = planned.as_ref().expect("planned");
            let mut result = client.add_provider(plan, *dry_run)?;
            if plan.auto {
                let organization = client.organization(false)?;
                let (rest, _) = client.set_up_rest(&organization, plan.summaries, *dry_run)?;
                result.as_object_mut().expect("object").extend(rest);
            }
            Ok(result)
        }
        AdminCommand::Auto { summaries, dry_run } => {
            let organization = client.organization(false)?;
            client.auto(&organization, *summaries, *dry_run, &|line| {
                eprintln!("{line}")
            })
        }
        AdminCommand::Apply { dry_run, .. } => {
            let organization = client.organization(false)?;
            let mut result = Map::from_iter([("ok".to_string(), json!(true))]);
            let file = file.expect("read before signing in");
            result.extend(client.apply(&file, &organization, *dry_run)?);
            Ok(Value::Object(result))
        }
        AdminCommand::Eval(options) => {
            let ready = evaluation.expect("read before signing in");
            eval::run(&client, options, ready, &|line| eprintln!("{line}"))
        }
        AdminCommand::ModelList => Ok(json!({"data": client.provider_rows()?})),
        AdminCommand::KeyList => client.call("list API keys", "GET", "/auth/api-keys", None),
        AdminCommand::KeyCreate(name) => {
            let organization = client.organization(false)?;
            client.create_key(&organization, name)
        }
        AdminCommand::Api { method, path, data } => {
            let body = data
                .as_deref()
                .map(|d| serde_json::from_str::<Value>(d).expect("checked"));
            let response = client.raw(&method.to_ascii_uppercase(), path, body.as_ref())?;
            if !response.ok() {
                return Err(refused(&format!("{method} {path}"), &response));
            }
            if response.body.is_empty() {
                return Ok(json!({"ok": true, "status": response.status}));
            }
            serde_json::from_slice(&response.body)
                .map_err(|_| Failure::new(format!("{path} did not answer JSON"), ""))
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::{json as reply, serve};
    use std::sync::{Arc, Mutex};

    fn no_env(_: &str) -> Option<String> {
        None
    }

    fn openai_env(name: &str) -> Option<String> {
        (name == "OPENAI_API_KEY").then(|| "sk-provider".to_string())
    }

    #[test]
    fn a_started_install_has_its_wallet_when_billing_is_on() {
        for billing in [true, false] {
            let seen = Arc::new(Mutex::new(Vec::new()));
            let calls = Arc::clone(&seen);
            let server = serve(move |request| {
                calls.lock().unwrap().push(request.path.clone());
                reply(200, json!({"data": [{"id": "m"}]}))
            });
            let dir = tempfile::tempdir().unwrap();
            let mut install = Install::open(dir.path().to_path_buf()).unwrap();
            let port: u16 = server.url.rsplit(':').next().unwrap().parse().unwrap();
            install.state.insert("web_port".into(), json!(port));
            install.state.insert("billing".into(), json!(billing));
            install.save_key("sk_saved").unwrap();
            let plan = plan(&ProviderOptions::default(), &no_env).unwrap();
            let result = onboard(&install, &plan, None, &|_| {}).unwrap();
            assert_eq!(result["model"], "m");
            let asked = seen
                .lock()
                .unwrap()
                .iter()
                .any(|p| p == "/v1/billing/credits");
            assert_eq!(asked, billing);
        }
    }

    #[test]
    fn the_install_signs_in_once_until_its_session_ends() {
        use base64::Engine;
        let payload = base64::engine::general_purpose::URL_SAFE_NO_PAD
            .encode(json!({"exp": chrono::Utc::now().timestamp() + 3600}).to_string());
        let token = format!("h.{payload}.s");
        let sign_ins = Arc::new(Mutex::new(0));
        let alive = Arc::new(Mutex::new(true));
        let (count, valid, issued) = (sign_ins.clone(), alive.clone(), token.clone());
        let server = serve(move |request| match request.path.as_str() {
            "/auth/password/login" => {
                *count.lock().unwrap() += 1;
                reply(200, json!({"access_token": issued}))
            }
            _ if *valid.lock().unwrap() => reply(200, json!({})),
            _ => reply(401, json!({})),
        });
        let dir = tempfile::tempdir().unwrap();
        let mut install = Install::open(dir.path().to_path_buf()).unwrap();
        let port: u16 = server.url.rsplit(':').next().unwrap().parse().unwrap();
        install.state.insert("web_port".into(), json!(port));
        install.state.insert("admin_email".into(), json!("a@b.c"));
        install.state.insert("admin_password".into(), json!("p"));
        for _ in 0..3 {
            assert_eq!(Client::connect(None, &install).unwrap().token, token);
        }
        assert_eq!(*sign_ins.lock().unwrap(), 1);
        *alive.lock().unwrap() = false;
        Client::connect(None, &install).unwrap();
        assert_eq!(
            *sign_ins.lock().unwrap(),
            2,
            "a refused session is replaced"
        );
    }

    #[test]
    fn prices_convert_exactly() {
        for (usd, micro) in [
            ("2.5", 2500),
            ("0", 0),
            ("0.075", 75),
            ("10.000", 10_000),
            ("1000", 1_000_000),
        ] {
            assert_eq!(micro_per_1k(usd).unwrap(), micro, "{usd}");
        }
        for bad in ["", "-1", "1e3", "0.0001", "free", ".5", "1.2.3"] {
            assert!(micro_per_1k(bad).is_err(), "{bad}");
        }
        assert_eq!(usd_per_million(2500), "2.5");
        assert_eq!(usd_per_million(10_000), "10");
        assert_eq!(usd_per_million(0), "0");
    }

    #[test]
    fn defaults_to_the_demo_and_reports_the_keys_it_found() {
        let plan = plan(&ProviderOptions::default(), &openai_env).unwrap();
        assert_eq!(plan.preset.name, "demo");
        assert_eq!(plan.base_url, DEMO_URL);
        assert_eq!(plan.detected, ["openai"]);
        assert!(!plan.explicit);
    }

    #[test]
    fn one_key_in_the_environment_with_a_model_picks_that_provider() {
        let options = ProviderOptions {
            models: vec!["m".into()],
            price_in: Some("1".into()),
            price_out: Some("2".into()),
            ..Default::default()
        };
        let chosen = plan(&options, &openai_env).unwrap();
        assert_eq!(chosen.preset.name, "openai");
        assert_eq!(chosen.api_key, "sk-provider");
        assert_eq!(chosen.price, Some(price_of("1", "2").unwrap()));
        assert!(plan(&options, &no_env).is_err());
        let both = |name: &str| {
            ["OPENAI_API_KEY", "ANTHROPIC_API_KEY"]
                .contains(&name)
                .then(|| "k".to_string())
        };
        assert!(plan(&options, &both)
            .unwrap_err()
            .hint
            .contains("anthropic"));
    }

    #[test]
    fn refuses_a_missing_key_an_unknown_preset_and_half_a_price() {
        let preset = |name: &str| ProviderOptions {
            preset: Some(name.into()),
            ..Default::default()
        };
        assert!(plan(&preset("openai"), &no_env)
            .unwrap_err()
            .message
            .contains("OPENAI_API_KEY"));
        assert!(plan(&preset("nope"), &no_env)
            .unwrap_err()
            .hint
            .contains("demo"));
        assert!(plan(&preset("compatible"), &no_env)
            .unwrap_err()
            .hint
            .contains("--base-url"));
        let half = ProviderOptions {
            price_in: Some("1".into()),
            ..preset("demo")
        };
        assert!(plan(&half, &no_env).is_err());
    }

    #[test]
    fn the_password_goes_only_to_loopback_or_tls() {
        for url in [
            "http://10.0.0.5:8080",
            "http://localhost.evil.example",
            "http://127.0.0.1.evil.example",
        ] {
            let err = Client::sign_in(url, "a", "b").err().unwrap();
            assert!(
                err.message.contains("without TLS"),
                "{url}: {}",
                err.message
            );
        }
        assert!(
            is_loopback_url("http://localhost:8080")
                && is_loopback_url("http://127.0.0.1")
                && is_loopback_url("http://[::1]:1")
        );
    }

    #[test]
    fn an_administrator_with_an_authenticator_is_told_to_use_a_token() {
        for status in ["second_factor", "second_factor_setup"] {
            let server = serve(move |_| reply(200, json!({"status": status, "challenge": "c"})));
            let err = Client::sign_in(&server.url, "owner@example.com", "p")
                .err()
                .unwrap();
            assert!(err.message.contains("authenticator"), "{}", err.message);
            assert!(err.hint.contains("TOKEVO_ADMIN_TOKEN"), "{}", err.hint);
        }
    }

    #[test]
    fn an_administrator_token_goes_only_to_loopback_or_tls() {
        let _home = crate::config::tests::isolated_home();
        let dir = tempfile::tempdir().unwrap();
        let install = Install::open(dir.path().join("lite")).unwrap();
        std::env::set_var("TOKEVO_ADMIN_TOKEN", "fixture");
        let plain = Client::connect(Some("http://10.0.0.5:8080"), &install);
        let local = Client::connect(Some("http://127.0.0.1:8080"), &install);
        let tls = Client::connect(Some("https://gateway.example.com"), &install);
        std::env::remove_var("TOKEVO_ADMIN_TOKEN");
        assert!(plain.err().unwrap().message.contains("without TLS"));
        assert!(local.is_ok() && tls.is_ok());
    }

    fn client(url: &str) -> Client {
        Client::at(url)
    }

    #[test]
    fn an_unpriced_model_is_refused_before_the_provider_is_saved() {
        let seen = Arc::new(Mutex::new(Vec::new()));
        let log = seen.clone();
        let server = serve(move |r| {
            log.lock().unwrap().push(format!("{} {}", r.method, r.path));
            match r.path.as_str() {
                "/v1/admin/providers" => reply(200, json!({"data": []})),
                _ => reply(
                    200,
                    json!({"data": [{"provider_original_model_id": "m", "pricing": {"lines": []}}]}),
                ),
            }
        });
        let options = ProviderOptions {
            preset: Some("openai".into()),
            models: vec!["m".into()],
            ..Default::default()
        };
        let err = client(&server.url)
            .add_provider(&plan(&options, &openai_env).unwrap(), false)
            .unwrap_err();
        assert!(err.message.contains("no price for m"), "{}", err.message);
        assert!(!seen
            .lock()
            .unwrap()
            .contains(&"POST /v1/admin/providers".to_string()));
    }

    #[test]
    fn a_price_the_provider_lists_is_used() {
        let price = Arc::new(Mutex::new(json!({"lines": []})));
        let stored = price.clone();
        let server = serve(move |r| match (r.method.as_str(), r.path.as_str()) {
            ("GET", "/v1/admin/providers") => reply(200, json!({"data": []})),
            ("POST", "/v1/admin/providers") => reply(200, json!({"id": "prov_1"})),
            ("POST", "/v1/admin/providers/preview-models") => reply(
                200,
                json!({"data": [{"provider_original_model_id": "m", "pricing": price_body(&price_of("0.3", "0.7").unwrap())}]}),
            ),
            ("GET", "/v1/admin/models/provider-models") => reply(
                200,
                json!({"data": [{"id": "pm_1", "provider_id": "prov_1", "provider_original_model_id": "m",
                    "model_public_id": "openai/m", "pricing": *stored.lock().unwrap()}]}),
            ),
            ("GET", "/v1/admin/models/manage/models") => reply(200, json!({"data": [{"id": 7}]})),
            ("GET", "/v1/admin/models/manage/models/7") => reply(
                200,
                json!({"model": {"id": 7}, "offerings": [{"id": 9, "public_id": "pm_1", "active": false,
                    "cost": {"price": *stored.lock().unwrap(), "source": "legacy"}}]}),
            ),
            ("POST", "/v1/admin/models/manage/models/7/prices") => {
                let body: Value = serde_json::from_str(&r.body).unwrap();
                assert_eq!(body["offering_id"], 9);
                *stored.lock().unwrap() = body["price"].clone();
                reply(200, json!({}))
            }
            ("PATCH", "/v1/admin/models/manage/offerings/9") => reply(200, json!({})),
            other => panic!("unexpected {other:?}"),
        });
        let options = ProviderOptions {
            preset: Some("openai".into()),
            models: vec!["m".into()],
            ..Default::default()
        };
        let added = client(&server.url)
            .add_provider(&plan(&options, &openai_env).unwrap(), false)
            .unwrap();
        assert_eq!(added["models"][0]["model"], "openai/m");
        assert_eq!(added["models"][0]["price_source"], "provider");
        assert_eq!(added["models"][0]["price_in_per_million"], "0.3");
        assert!(!added.to_string().contains("sk-provider"));
    }

    #[test]
    fn a_key_names_its_provider_or_nothing_is_sent() {
        let with = |key: &'static str| {
            let options = ProviderOptions {
                api_key_env: Some("KEY".into()),
                suggested: true,
                ..Default::default()
            };
            plan(&options, &|name| (name == "KEY").then(|| key.to_string()))
        };
        for (key, preset) in [
            ("sk-proj-x", "openai"),
            ("sk-ant-api03-x", "anthropic"),
            ("sk-or-v1-x", "openrouter"),
        ] {
            assert_eq!(with(key).unwrap().preset.name, preset);
        }
        for key in ["sk-0123456789abcdef", "x", ""] {
            assert!(with(key).unwrap_err().hint.contains("--preset"), "{key}");
        }
    }

    #[test]
    fn suggestions_are_offered_first_and_taken_only_when_accepted() {
        let public = json!({"lines": [
            {"unit": INPUT, "amount_micro_usd": 3000}, {"unit": OUTPUT, "amount_micro_usd": 15000},
            {"unit": "per_1k_cache_read_tokens", "amount_micro_usd": 300},
        ]});
        let stored = Arc::new(Mutex::new(Value::Null));
        let saved = stored.clone();
        let server = serve(move |r| match (r.method.as_str(), r.path.as_str()) {
            ("GET", "/v1/admin/providers") => reply(200, json!({"data": []})),
            ("POST", "/v1/admin/providers/preview-models") => reply(
                200,
                json!({"data": [
                    {"provider_original_model_id": "m", "suggested": true, "reference_pricing": public, "reference_pricing_source": "public_list"},
                    {"provider_original_model_id": "other", "suggested": false},
                ]}),
            ),
            ("POST", "/v1/admin/providers") => {
                let body: Value = serde_json::from_str(&r.body).unwrap();
                assert_eq!(body["selected_model_ids"], json!(["m"]));
                reply(200, json!({"id": "prov_1"}))
            }
            ("GET", "/v1/admin/models/provider-models") => reply(
                200,
                json!({"data": [{"id": "pm_1", "provider_id": "prov_1", "provider_original_model_id": "m",
                    "model_public_id": "openai/m", "pricing": *saved.lock().unwrap()}]}),
            ),
            ("GET", "/v1/admin/models/manage/models") => reply(200, json!({"data": [{"id": 7}]})),
            ("GET", "/v1/admin/models/manage/models/7") => reply(
                200,
                json!({"model": {"id": 7}, "offerings": [{"id": 9, "public_id": "pm_1", "active": true, "cost": {"source": "synced"}}]}),
            ),
            ("POST", "/v1/admin/models/manage/models/7/prices") => {
                let body: Value = serde_json::from_str(&r.body).unwrap();
                *saved.lock().unwrap() = body["price"].clone();
                reply(200, json!({}))
            }
            other => panic!("unexpected {other:?}"),
        });
        let mut options = ProviderOptions {
            preset: Some("openai".into()),
            ..Default::default()
        };
        let add = |options: &ProviderOptions| {
            client(&server.url).add_provider(&plan(options, &openai_env).unwrap(), false)
        };
        let refused = add(&options).unwrap_err();
        assert!(
            refused.hint.contains("--suggested to add m (3 in, 15 out)"),
            "{}",
            refused.hint
        );
        options.models = vec!["m".into()];
        assert!(add(&options).unwrap_err().hint.contains("--suggested"));
        assert!(stored.lock().unwrap().is_null());

        options.models.clear();
        options.suggested = true;
        let added = add(&options).unwrap();
        assert_eq!(added["models"][0]["price_source"], "public_list");
        assert_eq!(
            read_price(&stored.lock().unwrap()).unwrap()["per_1k_cache_read_tokens"],
            300
        );
    }

    fn auto_server(sent: Arc<Mutex<Vec<String>>>, connected: bool) -> crate::testutil::TestServer {
        let price = |i, o| price_body(&price_of(i, o).unwrap());
        let on = Arc::new(Mutex::new(BTreeMap::from([(
            "used".to_string(),
            price("5", "5"),
        )])));
        serve(move |r| {
            let body: Value = serde_json::from_str(&r.body).unwrap_or_default();
            if r.method != "GET" {
                sent.lock()
                    .unwrap()
                    .push(format!("{} {} {}", r.method, r.path, r.body));
            }
            let mut on = on.lock().unwrap();
            let ids = ["used", "good", "slow", "gone"];
            match (r.method.as_str(), r.path.as_str()) {
                ("GET", "/v1/admin/providers") if connected => reply(
                    200,
                    json!({"data": [
                        {"id": "prov_1", "name": "Mine", "vendor": "openai", "base_url": "https://x/v1", "active": true},
                        {"id": "prov_2", "name": "Off", "vendor": "openai", "base_url": "https://y/v1", "active": false},
                        {"id": "prov_3", "name": "jev", "vendor": "jev", "base_url": "https://z/v1", "active": true},
                    ]}),
                ),
                ("GET", "/v1/admin/providers") => reply(200, json!({"data": []})),
                ("POST", "/v1/admin/providers") => reply(200, json!({"id": "prov_1"})),
                ("POST", "/v1/admin/providers/prov_1/sync") => reply(200, json!({})),
                (
                    "POST",
                    "/v1/admin/providers/preview-models"
                    | "/v1/admin/providers/prov_1/models/preview",
                ) => reply(
                    200,
                    json!({"data": [
                        {"provider_original_model_id": "used", "left_out": "older", "pricing": price("4", "5")},
                        {"provider_original_model_id": "good", "recommended": true, "suggested": true, "reference_pricing": price("1", "2")},
                        {"provider_original_model_id": "slow", "recommended": true, "pricing": price("1", "2")},
                        {"provider_original_model_id": "gone", "recommended": true, "pricing": price("1", "2")},
                        {"provider_original_model_id": "unpriced", "recommended": true},
                        {"provider_original_model_id": "voice", "left_out": "not_chat"},
                    ]}),
                ),
                (
                    "POST",
                    "/v1/admin/providers/check-models" | "/v1/admin/providers/prov_1/models/check",
                ) => {
                    let answers: Vec<Value> = body["model_ids"]
                        .as_array()
                        .unwrap()
                        .iter()
                        .map(|id| match id.as_str().unwrap() {
                            "slow" => json!({"model_id": id, "result": "unknown"}),
                            "gone" => {
                                json!({"model_id": id, "result": "refused", "message": "no access"})
                            }
                            _ => json!({"model_id": id, "result": "ready"}),
                        })
                        .collect();
                    reply(200, json!({"data": answers}))
                }
                ("GET", "/v1/admin/models/provider-models") => reply(
                    200,
                    json!({"data": ids.iter().enumerate().map(|(n, id)| json!({
                        "id": format!("pm_{n}"), "provider_id": "prov_1", "provider_original_model_id": id,
                        "model_public_id": format!("openai/{id}"), "active": connected && *id == "used", "pricing": on.get(*id),
                    })).collect::<Vec<_>>()}),
                ),
                ("POST", "/v1/admin/models/manage/publish") => {
                    let mut saved = Vec::new();
                    for model in body["models"].as_array().unwrap() {
                        let id = plain(&model["model_id"]);
                        saved.push(json!({"model_id": id, "public_id": format!("openai/{id}")}));
                        on.insert(id, model["price"].clone());
                    }
                    reply(200, json!({"data": saved}))
                }
                ("POST", "/v1/admin/models/routing-setup") => reply(
                    200,
                    json!({"groups": [{"id": "tokevo/best", "change": "added"}]}),
                ),
                ("POST", "/v1/admin/organizations/5/insights-setup") => reply(
                    200,
                    json!({"writer": "openai/good", "writer_change": "kept", "changed": []}),
                ),
                other => panic!("unexpected {other:?}"),
            }
        })
    }

    fn tried(sent: &Arc<Mutex<Vec<String>>>, call: &str) -> bool {
        sent.lock().unwrap().iter().any(|c| c.starts_with(call))
    }

    #[test]
    fn auto_adds_the_models_that_answer_and_sets_up_the_rest() {
        let sent = Arc::new(Mutex::new(Vec::new()));
        let server = auto_server(sent.clone(), false);
        let text = "{summaries: true, providers: [{preset: openai, auto: true}]}";
        let apply = |dry_run| {
            let file = setup_file::parse(text, &openai_env).unwrap();
            client(&server.url)
                .apply(&file, &json!({"id": 5, "name": "Acme"}), dry_run)
                .unwrap()
        };
        let planned = apply(true);
        assert!(!tried(&sent, "POST /v1/admin/providers {"));
        assert!(!tried(&sent, "POST /v1/admin/models/manage"));
        let done = apply(false);
        let provider = &done["providers"][0];
        let upstream = |all: &Value| -> Vec<String> {
            all.as_array()
                .unwrap()
                .iter()
                .map(|m| plain(&m["upstream_id"]))
                .collect()
        };
        assert_eq!(upstream(&provider["models"]), ["good", "slow"]);
        assert_eq!(
            upstream(&planned["providers"][0]["models"]),
            ["good", "slow"]
        );
        assert_eq!(provider["models"][0]["price_source"], "public_list");
        assert_eq!(
            provider["refused"],
            json!([{"model": "gone", "message": "no access"}])
        );
        assert_eq!(provider["not_tested"], json!(["slow"]));
        assert_eq!(
            provider["left_out"],
            json!({"no_price": 1, "not_chat": 1, "older": 1})
        );
        assert_eq!(done["model_groups"][0]["id"], "tokevo/best");
        assert_eq!(done["insights"]["writer"], "openai/good");
        let sent = sent.lock().unwrap();
        let created = sent
            .iter()
            .find(|c| c.starts_with("POST /v1/admin/providers {"))
            .unwrap();
        assert!(
            created.contains(r#""selected_model_ids":["good","slow"]"#),
            "{created}"
        );
        let insights: Vec<&String> = sent
            .iter()
            .filter(|c| c.contains("insights-setup"))
            .collect();
        assert!(insights[0].contains(r#""dry_run":true"#));
        assert!(
            insights[1].contains(r#""dry_run":false"#)
                && insights[1].contains(r#""summaries":true"#)
        );
    }

    #[test]
    fn auto_uses_the_saved_key_of_connected_providers_and_keeps_their_prices() {
        let sent = Arc::new(Mutex::new(Vec::new()));
        let server = auto_server(sent.clone(), true);
        let organization = json!({"id": 5, "name": "Acme"});
        let done = client(&server.url)
            .auto(&organization, false, false, &|_| {})
            .unwrap();
        assert_eq!(done["providers"].as_array().unwrap().len(), 1);
        let models = &done["providers"][0]["models"];
        assert_eq!(models[0]["upstream_id"], "used");
        assert_eq!(models[0]["change"], "none");
        assert_eq!(models[0]["price_in_per_million"], "5");
        assert_eq!(
            models[0]["listed_in_per_million"], "4",
            "shown, not applied"
        );
        assert_eq!(models[1]["change"], "added");
        assert!(models[1]["listed_in_per_million"].is_null());
        assert_eq!(done["changed"], true);
        assert!(!tried(&sent, "PATCH /v1/admin/providers"));
        assert!(!sent
            .lock()
            .unwrap()
            .iter()
            .any(|c| c.contains("check") && c.contains("used")));
    }

    #[test]
    fn auto_without_a_provider_says_how_to_add_one() {
        let sent = Arc::new(Mutex::new(Vec::new()));
        let server = auto_server(sent, false);
        let err = client(&server.url)
            .auto(&json!({"id": 5}), false, false, &|_| {})
            .unwrap_err();
        assert!(err.hint.contains("--auto"), "{}", err.hint);
    }

    #[test]
    fn applying_a_file_saves_nothing_when_one_provider_is_wrong() {
        let sent = Arc::new(Mutex::new(Vec::new()));
        let log = sent.clone();
        let server = serve(move |r| {
            let known = r.body.contains("one.example");
            log.lock().unwrap().push(format!("{} {}", r.method, r.path));
            match r.path.as_str() {
                "/v1/admin/providers" => reply(200, json!({"data": []})),
                "/v1/admin/providers/preview-models" if known => {
                    reply(200, json!({"data": [{"provider_original_model_id": "m"}]}))
                }
                _ => reply(401, json!({"error": "invalid key"})),
            }
        });
        let file = setup_file::parse(
            "
providers:
  - {name: One, base_url: 'https://one.example/v1', models: {m: {input: 1, output: 2}}}
  - {name: Two, base_url: 'https://two.example/v1', models: {m: {input: 1, output: 2}}}
limits: {each_person: 50}
",
            &no_env,
        )
        .unwrap();
        let err = client(&server.url)
            .apply(&file, &json!({"id": 5, "name": "Acme"}), false)
            .unwrap_err();
        assert!(err.hint.contains("Nothing was saved"), "{}", err.hint);
        assert!(!sent
            .lock()
            .unwrap()
            .iter()
            .any(|call| call == "POST /v1/admin/providers" || call.contains("usage-limits")));
    }

    #[test]
    fn a_limit_is_added_once_and_then_only_changed() {
        let other = json!({"id": 1, "scope_kind": "organization", "allocation": "per_user", "enabled": true,
            "window_kind": "calendar_month", "enforcement_mode": "block", "limit_usd": "5", "model_ids": ["x"]});
        let policies = Arc::new(Mutex::new(vec![other]));
        let stored = policies.clone();
        let server = serve(move |r| {
            let mut all = stored.lock().unwrap();
            assert!(r.query.contains("expected_organization_id=5"));
            match (r.method.as_str(), r.path.as_str()) {
                ("GET", _) => reply(200, json!({"policies": *all})),
                ("POST", _) => {
                    let mut policy: Value = serde_json::from_str(&r.body).unwrap();
                    policy["id"] = json!(2);
                    all.push(policy);
                    reply(201, json!({}))
                }
                ("PATCH", "/v1/admin/active-org/usage-limits/policies/2") => {
                    let body: Value = serde_json::from_str(&r.body).unwrap();
                    all[1]["limit_usd"] = json!(format!("{}.00", plain(&body["limit_usd"])));
                    reply(200, json!({}))
                }
                other => panic!("unexpected {other:?}"),
            }
        });
        let set = |amount: &str, dry_run: bool| {
            client(&server.url)
                .set_limit(&json!({"id": 5}), "per_user", amount, dry_run)
                .unwrap()
        };
        assert_eq!(set("50", true), "added");
        assert_eq!(
            policies.lock().unwrap().len(),
            1,
            "a dry run writes nothing"
        );
        assert_eq!(set("50", false), "added");
        assert_eq!(set("50", false), "none");
        assert_eq!(set("60", false), "updated");
        assert_eq!(set("60", false), "none");
        assert_eq!(policies.lock().unwrap().len(), 2);
    }

    #[test]
    fn a_routing_policy_is_saved_once_and_then_only_changed() {
        let saved = Arc::new(Mutex::new(Value::Null));
        let stored = saved.clone();
        let server = serve(move |r| match (r.method.as_str(), r.path.as_str()) {
            ("GET", "/v1/admin/models/router") => reply(
                200,
                json!({"platform": *stored.lock().unwrap(), "defaults": {
                    "classifier_model": "jev/jev-latest", "tiers": [{"name": "fast", "description": "Easy"}]}}),
            ),
            ("GET", "/v1/admin/models/provider-models") => reply(
                200,
                json!({"data": [{"model_public_id": "jev/jev-latest"}], "total": 1}),
            ),
            ("PUT", "/v1/admin/models/router/platform") => {
                let policy: Value = serde_json::from_str(&r.body).unwrap();
                *stored.lock().unwrap() = policy.clone();
                reply(200, policy)
            }
            other => panic!("unexpected {other:?}"),
        });
        let apply = |routing: &str, dry_run: bool| {
            let file = setup_file::parse(&format!("routing: {{{routing}}}"), &no_env).unwrap();
            client(&server.url).apply(&file, &json!({"id": 5, "name": "Acme"}), dry_run)
        };
        let set = |tier: &str, dry_run: bool| {
            let routing = format!(
                "tiers: {{fast: [{tier}]}}, rules: [{{name: r, mode: shadow, use: {{tier: fast}}}}]"
            );
            apply(&routing, dry_run).unwrap()["routing"]["change"].clone()
        };
        let refused = apply("classifier: jev/none, tiers: {fast: [a/b]}", true).unwrap_err();
        assert!(refused.message.contains("jev/none"));
        assert_eq!(set("a/b", true), "added");
        assert!(saved.lock().unwrap().is_null(), "a dry run writes nothing");
        assert_eq!(set("a/b", false), "added");
        assert_eq!(set("A/B", false), "none");
        assert_eq!(set("a/c", false), "updated");
        assert_eq!(saved.lock().unwrap()["rules"][0]["mode"], "shadow");
    }

    #[test]
    fn the_same_organization_is_used_every_time() {
        let personal = json!({"id": 1, "is_personal": true});
        let (acme, beta) = (json!({"id": 10}), json!({"id": 9}));
        for (listed, new_install, id, created) in [
            (vec![&personal], false, 1, false),
            (vec![&personal, &acme, &beta], false, 9, false),
            (vec![&beta, &personal, &acme], true, 9, false),
            (vec![&personal], true, 20, true),
            (vec![], false, 20, true),
        ] {
            let listed: Vec<Value> = listed.into_iter().cloned().collect();
            let listed = Mutex::new(listed);
            let server = serve(move |r| {
                let mut all = listed.lock().unwrap();
                match (r.method.as_str(), r.path.as_str()) {
                    ("GET", "/v1/me/organizations") => reply(200, json!({"data": *all})),
                    ("POST", "/v1/organizations") => {
                        assert!(created);
                        all.push(json!({"id": 20}));
                        reply(201, json!({}))
                    }
                    _ => reply(200, json!({})),
                }
            });
            assert_eq!(
                client(&server.url).organization(new_install).unwrap()["id"],
                id
            );
        }
    }

    #[test]
    fn a_call_over_the_request_limit_waits_and_continues() {
        let calls = Arc::new(Mutex::new(0));
        let count = calls.clone();
        let server = serve(move |_| {
            *count.lock().unwrap() += 1;
            let first = *count.lock().unwrap() == 1;
            let mut answer = reply(if first { 429 } else { 200 }, json!({"data": []}));
            answer.headers.push(("Retry-After".into(), "0".into()));
            answer
        });
        assert!(client(&server.url).provider_rows().unwrap().is_empty());
        assert_eq!(*calls.lock().unwrap(), 2);
    }

    #[test]
    fn every_page_of_the_model_list_is_read() {
        let server = serve(|r| {
            assert_eq!(r.path, "/v1/admin/models/provider-models");
            let value = |name: &str| {
                url::form_urlencoded::parse(r.query.as_bytes())
                    .find(|(k, _)| k == name)
                    .and_then(|(_, v)| v.parse::<usize>().ok())
            };
            let (limit, offset) = (value("limit").unwrap_or(20), value("offset").unwrap_or(0));
            let rows: Vec<_> = (offset..230.min(offset + limit))
                .map(|n| json!({"id": n}))
                .collect();
            reply(200, json!({"data": rows}))
        });
        let rows = client(&server.url).provider_rows().unwrap();
        assert_eq!(rows.len(), 230);
        assert_eq!(rows[229]["id"], 229);
    }

    #[test]
    fn a_model_waiting_in_discovery_is_published() {
        #[derive(Default)]
        struct Catalog {
            offering: bool,
            active: bool,
            live: bool,
            price: Value,
            cost: Value,
        }
        let state = Arc::new(Mutex::new(Catalog::default()));
        let shared = state.clone();
        let server = serve(move |r| {
            let mut s = shared.lock().unwrap();
            let body: Value = serde_json::from_str(&r.body).unwrap_or_default();
            match (r.method.as_str(), r.path.as_str()) {
                ("GET", "/v1/admin/providers") => reply(
                    200,
                    json!({"data": [{"id": "prov_1", "name": "other", "internal_id": 3}]}),
                ),
                ("POST", "/v1/admin/providers") => reply(200, json!({"id": "prov_1"})),
                ("POST", "/v1/admin/providers/preview-models") => {
                    reply(200, json!({"data": [{"provider_original_model_id": "m"}]}))
                }
                ("GET", "/v1/admin/models/provider-models") if !s.offering => {
                    reply(200, json!({"data": []}))
                }
                ("GET", "/v1/admin/models/provider-models") => reply(
                    200,
                    json!({"data": [{"id": "pm_1", "provider_id": "prov_1", "provider_original_model_id": "m",
                        "model_public_id": "openai/m", "pricing": s.price}]}),
                ),
                ("GET", "/v1/admin/models/manage/discovery") => reply(
                    200,
                    json!({"data": [{"id": 5, "upstream_model_id": "m", "suggested_model_public_id": "openai/m"}]}),
                ),
                ("GET", "/v1/admin/models/manage/models") if !s.offering => reply(
                    200,
                    json!({"data": [{"id": 1, "public_id": "openai/m-large"}]}),
                ),
                ("GET", "/v1/admin/models/manage/models") => {
                    reply(200, json!({"data": [{"id": 7, "public_id": "openai/m"}]}))
                }
                ("POST", "/v1/admin/models/manage/models") => {
                    assert_eq!(body["discovered_model_id"], 5);
                    reply(201, json!({"id": 7, "public_id": body["public_id"]}))
                }
                ("POST", "/v1/admin/models/manage/models/7/offerings") => {
                    assert_eq!(body["active"], false);
                    s.offering = true;
                    reply(201, json!({}))
                }
                ("GET", "/v1/admin/models/manage/models/7") => reply(
                    200,
                    json!({"model": {"id": 7, "lifecycle": if s.live { "live" } else { "draft" }},
                        "offerings": [{"id": 9, "public_id": "pm_1", "active": s.active, "cost": {"price": s.cost}}]}),
                ),
                ("POST", "/v1/admin/models/manage/models/7/prices") => {
                    s.price = body["price"].clone();
                    reply(201, json!({}))
                }
                ("POST", "/v1/admin/models/manage/offerings/9/costs") => {
                    s.cost = body["price"].clone();
                    reply(201, json!({}))
                }
                ("PATCH", "/v1/admin/models/manage/offerings/9") => {
                    assert!(!s.cost.is_null(), "activated before it had a cost");
                    s.active = true;
                    reply(200, json!({}))
                }
                ("POST", "/v1/admin/models/manage/models/7/lifecycle") => {
                    assert!(s.active, "published with no active offering");
                    s.live = true;
                    reply(200, json!({}))
                }
                other => panic!("unexpected {other:?}"),
            }
        });
        let options = ProviderOptions {
            preset: Some("openai".into()),
            models: vec!["m".into()],
            price_in: Some("1".into()),
            price_out: Some("2".into()),
            ..Default::default()
        };
        let added = client(&server.url)
            .add_provider(&plan(&options, &openai_env).unwrap(), false)
            .unwrap();
        assert_eq!(added["models"][0]["model"], "openai/m");
        let state = state.lock().unwrap();
        assert!(state.live);
        assert_eq!(state.cost, state.price);
    }

    #[test]
    fn api_paths_and_data_are_checked_first() {
        let dir = tempfile::tempdir().unwrap();
        let install = Install::open(dir.path().to_path_buf()).unwrap();
        for (path, data) in [
            ("v1/me", None),
            ("//evil.example/x", None),
            ("/v1/me", Some("{")),
        ] {
            let command = AdminCommand::Api {
                method: "GET".into(),
                path: path.into(),
                data: data.map(str::to_string),
            };
            let err = execute(None, &install, &command).unwrap_err();
            assert!(!err.message.contains("sign-in"), "{path}: {}", err.message);
        }
    }
}
