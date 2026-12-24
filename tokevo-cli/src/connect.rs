use std::io::Read;
use std::path::PathBuf;
use std::sync::mpsc::{sync_channel, Receiver, RecvTimeoutError, SyncSender};
use std::time::Duration;

use serde_json::{json, Map, Value};

use crate::config::{config_dir, ensure_config_dir, load_tokevo_config, write_private_file};
use crate::http::{http_request, stream_request, HttpResponse};
use crate::lite::admin::{serve_computer, ProviderOptions};
use crate::lite::Failure;

const SECRET: &str = "X-Tokevo-Computer-Secret";
const JOB_HEADER: &str = "x-tokevo-job-header-";
const HEARTBEAT: Duration = Duration::from_secs(10);
const POLL_TIMEOUT: Duration = Duration::from_secs(45);
const CHECK_TIMEOUT: Duration = Duration::from_secs(10);
const LONGEST_PAUSE: Duration = Duration::from_secs(30);
const PATHS: [&str; 5] = [
    "/chat/completions",
    "/completions",
    "/embeddings",
    "/messages",
    "/responses",
];

#[derive(Debug, Default)]
pub struct ConnectOptions {
    pub target: String,
    pub target_key_env: Option<String>,
    pub name: Option<String>,
    pub models: Vec<String>,
    pub parallel: usize,
    pub approve: bool,
    pub price_in: Option<String>,
    pub price_out: Option<String>,
    pub json: bool,
}

struct Tokevo {
    base: String,
    key: String,
}

struct Computer {
    id: String,
    secret: String,
    name: String,
    address: String,
}

struct Local {
    url: String,
    key: Option<String>,
    models: Vec<String>,
}

struct Job {
    id: String,
    method: String,
    path: String,
    headers: Vec<(String, String)>,
    body: Vec<u8>,
}

enum Polled {
    Job(Job),
    Nothing,
    Later(Duration, String),
}

pub fn run(options: &ConnectOptions) -> ! {
    let Err(err) = serve(options);
    if options.json {
        println!("{}", crate::lite::failure_json(&err));
        std::process::exit(1);
    }
    crate::lite::exit_with(&err)
}

fn serve(options: &ConnectOptions) -> Result<std::convert::Infallible, Failure> {
    let config = load_tokevo_config().map_err(|err| {
        Failure::new(
            err,
            "Sign in to the Tokevo this computer should serve: tokevo auth",
        )
    })?;
    let tokevo = Tokevo {
        base: config.api_endpoint.trim_end_matches('/').to_string(),
        key: config.api_key,
    };
    let local = local(options)?;
    let name = options
        .name
        .clone()
        .unwrap_or_else(crate::commands::auth::hostname);
    let computer = tokevo.register(&name, &local.models)?;
    let say = |line: String| match options.json {
        true => eprintln!("{line}"),
        false => println!("{line}"),
    };
    say(format!(
        "Connected {} to {}. It serves: {}",
        computer.name,
        tokevo.base,
        local.models.join(", ")
    ));
    if options.json {
        println!(
            "{}",
            json!({"ok": true, "id": computer.id, "name": computer.name, "base_url": computer.address, "models": local.models})
        );
    }
    let failure = std::thread::scope(|scope| {
        let (stopped, failures) = sync_channel::<Failure>(1);
        for _ in 0..options.parallel.clamp(1, 16) {
            let stopped = stopped.clone();
            let (tokevo, computer, local) = (&tokevo, &computer, &local);
            scope.spawn(move || {
                let failure = tokevo.work(computer, local, &|line| eprintln!("{line}"));
                let _ = stopped.try_send(failure);
            });
        }
        if options.approve {
            match approve(options, &tokevo, &computer, &local) {
                Ok(()) => say(format!(
                    "Added {} as a provider. Press Ctrl+C to stop sharing.",
                    computer.name
                )),
                Err(err) => return err,
            }
        } else {
            say(waiting(&computer, &local));
        }
        failures
            .recv()
            .unwrap_or_else(|_| Failure::new("stopped", ""))
    });
    if options.json {
        println!("{}", crate::lite::failure_json(&failure));
        std::process::exit(1);
    }
    crate::lite::exit_with(&failure)
}

fn waiting(computer: &Computer, local: &Local) -> String {
    format!(
        "Requests come in once a platform administrator has added it as a provider, in the console under Models > Providers, or with:\n\n  \
         tokevo admin provider add --name \"{}\" --base-url {} --models {} --price-in 0 --price-out 0\n\n\
         Press Ctrl+C to stop sharing.",
        computer.name,
        computer.address,
        local.models.join(",")
    )
}

fn approve(
    options: &ConnectOptions,
    tokevo: &Tokevo,
    computer: &Computer,
    local: &Local,
) -> Result<(), Failure> {
    let price = |given: &Option<String>| Some(given.clone().unwrap_or_else(|| "0".into()));
    serve_computer(
        &tokevo.base,
        &ProviderOptions {
            base_url: Some(computer.address.clone()),
            name: Some(computer.name.clone()),
            models: local.models.clone(),
            price_in: price(&options.price_in),
            price_out: price(&options.price_out),
            ..Default::default()
        },
    )
}

fn local(options: &ConnectOptions) -> Result<Local, Failure> {
    let url = options.target.trim_end_matches('/').to_string();
    if !url.starts_with("http://") && !url.starts_with("https://") {
        return Err(Failure::new(
            format!("'{url}' is not an address"),
            "Pass --target like http://localhost:11434/v1",
        ));
    }
    let key = match &options.target_key_env {
        Some(name) => Some(std::env::var(name).map_err(|_| {
            Failure::new(
                format!("{name} is not set"),
                format!("export {name}=... with the key of the local model server"),
            )
        })?),
        None => None,
    };
    let mut local = Local {
        url,
        key,
        models: Vec::new(),
    };
    let offered = local.offered()?;
    local.models = match options.models.is_empty() {
        true => offered,
        false => {
            if let Some(missing) = options.models.iter().find(|m| !offered.contains(m)) {
                return Err(Failure::new(
                    format!("{} does not serve {missing}", local.url),
                    format!("It serves: {}", offered.join(", ")),
                ));
            }
            options.models.clone()
        }
    };
    match local.models.is_empty() {
        true => Err(Failure::new(
            format!("{} serves no model", local.url),
            "Load one first, for example: ollama pull qwen3",
        )),
        false => Ok(local),
    }
}

impl Local {
    fn headers(&self) -> Vec<(String, String)> {
        match &self.key {
            Some(key) => vec![("Authorization".into(), format!("Bearer {}", key.trim()))],
            None => Vec::new(),
        }
    }

    fn offered(&self) -> Result<Vec<String>, Failure> {
        let hint = "Start the local model server, or pass its address with --target";
        let response = http_request(
            "GET",
            &format!("{}/models", self.url),
            self.headers(),
            None,
            Some(CHECK_TIMEOUT),
        )
        .map_err(|err| Failure::new(format!("cannot reach {}: {err}", self.url), hint))?;
        if !response.ok() {
            return Err(Failure::new(
                format!("{}/models answered HTTP {}", self.url, response.status),
                hint,
            ));
        }
        Ok(response.json_or_empty()["data"]
            .as_array()
            .into_iter()
            .flatten()
            .filter_map(|model| model["id"].as_str().map(str::to_string))
            .collect())
    }

    fn refusal(&self, job: &Job) -> Option<(u16, Value)> {
        let error = |status: u16, message: String| {
            Some((
                status,
                json!({"error": {"message": message, "type": "invalid_request_error"}}),
            ))
        };
        if job.method == "GET" && job.path == "/models" {
            let models: Vec<Value> = self
                .models
                .iter()
                .map(|id| json!({"id": id, "object": "model"}))
                .collect();
            return Some((200, json!({"object": "list", "data": models})));
        }
        if job.method != "POST" || !PATHS.contains(&job.path.as_str()) {
            return error(404, "this computer does not serve that path".into());
        }
        let body: Value = serde_json::from_slice(&job.body).unwrap_or_default();
        match body["model"].as_str() {
            Some(model) if self.models.iter().any(|m| m == model) => None,
            _ => error(404, "this computer does not share that model".into()),
        }
    }

    fn answer(&self, job: Job, out: &SyncSender<Piece>) {
        let whole = |status: u16, body: Value| {
            let _ = out.send(Piece::Head(head(status, "application/json")));
            let _ = out.send(Piece::Data(body.to_string().into_bytes()));
            let _ = out.send(Piece::End);
        };
        if let Some((status, body)) = self.refusal(&job) {
            return whole(status, body);
        }
        let mut headers = job.headers;
        headers.push(("Content-Length".into(), job.body.len().to_string()));
        headers.extend(self.headers());
        let response = stream_request(
            &job.method,
            &format!("{}{}", self.url, job.path),
            headers,
            ureq::SendBody::from_owned_reader(std::io::Cursor::new(job.body)),
        );
        let response = match response {
            Ok(response) => response,
            Err(err) => {
                eprintln!("The local model server failed: {err}");
                return whole(
                    502,
                    json!({"error": {"message": "the local model server did not answer", "type": "server_error"}}),
                );
            }
        };
        let kind = response
            .headers()
            .get("content-type")
            .and_then(|v| v.to_str().ok())
            .unwrap_or("application/json");
        if out
            .send(Piece::Head(head(response.status().as_u16(), kind)))
            .is_err()
        {
            return;
        }
        let mut reader = response.into_body().into_reader();
        let mut buffer = [0u8; 16 * 1024];
        loop {
            let piece = match reader.read(&mut buffer) {
                Ok(0) => Piece::End,
                Ok(n) => Piece::Data(buffer[..n].to_vec()),
                Err(err) => Piece::Broken(err.to_string()),
            };
            let more = matches!(piece, Piece::Data(_));
            if out.send(piece).is_err() || !more {
                return;
            }
        }
    }
}

fn head(status: u16, kind: &str) -> Vec<u8> {
    format!(
        "{}\n",
        json!({"status": status, "headers": {"content-type": kind}})
    )
    .into_bytes()
}

enum Piece {
    Head(Vec<u8>),
    Data(Vec<u8>),
    End,
    Broken(String),
}

struct Upload {
    pieces: Receiver<Piece>,
    rest: std::io::Cursor<Vec<u8>>,
    started: bool,
    greeted: bool,
    ended: bool,
}

impl Upload {
    fn new(pieces: Receiver<Piece>) -> Self {
        Self {
            pieces,
            rest: Default::default(),
            started: false,
            greeted: false,
            ended: false,
        }
    }
}

impl Read for Upload {
    fn read(&mut self, out: &mut [u8]) -> std::io::Result<usize> {
        loop {
            let n = self.rest.read(out)?;
            if n > 0 || self.ended || out.is_empty() {
                return Ok(n);
            }
            if !self.greeted {
                self.greeted = true;
                self.rest = std::io::Cursor::new(b"\n".to_vec());
                continue;
            }
            let piece = match self.started {
                true => self
                    .pieces
                    .recv()
                    .map_err(|_| RecvTimeoutError::Disconnected),
                false => self.pieces.recv_timeout(HEARTBEAT),
            };
            self.rest = std::io::Cursor::new(match piece {
                Ok(Piece::Head(line)) => {
                    self.started = true;
                    line
                }
                Ok(Piece::Data(data)) => data,
                Ok(Piece::End) => {
                    self.ended = true;
                    Vec::new()
                }
                Ok(Piece::Broken(err)) => return Err(std::io::Error::other(err)),
                Err(RecvTimeoutError::Timeout) => b"\n".to_vec(),
                Err(RecvTimeoutError::Disconnected) => {
                    return Err(std::io::Error::other("the local request stopped"))
                }
            });
        }
    }
}

impl Tokevo {
    fn headers(&self, secret: &str) -> Vec<(String, String)> {
        vec![
            ("Authorization".into(), format!("Bearer {}", self.key)),
            (SECRET.into(), secret.to_string()),
        ]
    }

    fn register(&self, name: &str, models: &[String]) -> Result<Computer, Failure> {
        let mut known = secrets();
        let place = format!("{} {name}", self.base);
        let saved = known[&place].as_str().unwrap_or_default().to_string();
        let mut headers = self.headers(&saved);
        headers.push(("Content-Type".into(), "application/json".into()));
        let response = http_request(
            "POST",
            &format!("{}/v1/connect/computers", self.base),
            headers,
            Some(&json!({"name": name, "models": models}).to_string()),
            Some(POLL_TIMEOUT),
        )
        .map_err(|err| Failure::new(format!("cannot reach {}: {err}", self.base), ""))?;
        let body = response.json_or_empty();
        if !response.ok() {
            return Err(refused(&response, &body));
        }
        let secret = match body["secret"].as_str() {
            Some(fresh) => {
                known[&place] = json!(fresh);
                save_secrets(&known)?;
                fresh.to_string()
            }
            None => saved,
        };
        let text = |field: &str| body[field].as_str().unwrap_or_default().to_string();
        Ok(Computer {
            id: text("id"),
            secret,
            name: name.to_string(),
            address: text("base_url"),
        })
    }

    fn work(&self, computer: &Computer, local: &Local, say: &dyn Fn(&str)) -> Failure {
        let mut pause = Duration::from_secs(1);
        let mut quiet = false;
        loop {
            match self.poll(computer) {
                Err(failure) => return failure,
                Ok(Polled::Later(wait, why)) => {
                    if !quiet {
                        say(&format!("Lost the connection, trying again: {why}"));
                    }
                    quiet = true;
                    std::thread::sleep(wait.max(pause));
                    pause = (pause * 2).min(LONGEST_PAUSE);
                    continue;
                }
                Ok(Polled::Nothing) => {}
                Ok(Polled::Job(job)) => self.serve(computer, local, job),
            }
            if quiet {
                say("Connected again");
            }
            quiet = false;
            pause = Duration::from_secs(1);
        }
    }

    fn poll(&self, computer: &Computer) -> Result<Polled, Failure> {
        let response = match http_request(
            "GET",
            &format!("{}/v1/connect/computers/{}/next", self.base, computer.id),
            self.headers(&computer.secret),
            None,
            Some(POLL_TIMEOUT),
        ) {
            Ok(response) => response,
            Err(err) => return Ok(Polled::Later(Duration::ZERO, err)),
        };
        let wait = response
            .headers
            .get("retry-after")
            .and_then(|v| v.trim().parse().ok())
            .map(Duration::from_secs)
            .unwrap_or_default();
        match response.status {
            200 => Ok(Polled::Job(job(response))),
            204 => Ok(Polled::Nothing),
            401 | 403 | 404 => Err(refused(&response, &response.json_or_empty())),
            status => Ok(Polled::Later(wait, format!("HTTP {status}"))),
        }
    }

    fn serve(&self, computer: &Computer, local: &Local, job: Job) {
        let url = format!(
            "{}/v1/connect/computers/{}/jobs/{}",
            self.base, computer.id, job.id
        );
        let mut headers = self.headers(&computer.secret);
        headers.push(("Content-Type".into(), "application/octet-stream".into()));
        std::thread::scope(|scope| {
            let (out, pieces) = sync_channel(16);
            scope.spawn(move || local.answer(job, &out));
            let body = ureq::SendBody::from_owned_reader(Upload::new(pieces));
            if let Err(err) = stream_request("POST", &url, headers, body) {
                eprintln!("An answer was not delivered: {err}");
            }
        });
    }
}

fn job(response: HttpResponse) -> Job {
    let header = |name: &str| response.headers.get(name).cloned().unwrap_or_default();
    Job {
        id: header("x-tokevo-job"),
        method: header("x-tokevo-job-method"),
        path: header("x-tokevo-job-path"),
        headers: response
            .headers
            .iter()
            .filter_map(|(name, value)| {
                Some((name.strip_prefix(JOB_HEADER)?.to_string(), value.clone()))
            })
            .collect(),
        body: response.body,
    }
}

fn refused(response: &HttpResponse, body: &Value) -> Failure {
    let message = body["message"]
        .as_str()
        .or_else(|| body["error"].as_str())
        .unwrap_or("the server refused this computer");
    let hint = match response.status {
        401 | 403 => "Sign in again: tokevo auth",
        404 => "If this server has no /v1/connect, upgrade it. If an administrator removed this computer, run the command again to register it",
        409 => "Pass another --name",
        _ => "",
    };
    Failure::new(format!("{message} (HTTP {})", response.status), hint)
}

fn secrets_file() -> PathBuf {
    config_dir().join("computers.json")
}

fn secrets() -> Value {
    std::fs::read_to_string(secrets_file())
        .ok()
        .and_then(|text| serde_json::from_str::<Map<String, Value>>(&text).ok())
        .map(Value::Object)
        .unwrap_or_else(|| json!({}))
}

fn save_secrets(known: &Value) -> Result<(), Failure> {
    ensure_config_dir().map_err(|err| Failure::new(err, ""))?;
    write_private_file(&secrets_file(), known.to_string().as_bytes()).map_err(|err| {
        Failure::new(
            format!("could not write {}: {err}", secrets_file().display()),
            "",
        )
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn local() -> Local {
        Local {
            url: "http://localhost:1".into(),
            key: None,
            models: vec!["qwen3".into()],
        }
    }

    fn job(method: &str, path: &str, body: &str) -> Job {
        Job {
            id: "j".into(),
            method: method.into(),
            path: path.into(),
            headers: Vec::new(),
            body: body.as_bytes().to_vec(),
        }
    }

    #[test]
    fn only_shared_models_and_known_paths_reach_the_local_server() {
        let local = local();
        let refused = |method: &str, path: &str, body: &str| {
            local
                .refusal(&job(method, path, body))
                .map(|(status, _)| status)
        };
        assert_eq!(
            refused("POST", "/chat/completions", r#"{"model":"qwen3"}"#),
            None
        );
        for (method, path, body) in [
            ("POST", "/chat/completions", r#"{"model":"private"}"#),
            ("POST", "/chat/completions", "not json"),
            ("POST", "/api/pull", r#"{"model":"qwen3"}"#),
            ("POST", "/../chat/completions", r#"{"model":"qwen3"}"#),
            ("DELETE", "/models", ""),
        ] {
            assert_eq!(
                refused(method, path, body),
                Some(404),
                "{method} {path} {body}"
            );
        }
        let (status, models) = local.refusal(&job("GET", "/models", "")).expect("answered");
        assert_eq!((status, &models["data"][0]["id"]), (200, &json!("qwen3")));
    }

    #[test]
    fn an_upload_is_greeting_head_then_answer() {
        let (out, pieces) = sync_channel(8);
        out.send(Piece::Head(head(200, "text/plain"))).unwrap();
        out.send(Piece::Data(b"hello ".to_vec())).unwrap();
        out.send(Piece::Data(b"you".to_vec())).unwrap();
        out.send(Piece::End).unwrap();
        let mut text = String::new();
        Upload::new(pieces).read_to_string(&mut text).unwrap();
        assert_eq!(
            text,
            "\n{\"status\":200,\"headers\":{\"content-type\":\"text/plain\"}}\nhello you"
        );
    }

    #[test]
    fn a_broken_local_answer_breaks_the_upload() {
        for last in [Some(Piece::Broken("gone".into())), None] {
            let (out, pieces) = sync_channel(8);
            out.send(Piece::Head(head(200, "text/plain"))).unwrap();
            out.send(Piece::Data(b"half".to_vec())).unwrap();
            if let Some(last) = last {
                out.send(last).unwrap();
            }
            drop(out);
            assert!(Upload::new(pieces)
                .read_to_string(&mut String::new())
                .is_err());
        }
    }

    #[test]
    fn a_job_keeps_only_the_headers_meant_for_the_local_server() {
        let response = HttpResponse {
            status: 200,
            headers: [
                ("x-tokevo-job", "abc"),
                ("x-tokevo-job-method", "POST"),
                ("x-tokevo-job-path", "/messages"),
                ("x-tokevo-job-header-anthropic-version", "2023-06-01"),
                ("set-cookie", "no"),
            ]
            .iter()
            .map(|(k, v)| (k.to_string(), v.to_string()))
            .collect(),
            body: b"{}".to_vec(),
        };
        let job = super::job(response);
        assert_eq!(
            (job.id.as_str(), job.method.as_str(), job.path.as_str()),
            ("abc", "POST", "/messages")
        );
        assert_eq!(
            job.headers,
            [("anthropic-version".to_string(), "2023-06-01".to_string())]
        );
    }
}
