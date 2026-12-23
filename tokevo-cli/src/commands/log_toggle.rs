// `tokevo disable-log` / `tokevo enable-log`: whether the CLI's own calls carry
// `X-Tokevo-No-Log: true`. The Tokevo server does not act on that header, so
// the commands say so instead of promising privacy.

use crate::ui::logger::{log_error, log_info, log_success, log_warning};

/// What the header does not do, and what does it.
pub const NO_EFFECT: &str = "The Tokevo server does not act on this header: it still records \
requests for usage and activity, and launched agents never send it. To keep a run out of \
organization data capture, use `tokevo launch <tool> --no-capture`.";

fn set_logging_enabled(enabled: bool) {
    if let Err(err) = crate::config::update_saved(|config| config.logging_enabled = enabled) {
        log_error(&err);
        std::process::exit(1);
    }
}

pub fn run_disable_log(session: bool) {
    if session {
        log_warning(
            "--session has no effect: a command cannot change the shell it was started from. Nothing was changed.",
        );
        return;
    }
    set_logging_enabled(false);
    log_success("The CLI's own calls to Tokevo now send X-Tokevo-No-Log: true");
    log_warning(NO_EFFECT);
    log_info("Stop sending it with: tokevo enable-log");
}

pub fn run_enable_log() {
    set_logging_enabled(true);
    log_success("The CLI no longer sends X-Tokevo-No-Log");
}
