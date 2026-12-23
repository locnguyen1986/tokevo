fn main() {
    println!("cargo:rerun-if-env-changed=TOKEVO_CLI_VERSION");
    println!("cargo:rerun-if-env-changed=TOKEVO_CLI_BAND");

    let band = std::env::var("TOKEVO_CLI_BAND")
        .ok()
        .map(|b| b.trim().to_ascii_lowercase())
        .unwrap_or_default();
    match band.as_str() {
        "" | "prod" | "dev" | "stag" => {}
        other => panic!("TOKEVO_CLI_BAND must be prod, dev or stag (got {other:?})"),
    }
    println!("cargo:rustc-env=TOKEVO_CLI_BAND_DEFAULT={band}");

    let version_override = std::env::var("TOKEVO_CLI_VERSION")
        .ok()
        .map(|v| v.trim().trim_start_matches(['v', 'V']).to_string())
        .filter(|v| !v.is_empty());

    let version = version_override
        .clone()
        .unwrap_or_else(|| env!("CARGO_PKG_VERSION").to_string());
    println!("cargo:rustc-env=TOKEVO_CLI_VERSION_RESOLVED={version}");

    let build_date = if version_override.is_some() {
        chrono::Utc::now()
            .format("%Y-%m-%dT%H:%M:%S%.3fZ")
            .to_string()
    } else {
        String::new()
    };
    println!("cargo:rustc-env=TOKEVO_CLI_BUILD_DATE={build_date}");
}
