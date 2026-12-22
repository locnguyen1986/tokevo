// Port of commands/log-toggle.ts — `tokevo disable-log` / `tokevo enable-log`.

use crate::config::{load_saved_tokevo_config, save_tokevo_config};
use crate::ui::logger::{log_error, log_info, log_success};

fn set_logging_enabled(enabled: bool) {
    // Mutate the saved file only: the env-aware loader can hand back a
    // synthetic config (TOKEVO_API_KEY/TOKEVO_BASE_URL bypass) and writing
    // that back would destroy the user's real saved credentials.
    match load_saved_tokevo_config() {
        Ok(mut config) => {
            config.logging_enabled = enabled;
            if let Err(err) = save_tokevo_config(&config) {
                log_error(&err);
                std::process::exit(1);
            }
        }
        Err(err) => {
            log_error(&err);
            std::process::exit(1);
        }
    }
}

pub fn run_disable_log(session: bool) {
    if session {
        std::env::set_var("TOKEVO_LOGGING_DISABLED", "1");
        log_success("API logging disabled for this session");
        log_info("This only affects commands run in this shell session.");
    } else {
        set_logging_enabled(false);
        log_success("API logging permanently disabled");
        log_info("Re-enable with: tokevo enable-log");
    }
}

pub fn run_enable_log() {
    set_logging_enabled(true);
    log_success("API logging enabled");
}
