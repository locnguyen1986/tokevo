use clap_complete::Shell;

pub fn run_completion(shell: &str, name: Option<&str>) {
    let shell = match shell {
        "zsh" => Shell::Zsh,
        "bash" => Shell::Bash,
        other => {
            eprintln!("Unsupported shell: {other}. Use 'zsh' or 'bash'.");
            std::process::exit(1);
        }
    };
    let mut command = crate::cli::build_command();
    let bin_name = name
        .map(str::to_string)
        .unwrap_or_else(crate::band::command_name);
    clap_complete::generate(shell, &mut command, bin_name, &mut std::io::stdout());
}
