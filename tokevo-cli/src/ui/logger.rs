use std::io::{IsTerminal, Write};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;

use crate::ui::style;

static TO_STDERR: AtomicBool = AtomicBool::new(false);

pub fn send_to_stderr() {
    TO_STDERR.store(true, Ordering::Relaxed);
}

pub fn say(line: &str) {
    if TO_STDERR.load(Ordering::Relaxed) {
        eprintln!("{line}");
    } else {
        println!("{line}");
    }
}

pub fn log_info(msg: &str) {
    say(&format!("{} {}", style::blue("i"), msg));
}

pub fn log_success(msg: &str) {
    say(&format!("{} {}", style::green("\u{2713}"), msg));
}

pub fn log_warning(msg: &str) {
    say(&format!("{} {}", style::yellow("\u{26A0}"), msg));
}

pub fn log_error(msg: &str) {
    eprintln!("{} {}", style::red("\u{2717}"), msg);
}

pub fn log_dim(msg: &str) {
    say(&style::dim(msg));
}

static DEBUG_FORCED: AtomicBool = AtomicBool::new(false);

pub fn set_debug_enabled(enabled: bool) {
    DEBUG_FORCED.store(enabled, Ordering::Relaxed);
}

pub fn is_debug_enabled() -> bool {
    DEBUG_FORCED.load(Ordering::Relaxed)
        || std::env::var_os("TOKEVO_DEBUG").is_some_and(|v| !v.is_empty())
}

pub fn log_debug(msg: &str) {
    if !is_debug_enabled() {
        return;
    }
    eprintln!(
        "{} {}",
        style::magenta("·"),
        style::dim(&format!("debug: {msg}"))
    );
}

#[derive(Clone, Copy, PartialEq, Eq)]
pub enum StepStatus {
    Active,
    Done,
    Failed,
}

struct StepEntry {
    msg: String,
    status: StepStatus,
}

fn format_step(entry: &StepEntry) -> String {
    match entry.status {
        StepStatus::Active => format!("  {} {}", style::yellow("◐"), entry.msg),
        StepStatus::Done => format!("  {} {}", style::green("●"), entry.msg),
        StepStatus::Failed => format!("  {} {}", style::red("✗"), entry.msg),
    }
}

struct StepState {
    steps: Vec<StepEntry>,
    rendered_lines: usize,
}

static STEPS: Mutex<StepState> = Mutex::new(StepState {
    steps: Vec::new(),
    rendered_lines: 0,
});

pub fn log_step(msg: &str, status: StepStatus) {
    let mut state = STEPS.lock().unwrap();
    let existing = state
        .steps
        .iter()
        .position(|s| s.status == StepStatus::Active || s.msg == msg);
    match existing {
        Some(index) => {
            state.steps[index] = StepEntry {
                msg: msg.to_string(),
                status,
            };
        }
        None => state.steps.push(StepEntry {
            msg: msg.to_string(),
            status,
        }),
    }

    if TO_STDERR.load(Ordering::Relaxed) {
        let updated = existing.unwrap_or(state.steps.len() - 1);
        eprintln!("{}", format_step(&state.steps[updated]));
        return;
    }
    let mut stdout = std::io::stdout();
    if stdout.is_terminal() {
        if state.rendered_lines > 0 {
            let _ = write!(stdout, "\x1b[{}A\r\x1b[0J", state.rendered_lines);
        }
        let block: Vec<String> = state.steps.iter().map(format_step).collect();
        let _ = writeln!(stdout, "{}", block.join("\n"));
        state.rendered_lines = state.steps.len();
        let _ = stdout.flush();
    } else {
        let updated = existing.unwrap_or(state.steps.len() - 1);
        let _ = writeln!(stdout, "{}", format_step(&state.steps[updated]));
    }
}

pub fn log_step_quiet(msg: &str, status: StepStatus) {
    if status == StepStatus::Failed || is_debug_enabled() {
        log_step(msg, status);
    }
}

pub fn log_steps_done() {
    let mut state = STEPS.lock().unwrap();
    state.steps.clear();
    state.rendered_lines = 0;
}
