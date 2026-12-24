// `tokevo up` / `tokevo down`: Tokevo Lite on this machine without Docker.
//
// A Lite bundle (scripts/release/lite-bundle.py) holds the services, the apps
// and a PostgreSQL. This module fetches it from the release source, starts its
// `tokevo-lite local` in the background and stops it again; provider, prices
// and API key are set up through the same admin API the console uses
// (admin.rs).
//
//   <home>/bundles/<version>/   unpacked bundles
//   <home>/settings.env         the operator's settings; an edit is applied by `tokevo up`
//   <home>/state.json           ports, bundle and the administrator sign-in (0600)
//   <home>/credentials.env      TOKEVO_API_KEY and TOKEVO_BASE_URL (0600)
//   <home>/lite.lock            held by the running launcher; holds its pid
//   <home>/lite.log             its output
//   <home>/data, <home>/pg      Lite's own data and the database

pub mod admin;
pub mod doctor;
mod setup_file;

use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use fs2::FileExt;
use serde_json::{json, Map, Value};

use crate::commands::update;
use crate::http::{http_download, http_get};

pub const HOME_ENV: &str = "TOKEVO_LITE_HOME";
pub const BUNDLE_ENV: &str = "TOKEVO_LITE_BUNDLE";
const ADMIN_EMAIL: &str = "admin@tokevo.local";
const START_TIMEOUT: Duration = Duration::from_secs(180);
/// The launcher drains and stops its services within 40 seconds.
const STOP_TIMEOUT: Duration = Duration::from_secs(70);

/// A failure with the next thing to do, for people and for agents.
#[derive(Debug, Clone, PartialEq)]
pub struct Failure {
    pub message: String,
    pub hint: String,
}

impl Failure {
    pub fn new(message: impl Into<String>, hint: impl Into<String>) -> Self {
        Self {
            message: message.into(),
            hint: hint.into(),
        }
    }
}

impl From<String> for Failure {
    fn from(message: String) -> Self {
        Self::new(message, "")
    }
}

/// Where the install lives. PostgreSQL refuses to run as root, so for root it
/// runs as another user, which cannot enter /root: root gets a system path.
pub fn default_home() -> PathBuf {
    if let Some(home) = std::env::var_os(HOME_ENV).filter(|v| !v.is_empty()) {
        return std::path::absolute(&home).unwrap_or_else(|_| PathBuf::from(home));
    }
    if is_root() {
        return PathBuf::from("/var/lib").join(crate::band::current().cli_name());
    }
    crate::config::config_dir().join("lite")
}

#[cfg(unix)]
fn is_root() -> bool {
    // SAFETY: geteuid has no preconditions and cannot fail.
    unsafe { libc::geteuid() == 0 }
}

#[cfg(not(unix))]
fn is_root() -> bool {
    false
}

/// The release asset for this machine, or why there is none.
pub fn bundle_asset(os: &str, arch: &str) -> Result<String, Failure> {
    let os = match os {
        "linux" => "linux",
        "macos" | "darwin" => "darwin",
        _ => {
            return Err(Failure::new(
                "`tokevo up` runs on Linux and macOS",
                "On Windows run it inside WSL, or use Docker: https://github.com/locnguyen1986/tokevo#quickstart",
            ))
        }
    };
    let arch = match arch {
        "x86_64" | "x64" => "x64",
        "aarch64" | "arm64" => "arm64",
        other => {
            return Err(Failure::new(
                format!("there is no Tokevo Lite bundle for {other}"),
                "Use Docker instead: https://github.com/locnguyen1986/tokevo#quickstart",
            ))
        }
    };
    Ok(format!("tokevo-lite-{os}-{arch}.tar.gz"))
}

pub struct Install {
    pub home: PathBuf,
    state: Map<String, Value>,
}

impl Install {
    pub fn open(home: PathBuf) -> Result<Self, Failure> {
        let path = home.join("state.json");
        let state = match std::fs::read_to_string(&path) {
            Ok(text) => serde_json::from_str(&text)
                .map_err(|err| format!("{} is not valid JSON: {err}", path.display()))?,
            Err(err) if err.kind() == std::io::ErrorKind::NotFound => Map::new(),
            Err(err) => return Err(format!("could not read {}: {err}", path.display()).into()),
        };
        Ok(Self { home, state })
    }

    fn text(&self, key: &str) -> Option<&str> {
        self.state
            .get(key)
            .and_then(Value::as_str)
            .filter(|v| !v.is_empty())
    }

    fn save(&self) -> Result<(), Failure> {
        let text = serde_json::to_string_pretty(&self.state).expect("state serializes");
        write_private(&self.home.join("state.json"), &text)
    }

    /// A port: the environment, then what the last start used, then the default.
    fn port(&self, env: &str, key: &str, default: u16) -> u16 {
        std::env::var(env)
            .ok()
            .and_then(|v| v.trim().parse().ok())
            .or_else(|| {
                self.state
                    .get(key)
                    .and_then(Value::as_u64)
                    .and_then(|v| u16::try_from(v).ok())
            })
            .unwrap_or(default)
    }

    pub fn web_url(&self) -> String {
        let port = self.port("TOKEVO_LITE_WEB_PORT", "web_port", 8080);
        format!("http://localhost:{port}")
    }

    pub fn console_url(&self) -> String {
        let port = self.port("TOKEVO_LITE_ADMIN_PORT", "admin_port", 8081);
        format!("http://localhost:{port}")
    }

    pub fn admin_login(&self) -> Option<(String, String)> {
        Some((
            self.text("admin_email")?.to_string(),
            self.text("admin_password")?.to_string(),
        ))
    }

    pub fn credentials_file(&self) -> PathBuf {
        self.home.join("credentials.env")
    }

    pub fn saved_key(&self) -> Option<String> {
        let text = std::fs::read_to_string(self.credentials_file()).ok()?;
        text.lines()
            .find_map(|line| line.strip_prefix("TOKEVO_API_KEY="))
            .map(|key| key.trim().to_string())
            .filter(|key| !key.is_empty())
    }

    pub fn save_key(&self, key: &str) -> Result<(), Failure> {
        write_private(
            &self.credentials_file(),
            &format!("TOKEVO_API_KEY={key}\nTOKEVO_BASE_URL={}\n", self.web_url()),
        )
    }

    pub fn log_file(&self) -> PathBuf {
        self.home.join("lite.log")
    }

    /// The running launcher's pid. The launcher holds a lock on the file for
    /// its whole life, so a stale pid is never mistaken for a running one.
    pub fn running_pid(&self) -> Option<i32> {
        let path = self.home.join("lite.lock");
        let file = std::fs::File::open(&path).ok()?;
        if FileExt::try_lock_shared(&file).is_ok() {
            let _ = FileExt::unlock(&file);
            return None;
        }
        std::fs::read_to_string(&path).ok()?.trim().parse().ok()
    }

    /// The bundle to run, installing one when needed. True when it replaced
    /// or added one.
    fn ensure_bundle(
        &mut self,
        source: Option<&str>,
        upgrade: bool,
        say: &dyn Fn(&str),
    ) -> Result<(PathBuf, bool), Failure> {
        if let Some(source) = source {
            let path = PathBuf::from(source);
            if path.is_dir() {
                return Ok((std::path::absolute(&path).unwrap_or(path), false));
            }
            say(&format!("Unpacking {}", path.display()));
            let archive = std::fs::File::open(&path)
                .map_err(|err| format!("cannot read {}: {err}", path.display()))?;
            return Ok((self.unpack(archive, source, None)?, true));
        }
        if !upgrade {
            if let Some(version) = self.text("bundle") {
                let dir = self.home.join("bundles").join(version);
                if launcher(&dir).is_file() {
                    return Ok((dir, false));
                }
            }
        }
        let asset = bundle_asset(std::env::consts::OS, std::env::consts::ARCH)?;
        let releases = crate::release::releases_url();
        let plan = update::fetch_cli_download_plan(&releases, &asset).map_err(|err| {
            Failure::new(
                format!("no Tokevo Lite bundle at {releases}: {err}"),
                "Check the network, point TOKEVO_RELEASES_URL at a mirror, or build one from a checkout \
                 (scripts/release/lite-bundle.py) and pass it with --bundle. With Docker: make -s start",
            )
        })?;
        if let Some(version) = plan.version.as_deref() {
            let dir = self.home.join("bundles").join(version);
            if self.text("bundle") == Some(version) && launcher(&dir).is_file() {
                say(&format!("Tokevo Lite {version} is the latest release"));
                return Ok((dir, false));
            }
        }
        say(&format!(
            "Downloading Tokevo Lite {} (about 90 MB, once)",
            plan.version.as_deref().unwrap_or("")
        ));
        let archive = http_download(&plan.binary_url, update::DOWNLOAD_TIMEOUT)?;
        let dir = self.unpack(archive, &plan.binary_url, Some(&plan.sha256))?;
        Ok((dir, true))
    }

    /// Unpack beside the final place while the archive arrives, and rename once
    /// it is complete and has the published checksum, so an interrupted or
    /// altered download is never taken for a bundle.
    fn unpack(
        &mut self,
        archive: impl Read,
        name: &str,
        sha256: Option<&str>,
    ) -> Result<PathBuf, Failure> {
        let bundles = self.home.join("bundles");
        std::fs::create_dir_all(&bundles).map_err(|err| err.to_string())?;
        let staging = bundles.join(format!(".unpack-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&staging);
        std::fs::create_dir(&staging).map_err(|err| err.to_string())?;
        // The database runs as another user when this is root.
        make_enterable(&bundles)?;
        make_enterable(&staging)?;
        let result = (|| {
            let (actual, unpacked) = untar(archive, &staging)?;
            if sha256.is_some_and(|published| !published.trim().eq_ignore_ascii_case(&actual)) {
                return Err(Failure::new(
                    format!("{name} does not have the published checksum (got {actual})"),
                    "Run the command again; if it repeats, the download is altered on the way.",
                ));
            }
            unpacked.map_err(|err| {
                Failure::new(
                    format!("could not unpack {name}: {err}"),
                    "It must be a tokevo-lite-<os>-<arch>.tar.gz; check the free disk space (300 MB).",
                )
            })?;
            let version = std::fs::read_to_string(staging.join("VERSION"))
                .map(|v| v.trim().to_string())
                .unwrap_or_default();
            if !crate::process::is_safe_version(&version) || !launcher(&staging).is_file() {
                return Err(Failure::new(
                    format!("{name} is not a Tokevo Lite bundle"),
                    "",
                ));
            }
            Ok(version)
        })();
        let version = match result {
            Ok(version) => version,
            Err(err) => {
                let _ = std::fs::remove_dir_all(&staging);
                return Err(err);
            }
        };
        // Replacing the files under a running install would break it.
        self.stop()?;
        let dir = bundles.join(&version);
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::rename(&staging, &dir).map_err(|err| err.to_string())?;
        self.state.insert("bundle".into(), json!(version));
        Ok(dir)
    }

    /// Bundles other than the one in use, once a new one has started.
    fn drop_old_bundles(&self, keep: &Path) {
        let Ok(entries) = std::fs::read_dir(self.home.join("bundles")) else {
            return;
        };
        for entry in entries.flatten() {
            if entry.path() != keep {
                let _ = std::fs::remove_dir_all(entry.path());
            }
        }
    }

    fn start(&mut self, bundle: &Path) -> Result<(), Failure> {
        if self.billing() {
            can_bill(bundle)?;
        }
        let web = self.port("TOKEVO_LITE_WEB_PORT", "web_port", 8080);
        let console = self.port("TOKEVO_LITE_ADMIN_PORT", "admin_port", 8081);
        self.state.insert("web_port".into(), json!(web));
        self.state.insert("admin_port".into(), json!(console));
        self.state.insert("started_from".into(), json!(bundle));
        if self.admin_login().is_none() {
            let given = |name: &str| std::env::var(name).ok().filter(|v| !v.trim().is_empty());
            let email = given("TOKEVO_LITE_ADMIN_EMAIL").unwrap_or(ADMIN_EMAIL.to_string());
            let password = given("TOKEVO_LITE_ADMIN_PASSWORD").unwrap_or_else(random_password);
            self.state.insert("admin_email".into(), json!(email));
            self.state.insert("admin_password".into(), json!(password));
        }
        // Saved before the start: the first start creates this administrator.
        self.save()?;
        let (email, password) = self.admin_login().expect("just set");

        let log_path = self.log_file();
        let _ = std::fs::rename(&log_path, self.home.join("lite.log.1"));
        let log = std::fs::File::create(&log_path).map_err(|err| err.to_string())?;
        let mut command = std::process::Command::new(launcher(bundle));
        command
            .arg("local")
            .arg("--home")
            .arg(&self.home)
            .current_dir(&self.home)
            .env("TOKEVO_LITE_ADMIN_EMAIL", &email)
            .env("TOKEVO_LITE_ADMIN_PASSWORD", &password)
            .env("TOKEVO_LITE_WEB_PORT", web.to_string())
            .env("TOKEVO_LITE_ADMIN_PORT", console.to_string())
            .env("TOKEVO_LITE_BILLING", self.billing().to_string())
            .stdin(std::process::Stdio::null())
            .stdout(log.try_clone().map_err(|err| err.to_string())?)
            .stderr(log);
        // Provider keys reach Lite through its admin API, encrypted at rest,
        // never through a long-lived process environment.
        for preset in admin::presets() {
            if let Some(name) = &preset.key_env {
                command.env_remove(name);
            }
        }
        for name in ["TOKEVO_API_KEY", "TOKEVO_ADMIN_TOKEN"] {
            command.env_remove(name);
        }
        #[cfg(unix)]
        {
            use std::os::unix::process::CommandExt;
            command.process_group(0);
        }
        let mut child = command
            .spawn()
            .map_err(|err| format!("could not start {}: {err}", launcher(bundle).display()))?;
        let ready = format!("http://127.0.0.1:{web}/readyz");
        let started = Instant::now();
        loop {
            if http_get(&ready, vec![], Some(Duration::from_secs(2))).is_ok_and(|r| r.ok()) {
                return Ok(());
            }
            if let Ok(Some(status)) = child.try_wait() {
                let log = std::fs::read_to_string(&log_path).unwrap_or_default();
                return Err(Failure::new(
                    format!(
                        "Tokevo Lite stopped while starting ({status}): {}",
                        fatal_line(&log)
                    ),
                    format!("The full log is {}", log_path.display()),
                ));
            }
            if started.elapsed() > START_TIMEOUT {
                return Err(Failure::new(
                    format!("Tokevo Lite was not ready after {START_TIMEOUT:?}"),
                    format!(
                        "See {}, then stop it with `tokevo down`",
                        log_path.display()
                    ),
                ));
            }
            std::thread::sleep(Duration::from_millis(20));
        }
    }

    pub fn settings_file(&self) -> PathBuf {
        self.home.join("settings.env")
    }

    /// Whether settings.env was edited after the launcher took its lock.
    fn settings_changed(&self) -> bool {
        let modified = |path: PathBuf| std::fs::metadata(path).and_then(|m| m.modified()).ok();
        match (
            modified(self.settings_file()),
            modified(self.home.join("lite.lock")),
        ) {
            (Some(settings), Some(started)) => settings > started,
            _ => false,
        }
    }

    fn billing(&self) -> bool {
        self.state.get("billing").and_then(Value::as_bool) == Some(true)
    }

    /// Whether the running server was started from a bundle other than this.
    fn runs_another_bundle(&self, bundle: &Path) -> bool {
        self.text("started_from") != bundle.to_str()
    }

    /// Ask the running launcher to stop and wait for it. False: not running.
    pub fn stop(&self) -> Result<bool, Failure> {
        let Some(pid) = self.running_pid() else {
            return Ok(false);
        };
        terminate(pid)?;
        let started = Instant::now();
        while self.running_pid().is_some() {
            if started.elapsed() > STOP_TIMEOUT {
                return Err(Failure::new(
                    format!("Tokevo Lite (pid {pid}) did not stop within {STOP_TIMEOUT:?}"),
                    format!("See {}", self.log_file().display()),
                ));
            }
            std::thread::sleep(Duration::from_millis(50));
        }
        Ok(true)
    }
}

/// Feed a .tar.gz to `tar` as it is read. Returns the SHA-256 of all of it and
/// whether `tar` succeeded; an error means it could not be read to its end.
fn untar(mut archive: impl Read, dir: &Path) -> Result<(String, Result<(), String>), Failure> {
    use sha2::{Digest, Sha256};
    use std::process::Stdio;
    let mut tar = std::process::Command::new("tar")
        .args(["-xzf", "-", "-C"])
        .arg(dir)
        .stdin(Stdio::piped())
        .stdout(Stdio::null())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|err| Failure::new(format!("could not run tar: {err}"), "Install tar."))?;
    let mut stdin = tar.stdin.take();
    let mut stderr = tar.stderr.take().expect("piped");
    // Read aside, so that a `tar` with much to report never blocks.
    let report = std::thread::spawn(move || {
        let mut text = Vec::new();
        let _ = stderr.read_to_end(&mut text);
        String::from_utf8_lossy(&text).trim().to_string()
    });
    let mut hash = Sha256::new();
    let mut buffer = vec![0; 1 << 16];
    let read = loop {
        match archive.read(&mut buffer) {
            Ok(0) => break Ok(()),
            Ok(n) => {
                hash.update(&buffer[..n]);
                // `tar` may stop at the archive's end mark or at an error; its
                // exit status says which.
                if let Some(pipe) = &mut stdin {
                    if pipe.write_all(&buffer[..n]).is_err() {
                        stdin = None;
                    }
                }
            }
            Err(err) if err.kind() == std::io::ErrorKind::Interrupted => {}
            Err(err) => break Err(format!("the download stopped: {err}")),
        }
    };
    drop(stdin);
    let status = tar.wait().map_err(|err| err.to_string())?;
    let report = report.join().unwrap_or_default();
    read?;
    let sha256 = hash.finalize().iter().map(|b| format!("{b:02x}")).collect();
    let unpacked = match status.success() {
        true => Ok(()),
        false => Err(report.chars().take(500).collect()),
    };
    Ok((sha256, unpacked))
}

fn can_bill(bundle: &Path) -> Result<(), Failure> {
    if bundle.join("app").join("billing").is_file() {
        return Ok(());
    }
    Err(Failure::new(
        "this Tokevo Lite bundle is too old to run billing",
        "Run: tokevo up --billing --upgrade",
    ))
}

fn launcher(bundle: &Path) -> PathBuf {
    bundle.join("app").join("tokevo-lite")
}

/// The launcher's own last error, without its log prefix.
fn fatal_line(log: &str) -> String {
    log.lines()
        .rev()
        .find_map(|line| line.split_once("fatal: ").map(|(_, rest)| rest.to_string()))
        .or_else(|| log.lines().last().map(str::to_string))
        .unwrap_or_else(|| "no output".to_string())
}

fn random_password() -> String {
    use rand::Rng;
    rand::rngs::OsRng
        .sample_iter(&rand::distributions::Alphanumeric)
        .take(32)
        .map(char::from)
        .collect()
}

fn write_private(path: &Path, text: &str) -> Result<(), Failure> {
    crate::config::write_private_file(path, text.as_bytes())
        .map_err(|err| format!("could not write {}: {err}", path.display()).into())
}

#[cfg(unix)]
fn make_enterable(dir: &Path) -> Result<(), Failure> {
    use std::os::unix::fs::PermissionsExt;
    std::fs::set_permissions(dir, std::fs::Permissions::from_mode(0o755))
        .map_err(|err| err.to_string().into())
}

#[cfg(not(unix))]
fn make_enterable(_: &Path) -> Result<(), Failure> {
    Ok(())
}

#[cfg(unix)]
fn terminate(pid: i32) -> Result<(), Failure> {
    if pid <= 1 {
        return Err(Failure::new(format!("refusing to signal pid {pid}"), ""));
    }
    // SAFETY: plain kill(2); the pid was read from a file its process holds locked.
    if unsafe { libc::kill(pid, libc::SIGTERM) } != 0 {
        return Err(format!(
            "could not stop pid {pid}: {}",
            std::io::Error::last_os_error()
        )
        .into());
    }
    Ok(())
}

#[cfg(not(unix))]
fn terminate(_: i32) -> Result<(), Failure> {
    Err(Failure::new("`tokevo down` runs on Linux and macOS", ""))
}

#[derive(Default)]
pub struct UpOptions {
    pub bundle: Option<String>,
    pub upgrade: bool,
    pub json: bool,
    /// Switch billing on or off; None keeps what the install has.
    pub billing: Option<bool>,
    /// A setup file to apply once it runs (setup_file.rs).
    pub file: Option<PathBuf>,
    pub provider: admin::ProviderOptions,
}

pub fn run_up(options: &UpOptions) -> ! {
    let json_out = options.json;
    let say = move |line: &str| {
        if json_out {
            eprintln!("{line}");
        } else {
            crate::ui::logger::log_info(line);
        }
    };
    let result = up(options, &say);
    if json_out {
        let (value, code) = match &result {
            Ok(value) => (value.clone(), 0),
            Err(err) => (failure_json(err), 1),
        };
        println!("{}", serde_json::to_string_pretty(&value).expect("json"));
        std::process::exit(code);
    }
    match result {
        Ok(value) => {
            print_summary(&value);
            std::process::exit(0);
        }
        Err(err) => exit_with(&err),
    }
}

pub fn failure_json(err: &Failure) -> Value {
    json!({"ok": false, "error": err.message, "hint": err.hint})
}

pub fn exit_with(err: &Failure) -> ! {
    crate::ui::logger::log_error(&err.message);
    if !err.hint.is_empty() {
        eprintln!("  {}", err.hint);
    }
    std::process::exit(1);
}

fn up(options: &UpOptions, say: &dyn Fn(&str)) -> Result<Value, Failure> {
    let began = Instant::now();
    bundle_asset(std::env::consts::OS, std::env::consts::ARCH)?;
    // A wrong flag fails before anything is downloaded or started.
    let plan = admin::plan(&options.provider, &|name| std::env::var(name).ok())?;
    let file = options.file.as_deref().map(setup_file::read).transpose()?;
    let home = default_home();
    std::fs::create_dir_all(&home).map_err(|err| {
        Failure::new(
            format!("could not create {}: {err}", home.display()),
            format!("Set {HOME_ENV} to a directory you can write"),
        )
    })?;
    let mut install = Install::open(home)?;
    let source = options
        .bundle
        .clone()
        .or_else(|| std::env::var(BUNDLE_ENV).ok())
        .filter(|v| !v.trim().is_empty());

    if let Some(billing) = options.billing.filter(|on| *on != install.billing()) {
        if billing && !options.upgrade && options.bundle.is_none() {
            // Said before anything stops.
            if let Some(bundle) = install.text("started_from") {
                can_bill(Path::new(bundle))?;
            }
        }
        install.state.insert("billing".into(), json!(billing));
        // Billing is a program beside the others, so it needs a restart.
        if install.stop()? {
            say("Restarting Tokevo Lite to change billing");
        }
    }
    if install.settings_changed() && install.stop()? {
        say("Restarting Tokevo Lite to apply settings.env");
    }
    let already = install.running_pid().is_some();
    let mut started = false;
    let mut restart_needed = false;
    if !already || options.upgrade || options.bundle.is_some() {
        let (bundle, fresh) = install.ensure_bundle(source.as_deref(), options.upgrade, say)?;
        if install.running_pid().is_none() {
            say("Starting Tokevo Lite");
            install.start(&bundle)?;
            started = true;
            if fresh {
                install.drop_old_bundles(&bundle);
            }
        } else if install.runs_another_bundle(&bundle) {
            restart_needed = true;
            say(&format!(
                "Tokevo Lite keeps running its current bundle. To use {}, run `tokevo down` and then this command again",
                bundle.display()
            ));
        }
    }
    let ready_ms = began.elapsed().as_millis() as u64;

    let mut result = json!({
        "ok": true,
        "started": started,
        "restart_needed": restart_needed,
        "api_base_url": format!("{}/v1", install.web_url()),
        "base_url": install.web_url(),
        "console_url": install.console_url(),
        "openapi_url": format!("{}/openapi.json", install.web_url()),
        "admin_email": install.text("admin_email"),
        "home": install.home,
        "settings_file": install.settings_file(),
        "state_file": install.home.join("state.json"),
        "credentials_file": install.credentials_file(),
        "log_file": install.log_file(),
        "billing": install.billing(),
        "ready_ms": ready_ms,
    });
    let onboarded = admin::onboard(&install, &plan, file.as_ref(), say).map_err(|err| {
        Failure::new(
            err.message,
            format!(
                "{} Tokevo Lite itself is running at {}.",
                err.hint,
                install.web_url()
            )
            .trim_start()
            .to_string(),
        )
    })?;
    let target = result.as_object_mut().expect("object");
    target.extend(onboarded);
    target.insert("total_ms".into(), json!(began.elapsed().as_millis() as u64));
    connect_cli(&install, target);
    Ok(result)
}

/// Point a CLI with no saved sign-in at this install, so `tokevo launch`
/// works next. An existing sign-in is never replaced.
fn connect_cli(install: &Install, result: &mut Map<String, Value>) {
    let key = result.get("api_key").and_then(Value::as_str);
    let model = result.get("model").and_then(Value::as_str).unwrap_or("");
    let connected = match key {
        Some(key) if !crate::config::config_exists() => {
            save_cli_config(install, key, model).is_ok()
        }
        _ => false,
    };
    result.insert("cli_connected".into(), json!(connected));
}

fn save_cli_config(install: &Install, key: &str, model: &str) -> Result<(), String> {
    crate::config::save_full_config(crate::config::SaveFullConfigParams {
        api_endpoint: install.web_url(),
        api_key: key.to_string(),
        key_id: None,
        key_expires_at: None,
        user_id: None,
        model: model.to_string(),
        email: install.text("admin_email").unwrap_or("").to_string(),
    })
    .map(|_| ())
}

fn print_summary(value: &Value) {
    let text = |key: &str| {
        value
            .get(key)
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string()
    };
    crate::ui::logger::log_success(&format!("Tokevo Lite is ready ({} ms)", value["total_ms"]));
    println!("  API       {}", text("api_base_url"));
    println!("  API key   {}", text("api_key"));
    println!("  Model     {}", text("model"));
    println!("  App       {}", text("base_url"));
    println!("  Console   {}", text("console_url"));
    println!(
        "  Sign in   {}, password in {}",
        text("admin_email"),
        text("state_file")
    );
    for line in value["next"].as_array().into_iter().flatten() {
        println!("  Next      {}", line.as_str().unwrap_or(""));
    }
    if let Some(warning) = value.get("warning").and_then(Value::as_str) {
        crate::ui::logger::log_warning(warning);
    }
}

pub fn run_down(json_out: bool) -> ! {
    let result = Install::open(default_home()).and_then(|install| install.stop());
    match result {
        Ok(stopped) if json_out => println!("{}", json!({"ok": true, "stopped": stopped})),
        Ok(true) => crate::ui::logger::log_success("Tokevo Lite stopped. Its data is kept."),
        Ok(false) => crate::ui::logger::log_info("Tokevo Lite is not running."),
        Err(err) if json_out => {
            println!("{}", failure_json(&err));
            std::process::exit(1);
        }
        Err(err) => exit_with(&err),
    }
    std::process::exit(0);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names_the_bundle_for_each_supported_machine() {
        assert_eq!(
            bundle_asset("linux", "x86_64").unwrap(),
            "tokevo-lite-linux-x64.tar.gz"
        );
        assert_eq!(
            bundle_asset("macos", "aarch64").unwrap(),
            "tokevo-lite-darwin-arm64.tar.gz"
        );
        assert!(bundle_asset("windows", "x86_64")
            .unwrap_err()
            .hint
            .contains("WSL"));
        assert!(bundle_asset("linux", "riscv64").is_err());
    }

    #[test]
    fn reports_the_launchers_own_error() {
        let log = "{\"level\":\"info\"}\ntokevo-lite: 2026/01/01 00:00:00 fatal: port 8080 is already in use\n{\"x\":1}\n";
        assert_eq!(fatal_line(log), "port 8080 is already in use");
        assert_eq!(fatal_line(""), "no output");
    }

    #[test]
    fn an_edited_settings_file_needs_a_restart() {
        let dir = tempfile::tempdir().unwrap();
        let install = Install::open(dir.path().to_path_buf()).unwrap();
        assert!(!install.settings_changed(), "nothing started yet");
        std::fs::write(install.settings_file(), "").unwrap();
        std::fs::write(dir.path().join("lite.lock"), "1").unwrap();
        assert!(!install.settings_changed());
        let edited = std::time::SystemTime::now() + Duration::from_secs(5);
        std::fs::File::options()
            .write(true)
            .open(install.settings_file())
            .unwrap()
            .set_modified(edited)
            .unwrap();
        assert!(install.settings_changed());
    }

    #[test]
    fn billing_needs_a_bundle_that_has_it() {
        let dir = tempfile::tempdir().unwrap();
        assert!(can_bill(dir.path()).unwrap_err().hint.contains("--upgrade"));
        std::fs::create_dir_all(dir.path().join("app")).unwrap();
        std::fs::write(dir.path().join("app/billing"), "").unwrap();
        assert!(can_bill(dir.path()).is_ok());
        let mut install = Install::open(dir.path().to_path_buf()).unwrap();
        assert!(!install.billing());
        install.state.insert("billing".into(), json!(true));
        assert!(install.billing());
    }

    #[test]
    fn state_and_credentials_round_trip_and_are_private() {
        let dir = tempfile::tempdir().unwrap();
        let mut install = Install::open(dir.path().to_path_buf()).unwrap();
        assert!(install.admin_login().is_none() && install.saved_key().is_none());
        install.state.insert("web_port".into(), json!(9000));
        install.save().unwrap();
        install.save_key("sk_test").unwrap();
        let again = Install::open(dir.path().to_path_buf()).unwrap();
        assert_eq!(again.port("TOKEVO_TEST_UNSET_PORT", "web_port", 1), 9000);
        assert_eq!(again.saved_key().as_deref(), Some("sk_test"));
        #[cfg(unix)]
        for name in ["state.json", "credentials.env"] {
            use std::os::unix::fs::PermissionsExt;
            let mode = std::fs::metadata(dir.path().join(name))
                .unwrap()
                .permissions()
                .mode();
            assert_eq!(mode & 0o777, 0o600, "{name}");
        }
    }

    #[test]
    fn a_leftover_pid_without_its_lock_is_not_a_running_install() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("lite.lock"), "1\n").unwrap();
        let install = Install::open(dir.path().to_path_buf()).unwrap();
        assert_eq!(install.running_pid(), None);
        assert_eq!(install.stop(), Ok(false));
    }

    #[test]
    fn a_bundle_directory_other_than_the_running_one_needs_a_restart() {
        let dir = tempfile::tempdir().unwrap();
        let mut install = Install::open(dir.path().to_path_buf()).unwrap();
        // A server started before the bundle was recorded counts as another.
        assert!(install.runs_another_bundle(Path::new("/b/one")));
        install.state.insert("started_from".into(), json!("/b/one"));
        assert!(!install.runs_another_bundle(Path::new("/b/one")));
        assert!(install.runs_another_bundle(Path::new("/b/two")));
    }

    /// A .tar.gz with the files a bundle is recognized by.
    #[cfg(unix)]
    fn small_bundle(dir: &Path) -> Vec<u8> {
        std::fs::create_dir_all(dir.join("b/app")).unwrap();
        std::fs::write(dir.join("b/VERSION"), "1.2.3\n").unwrap();
        std::fs::write(dir.join("b/app/tokevo-lite"), "").unwrap();
        let made = std::process::Command::new("tar")
            .args(["-czf", "b.tar.gz", "-C", "b", "."])
            .current_dir(dir)
            .status();
        assert!(made.unwrap().success());
        std::fs::read(dir.join("b.tar.gz")).unwrap()
    }

    #[cfg(unix)]
    #[test]
    fn only_a_complete_bundle_with_the_published_checksum_is_installed() {
        use sha2::{Digest, Sha256};
        let dir = tempfile::tempdir().unwrap();
        let archive = small_bundle(dir.path());
        let good: String = Sha256::digest(&archive)
            .iter()
            .map(|b| format!("{b:02X}"))
            .collect();
        let mut install = Install::open(dir.path().join("home")).unwrap();
        let half = &archive[..archive.len() / 2];
        for (bytes, sha256, says) in [
            (b"not an archive".as_slice(), None, "could not unpack"),
            (half, None, "could not unpack"),
            (half, Some(good.as_str()), "published checksum"),
            (&archive, Some("00"), "published checksum"),
        ] {
            let err = install.unpack(bytes, "x.tar.gz", sha256).unwrap_err();
            assert!(err.message.contains(says), "{}", err.message);
            let left = std::fs::read_dir(install.home.join("bundles")).unwrap();
            assert_eq!(left.count(), 0);
        }
        let bundle = install
            .unpack(archive.as_slice(), "x.tar.gz", Some(&good))
            .unwrap();
        assert!(launcher(&bundle).is_file() && bundle.ends_with("1.2.3"));
        assert_eq!(install.text("bundle"), Some("1.2.3"));
    }
}
