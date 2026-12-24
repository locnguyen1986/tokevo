use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};

enum Sink {
    Stderr,
    File(std::path::PathBuf),
}

struct State {
    start: Instant,
    sink: Sink,
    rows: Mutex<Vec<Row>>,
}

struct Row {
    name: &'static str,
    at: Duration,
    took: Duration,
}

fn state() -> Option<&'static State> {
    static STATE: OnceLock<Option<State>> = OnceLock::new();
    STATE
        .get_or_init(|| {
            let value = std::env::var("TOKEVO_LAUNCH_TIMING").ok()?;
            let value = value.trim();
            let sink = match value {
                "" | "0" | "false" | "no" => return None,
                "1" | "true" | "yes" => Sink::Stderr,
                path => Sink::File(path.into()),
            };
            Some(State {
                start: Instant::now(),
                sink,
                rows: Mutex::new(Vec::new()),
            })
        })
        .as_ref()
}

pub fn start() {
    let _ = state();
}

pub fn record(name: &'static str, began: Instant) {
    let Some(state) = state() else { return };
    let row = Row {
        name,
        at: began.saturating_duration_since(state.start),
        took: began.elapsed(),
    };
    state
        .rows
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner())
        .push(row);
}

pub fn phase<T>(name: &'static str, f: impl FnOnce() -> T) -> T {
    if state().is_none() {
        return f();
    }
    let began = Instant::now();
    let value = f();
    record(name, began);
    value
}

pub fn report() {
    let Some(state) = state() else { return };
    static REPORTED: OnceLock<()> = OnceLock::new();
    if REPORTED.set(()).is_err() {
        return;
    }
    let total = state.start.elapsed();
    let rows = state
        .rows
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner());
    let mut text = String::from("tokevo launch timing (ms)\n");
    text.push_str(&format!("  {:<28} {:>9} {:>9}\n", "phase", "start", "took"));
    for row in rows.iter() {
        text.push_str(&format!(
            "  {:<28} {:>9.1} {:>9.1}\n",
            row.name,
            row.at.as_secs_f64() * 1000.0,
            row.took.as_secs_f64() * 1000.0
        ));
    }
    text.push_str(&format!(
        "  {:<28} {:>9} {:>9.1}\n",
        "total to client start",
        "",
        total.as_secs_f64() * 1000.0
    ));
    match &state.sink {
        Sink::Stderr => eprint!("{text}"),
        Sink::File(path) => {
            use std::io::Write;
            if let Ok(mut file) = std::fs::OpenOptions::new()
                .create(true)
                .append(true)
                .open(path)
            {
                let _ = file.write_all(text.as_bytes());
            }
        }
    }
}
