// `tokevo doctor`: what is wrong with this machine's Tokevo, and with --fix
// the repairs that lose nothing. Only an install `tokevo up` made is repaired;
// a gateway somewhere else is only asked whether it accepts the saved key.

use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use serde_json::{json, Value};

use super::admin::{self, Client};
use super::{Failure, Install, UpOptions};
use crate::commands::status::{probe_tokevo_api, AuthStatus};
use crate::http::http_get;

/// How long a server that is still starting may take before it counts as stuck.
const SETTLE: Duration = Duration::from_secs(10);

#[derive(Debug, Clone, Copy, PartialEq)]
enum Level {
    Ok,
    Warn,
    Fail,
}

#[derive(Debug, Clone, PartialEq)]
enum Repair {
    /// Take the group's and everyone else's access to a file with secrets.
    MakePrivate(PathBuf),
    /// Everything `tokevo up` does: start, create a key, set up a first model.
    Up,
    /// Stop a server that no longer answers, then `Up`.
    Restart,
    /// Give this command line the install's address and working key.
    ConnectCli,
}

impl Repair {
    fn describe(&self) -> String {
        match self {
            Self::MakePrivate(path) => format!("make {} readable only by you", path.display()),
            Self::Up => "run `tokevo up`".to_string(),
            Self::Restart => "restart Tokevo Lite".to_string(),
            Self::ConnectCli => "save this install's key for the command line".to_string(),
        }
    }

    fn apply(&self, say: &dyn Fn(&str)) -> Result<(), Failure> {
        let up = || super::up(&UpOptions::default(), say).map(|_| ());
        match self {
            Self::MakePrivate(path) => make_private(path),
            Self::Up => up(),
            Self::Restart => {
                Install::open(super::default_home())?.stop()?;
                up()
            }
            Self::ConnectCli => {
                let install = Install::open(super::default_home())?;
                let key = install
                    .saved_key()
                    .ok_or_else(|| Failure::new("there is no saved key", ""))?;
                if crate::config::config_exists() {
                    crate::config::update_saved(|config| {
                        config.api_endpoint = install.web_url();
                        config.api_key = key;
                    })?;
                } else {
                    super::save_cli_config(&install, &key, "")?;
                }
                Ok(())
            }
        }
    }
}

#[derive(Debug)]
struct Check {
    name: &'static str,
    level: Level,
    detail: String,
    hint: String,
    repair: Option<Repair>,
}

#[derive(Default)]
struct Report(Vec<Check>);

impl Report {
    fn add(&mut self, name: &'static str, level: Level, detail: impl Into<String>) -> &mut Check {
        self.0.push(Check {
            name,
            level,
            detail: detail.into(),
            hint: String::new(),
            repair: None,
        });
        self.0.last_mut().expect("just added")
    }

    fn ok(&mut self, name: &'static str, detail: impl Into<String>) {
        self.add(name, Level::Ok, detail);
    }

    fn healthy(&self) -> bool {
        self.0.iter().all(|c| c.level != Level::Fail)
    }

    fn json(&self) -> Vec<Value> {
        self.0
            .iter()
            .map(|c| {
                json!({
                    "name": c.name,
                    "status": match c.level { Level::Ok => "ok", Level::Warn => "warn", Level::Fail => "fail" },
                    "detail": c.detail, "hint": c.hint, "fixable": c.repair.is_some(),
                })
            })
            .collect()
    }
}

impl Check {
    fn hint(&mut self, hint: impl Into<String>) -> &mut Self {
        self.hint = hint.into();
        self
    }

    fn repair(&mut self, repair: Repair) {
        if self.hint.is_empty() {
            self.hint = "Run `tokevo doctor --fix`".to_string();
        }
        self.repair = Some(repair);
    }
}

fn diagnose(home: &Path) -> Report {
    let mut report = Report::default();
    let install = match Install::open(home.to_path_buf()) {
        Ok(install) => install,
        Err(err) => {
            report.add("install", Level::Fail, err.message).hint(format!(
                "Restore the file from a backup. It holds the administrator's password, so do not delete it: {}",
                home.join("state.json").display()
            ));
            return report;
        }
    };
    if install.admin_login().is_none() {
        if crate::config::config_exists() || crate::config::env_credentials_active() {
            check_cli(&mut report, &install, false);
        } else {
            report
                .add("install", Level::Fail, "there is no Tokevo on this machine")
                .hint("Run `tokevo up` to start one, or `tokevo auth` to use one elsewhere");
        }
        return report;
    }
    report.ok(
        "install",
        format!(
            "{} in {}",
            install.text("bundle").unwrap_or("a local bundle"),
            home.display()
        ),
    );
    check_files(&mut report, &install);
    if check_server(&mut report, &install) {
        let key = check_key(&mut report, &install);
        check_catalog(&mut report, &install);
        check_cli(&mut report, &install, key);
    }
    report
}

fn check_files(report: &mut Report, install: &Install) {
    let files = [install.home.join("state.json"), install.credentials_file()];
    let open: Vec<_> = files
        .into_iter()
        .filter(|f| readable_by_others(f))
        .collect();
    for path in &open {
        report
            .add(
                "secrets",
                Level::Fail,
                format!("other users can read {}", path.display()),
            )
            .repair(Repair::MakePrivate(path.clone()));
    }
    if open.is_empty() {
        report.ok("secrets", "only you can read the password and the key");
    }
}

fn check_server(report: &mut Report, install: &Install) -> bool {
    let url = install.web_url();
    if install.running_pid().is_some() {
        let began = Instant::now();
        while !ready(&url) {
            if began.elapsed() > SETTLE {
                report
                    .add(
                        "server",
                        Level::Fail,
                        format!("it runs but {url} is not ready"),
                    )
                    .hint(format!(
                        "Run `tokevo doctor --fix` to restart it. Its log is {}",
                        install.log_file().display()
                    ))
                    .repair(Repair::Restart);
                return false;
            }
            std::thread::sleep(Duration::from_millis(200));
        }
        report.ok("server", format!("running at {url}"));
        return true;
    }
    let mut free = true;
    for (address, variable) in [
        (url, "TOKEVO_LITE_WEB_PORT"),
        (install.console_url(), "TOKEVO_LITE_ADMIN_PORT"),
    ] {
        let port = address.rsplit(':').next().unwrap_or_default();
        if std::net::TcpListener::bind(format!("127.0.0.1:{port}")).is_err() {
            free = false;
            report
                .add(
                    "server",
                    Level::Fail,
                    format!("it is stopped, and another program uses port {port}"),
                )
                .hint(format!(
                    "Stop that program, or choose another port: {variable}=<port> tokevo up"
                ));
        }
    }
    if free {
        report
            .add("server", Level::Fail, "it is stopped")
            .repair(Repair::Up);
    }
    false
}

fn ready(url: &str) -> bool {
    http_get(
        &format!("{url}/readyz"),
        vec![],
        Some(Duration::from_secs(2)),
    )
    .is_ok_and(|r| r.ok())
}

/// Whether the key `tokevo up` saved still works.
fn check_key(report: &mut Report, install: &Install) -> bool {
    let Some(key) = install.saved_key() else {
        report
            .add("api key", Level::Fail, "there is no saved key")
            .repair(Repair::Up);
        return false;
    };
    match admin::key_models(&install.web_url(), &key) {
        Ok(Some(models)) if !models.is_empty() => {
            report.ok("api key", format!("works, with {} model(s)", models.len()));
            return true;
        }
        Ok(Some(_)) => {
            report
                .add("api key", Level::Fail, "the key works but no model is published")
                .hint("Add a provider with `tokevo admin provider add`, or let `tokevo doctor --fix` set up the demo")
                .repair(Repair::Up);
            return true;
        }
        Ok(None) => report
            .add("api key", Level::Fail, "the saved key is refused")
            .hint("Run `tokevo doctor --fix` to create another")
            .repair(Repair::Up),
        Err(err) => {
            report
                .add("api key", Level::Fail, err.message)
                .hint(format!("See {}", install.log_file().display()));
        }
    }
    false
}

/// Providers that answer, and models that have a price.
fn check_catalog(report: &mut Report, install: &Install) {
    let client = match Client::connect(None, install) {
        Ok(client) => client,
        Err(err) => {
            report
                .add("administrator", Level::Fail, err.message)
                .hint(err.hint);
            return;
        }
    };
    report.ok("administrator", "can sign in");
    match client.unpriced_models() {
        Ok(unpriced) if unpriced.is_empty() => report.ok("prices", "every active model has one"),
        Ok(unpriced) => {
            report
                .add(
                    "prices",
                    Level::Fail,
                    format!(
                        "reported at an invented rate, because they have no price: {}",
                        unpriced.join(", ")
                    ),
                )
                .hint(format!(
                    "Set them in {} under Models",
                    install.console_url()
                ));
        }
        Err(err) => {
            report.add("prices", Level::Warn, err.message);
        }
    }
    match client.provider_answers() {
        Ok(answers) if answers.is_empty() => {
            report
                .add("providers", Level::Warn, "no active provider")
                .hint("Add one with `tokevo admin provider add`");
        }
        Ok(answers) => {
            for (name, answer) in answers {
                match answer {
                    Ok(()) => report.ok("provider", format!("{name} answers")),
                    Err(err) => {
                        report
                            .add(
                                "provider",
                                Level::Fail,
                                format!("{name}: {}", err.message),
                            )
                            .hint("Check its key and address. To replace a key, repeat `tokevo admin provider add`");
                    }
                }
            }
        }
        Err(err) => {
            report.add("providers", Level::Warn, err.message);
        }
    }
}

/// The key `tokevo launch` uses. It is replaced only when it belongs to this
/// install, and only by a key that works.
fn check_cli(report: &mut Report, install: &Install, install_key_works: bool) {
    let config = match crate::config::load_tokevo_config() {
        Ok(config) => config,
        Err(err) => {
            let saved = crate::config::config_exists();
            let check = report.add("command line", Level::Warn, err);
            if install_key_works && !saved {
                check.repair(Repair::ConnectCli);
            }
            return;
        }
    };
    let status = probe_tokevo_api(&config, Duration::from_secs(10));
    let endpoint = &config.api_endpoint;
    if status.connected {
        report.ok("command line", format!("signed in to {endpoint}"));
        return;
    }
    let refused = status.auth_status == AuthStatus::Rejected;
    let why = if refused {
        format!("{endpoint} refuses the saved key")
    } else {
        format!(
            "{endpoint} does not answer: {}",
            status.error.unwrap_or_default()
        )
    };
    let own = is_own(install, endpoint);
    let check = report.add("command line", Level::Fail, why);
    if crate::config::env_credentials_active() {
        check.hint(
            "TOKEVO_API_KEY and TOKEVO_BASE_URL in the environment are used: correct or unset them",
        );
    } else if own && refused && install_key_works {
        check.repair(Repair::ConnectCli);
    } else if refused {
        check.hint("Sign in again with `tokevo auth`");
    } else {
        check.hint("Check the address, or sign in to another with `tokevo auth`");
    }
}

fn is_own(install: &Install, endpoint: &str) -> bool {
    let port = |url: &str| url::Url::parse(url).ok().and_then(|u| u.port());
    crate::http::is_loopback_url(endpoint) && port(endpoint) == port(&install.web_url())
}

#[cfg(unix)]
fn readable_by_others(path: &Path) -> bool {
    use std::os::unix::fs::PermissionsExt;
    std::fs::metadata(path).is_ok_and(|m| m.permissions().mode() & 0o077 != 0)
}

#[cfg(not(unix))]
fn readable_by_others(_: &Path) -> bool {
    false
}

#[cfg(unix)]
fn make_private(path: &Path) -> Result<(), Failure> {
    use std::os::unix::fs::PermissionsExt;
    std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600))
        .map_err(|err| format!("could not change {}: {err}", path.display()).into())
}

#[cfg(not(unix))]
fn make_private(_: &Path) -> Result<(), Failure> {
    Ok(())
}

/// Diagnose, repair and look again: a start can uncover the next problem. A
/// repair that did not help is not tried twice.
fn repair_all(
    diagnose: &dyn Fn() -> Report,
    apply: &dyn Fn(&Repair) -> Result<(), Failure>,
) -> (Report, Vec<Repair>, Option<Failure>) {
    let mut done: Vec<Repair> = Vec::new();
    loop {
        let report = diagnose();
        let next = report
            .0
            .iter()
            .filter_map(|c| c.repair.clone())
            .find(|r| !done.contains(r));
        let Some(repair) = next else {
            return (report, done, None);
        };
        if let Err(err) = apply(&repair) {
            return (diagnose(), done, Some(err));
        }
        done.push(repair);
    }
}

pub fn run(fix: bool, json_out: bool) -> ! {
    let home = super::default_home();
    let say = |line: &str| eprintln!("{line}");
    let look = || diagnose(&home);
    let (report, done, failed) = if fix {
        repair_all(&look, &|repair| {
            say(&format!("Fixing: {}", repair.describe()));
            repair.apply(&say)
        })
    } else {
        (look(), Vec::new(), None)
    };
    let ok = report.healthy() && failed.is_none();
    if json_out {
        let mut value = json!({
            "ok": ok,
            "checks": report.json(),
            "fixed": done.iter().map(Repair::describe).collect::<Vec<_>>(),
        });
        if let Some(err) = &failed {
            value["error"] = json!(err.message);
            value["hint"] = json!(err.hint);
        }
        println!("{}", serde_json::to_string_pretty(&value).expect("json"));
    } else {
        print(&report);
        if let Some(err) = &failed {
            crate::ui::logger::log_error(&format!("The repair failed: {}", err.message));
            if !err.hint.is_empty() {
                eprintln!("  {}", err.hint);
            }
        } else if ok {
            crate::ui::logger::log_success("Tokevo works");
        }
    }
    std::process::exit(if ok { 0 } else { 1 });
}

fn print(report: &Report) {
    use crate::ui::style::{dim, green, red, yellow};
    for check in &report.0 {
        let mark = match check.level {
            Level::Ok => green("ok  "),
            Level::Warn => yellow("warn"),
            Level::Fail => red("fail"),
        };
        println!("{mark}  {:<14} {}", check.name, check.detail);
        if !check.hint.is_empty() {
            println!("{}", dim(&format!("      {}", check.hint)));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::{json as reply, serve};
    use std::cell::{Cell, RefCell};

    fn installed(home: &Path, port: u16) -> Install {
        let mut install = Install::open(home.to_path_buf()).unwrap();
        for (key, value) in [
            ("web_port", json!(port)),
            ("admin_port", json!(port)),
            ("admin_email", json!("a@example.com")),
            ("admin_password", json!("password")),
        ] {
            install.state.insert(key.into(), value);
        }
        install.save().unwrap();
        install
    }

    fn port_of(url: &str) -> u16 {
        url.rsplit(':').next().unwrap().parse().unwrap()
    }

    fn find<'a>(report: &'a Report, name: &str) -> &'a Check {
        report
            .0
            .iter()
            .find(|c| c.name == name)
            .unwrap_or_else(|| panic!("no {name} in {:?}", report.0))
    }

    #[test]
    fn a_machine_without_tokevo_is_told_how_to_start() {
        let _home = crate::config::tests::isolated_home();
        let dir = tempfile::tempdir().unwrap();
        let report = diagnose(dir.path());
        assert!(!report.healthy());
        let check = find(&report, "install");
        assert!(check.hint.contains("tokevo up") && check.repair.is_none());
    }

    #[test]
    fn a_damaged_state_file_is_never_repaired_away() {
        let _home = crate::config::tests::isolated_home();
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("state.json"), "{").unwrap();
        let report = diagnose(dir.path());
        assert_eq!(find(&report, "install").repair, None);
    }

    #[test]
    fn a_stopped_server_is_startable_unless_its_port_is_taken() {
        let dir = tempfile::tempdir().unwrap();
        let taken = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let port = taken.local_addr().unwrap().port();
        let install = installed(dir.path(), port);
        let mut report = Report::default();
        assert!(!check_server(&mut report, &install));
        let check = find(&report, "server");
        assert!(check.repair.is_none() && check.hint.contains("TOKEVO_LITE_WEB_PORT"));
        drop(taken);
        let mut report = Report::default();
        check_server(&mut report, &install);
        assert_eq!(find(&report, "server").repair, Some(Repair::Up));
    }

    #[test]
    fn only_a_refused_key_is_replaced() {
        for (status, repair) in [(401, Some(Repair::Up)), (503, None)] {
            let server = serve(move |_| reply(status, json!({})));
            let dir = tempfile::tempdir().unwrap();
            let install = installed(dir.path(), port_of(&server.url));
            install.save_key("sk_old").unwrap();
            let mut report = Report::default();
            assert!(!check_key(&mut report, &install));
            assert_eq!(find(&report, "api key").repair, repair, "{status}");
        }
    }

    #[test]
    fn the_catalog_check_names_unpriced_models_and_silent_providers() {
        let server = serve(|r| match r.path.as_str() {
            "/auth/password/login" => reply(200, json!({"access_token": "t"})),
            "/v1/admin/models/provider-models" => reply(
                200,
                json!({"data": [
                    {"active": true, "provider_id": "p", "model_public_id": "a/free-text", "pricing": {"lines": []}},
                    {"active": false, "provider_id": "p", "model_public_id": "a/off", "pricing": {"lines": []}},
                    {"active": true, "provider_id": "prov_tokevoinhouse", "model_public_id": "tokevo/auto"},
                ]}),
            ),
            "/v1/admin/providers" => reply(
                200,
                json!({"data": [
                    {"id": "p1", "name": "Good", "active": true, "base_url": "https://a.example"},
                    {"id": "p2", "name": "Bad", "active": true, "base_url": "https://b.example"},
                    {"id": "p3", "name": "Off", "active": false, "base_url": "https://c.example"},
                ]}),
            ),
            "/v1/admin/providers/p1/models/preview" => reply(200, json!({"data": []})),
            "/v1/admin/providers/p2/models/preview" => reply(502, json!({"error": "invalid key"})),
            other => panic!("unexpected {other}"),
        });
        let dir = tempfile::tempdir().unwrap();
        let install = installed(dir.path(), port_of(&server.url));
        let mut report = Report::default();
        check_catalog(&mut report, &install);
        let prices = find(&report, "prices");
        assert!(prices.detail.contains("a/free-text"));
        assert!(!prices.detail.contains("a/off") && !prices.detail.contains("tokevo/auto"));
        let providers: Vec<_> = report.0.iter().filter(|c| c.name == "provider").collect();
        assert_eq!(providers.len(), 2);
        assert_eq!(
            (providers[0].level, providers[1].level),
            (Level::Ok, Level::Fail)
        );
        assert!(providers[1].detail.contains("invalid key"));
    }

    #[test]
    fn a_gateway_elsewhere_keeps_its_own_key() {
        let _home = crate::config::tests::isolated_home();
        let server = serve(|_| reply(401, json!({})));
        let dir = tempfile::tempdir().unwrap();
        let own = installed(dir.path(), port_of(&server.url));
        super::super::save_cli_config(&own, "sk_old", "").unwrap();
        let mut report = Report::default();
        check_cli(&mut report, &own, true);
        assert_eq!(
            find(&report, "command line").repair,
            Some(Repair::ConnectCli)
        );
        let other = installed(tempfile::tempdir().unwrap().path(), 1);
        let mut report = Report::default();
        check_cli(&mut report, &other, true);
        assert_eq!(find(&report, "command line").repair, None);
    }

    #[cfg(unix)]
    #[test]
    fn an_open_secrets_file_is_closed() {
        use std::os::unix::fs::PermissionsExt;
        let dir = tempfile::tempdir().unwrap();
        let install = installed(dir.path(), 1);
        let state = dir.path().join("state.json");
        std::fs::set_permissions(&state, std::fs::Permissions::from_mode(0o644)).unwrap();
        let mut report = Report::default();
        check_files(&mut report, &install);
        let repair = find(&report, "secrets").repair.clone().unwrap();
        repair.apply(&|_| {}).unwrap();
        let mut report = Report::default();
        check_files(&mut report, &install);
        assert!(report.healthy());
    }

    #[test]
    fn repairs_run_until_nothing_new_is_found() {
        let round = Cell::new(0);
        let look = || {
            let mut report = Report::default();
            match round.get() {
                0 => report
                    .add("server", Level::Fail, "stopped")
                    .repair(Repair::Up),
                // A repair that did not help must not loop.
                _ => {
                    report
                        .add("api key", Level::Fail, "none")
                        .repair(Repair::Up);
                    if round.get() == 1 {
                        report
                            .add("command line", Level::Warn, "no")
                            .repair(Repair::ConnectCli);
                    }
                }
            }
            report
        };
        let applied = RefCell::new(Vec::new());
        let (report, done, failed) = repair_all(&look, &|repair| {
            applied.borrow_mut().push(repair.clone());
            round.set(round.get() + 1);
            Ok(())
        });
        assert_eq!(done, [Repair::Up, Repair::ConnectCli]);
        assert_eq!(*applied.borrow(), done);
        assert!(!report.healthy() && failed.is_none());
    }
}
