mod band;
mod claude;
mod cli;
mod commands;
mod config;
mod connect;
mod fmt;
mod http;
mod launch;
mod lite;
mod login;
mod mcp;
mod orchestrator;
mod organizations;
mod platform;
mod process;
mod readiness;
mod release;
mod skills;
mod teams;
mod testutil;
mod ui;
mod urls;
mod version;

fn main() {
    let argv: Vec<String> = std::env::args().collect();
    if argv.get(1).map(String::as_str) == Some("__provider-token") {
        match launch::codex_app::provider_token(&argv[2..]) {
            Ok(token) => {
                println!("{token}");
                return;
            }
            Err(message) => {
                eprintln!("{message}");
                std::process::exit(1);
            }
        }
    }

    if argv.get(1).map(String::as_str) == Some("__agent") {
        commands::run::agent(&argv[2..]);
    }

    if argv.get(1).map(String::as_str) == Some("launch") {
        launch::run(&argv[2..]);
    }

    cli::run(argv);
}
