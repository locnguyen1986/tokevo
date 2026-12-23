#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AgentName {
    Codex,
    Pi,
    Opencode,
    Copilot,
    Deepseek,
    Droid,
}

pub struct AgentInstall {
    pub pkg: &'static str,
    pub bin: &'static str,
    pub version: &'static str,
}

pub fn agent_install(name: AgentName) -> AgentInstall {
    match name {
        AgentName::Codex => AgentInstall {
            pkg: "@openai/codex",
            bin: "codex",
            version: super::client_versions::CODEX_CLI_PINNED_VERSION,
        },
        AgentName::Pi => AgentInstall {
            pkg: "@earendil-works/pi-coding-agent",
            bin: "pi",
            version: "1.5.1",
        },
        AgentName::Opencode => AgentInstall {
            pkg: "opencode-ai",
            bin: "opencode",
            version: "1.19.5",
        },
        AgentName::Droid => AgentInstall {
            pkg: "droid",
            bin: "droid",
            version: "1.6.1",
        },
        AgentName::Deepseek => AgentInstall {
            pkg: "@deepseek-ai/dsh",
            bin: "dsh",
            version: "0.2.2-rc.1",
        },
        AgentName::Copilot => AgentInstall {
            pkg: "@github/copilot",
            bin: "copilot",
            version: "1.0.108",
        },
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_installed_agent_is_pinned_to_an_exact_version() {
        for name in [
            AgentName::Codex,
            AgentName::Pi,
            AgentName::Opencode,
            AgentName::Copilot,
            AgentName::Deepseek,
            AgentName::Droid,
        ] {
            let install = agent_install(name);
            assert!(
                crate::process::is_safe_version(install.version)
                    && install.version.starts_with(|c: char| c.is_ascii_digit()),
                "{} must pin an exact version, got {:?}",
                install.pkg,
                install.version
            );
        }
    }
}
