//! HTTPS against a private certificate authority, and proxies, with the real
//! binary: `tokevo auth status` reports "Could not reach" for a failed TLS
//! handshake and a verdict on the key once the server answered.
#![cfg(unix)]

use std::path::Path;
use std::process::{Child, Command, Stdio};

struct Server(Child);

impl Drop for Server {
    fn drop(&mut self) {
        let _ = self.0.kill();
        let _ = self.0.wait();
    }
}

fn openssl(dir: &Path, args: &[&str]) {
    let output = Command::new("openssl")
        .args(args)
        .current_dir(dir)
        .output()
        .expect("openssl runs");
    assert!(
        output.status.success(),
        "openssl {args:?}: {}",
        String::from_utf8_lossy(&output.stderr)
    );
}

/// A CA made for this test and a server certificate it signed.
fn certificates(dir: &Path) {
    std::fs::write(
        dir.join("leaf.ext"),
        "subjectAltName=DNS:localhost\nbasicConstraints=CA:FALSE\nextendedKeyUsage=serverAuth\n",
    )
    .unwrap();
    openssl(
        dir,
        &[
            "req",
            "-x509",
            "-newkey",
            "rsa:2048",
            "-nodes",
            "-days",
            "2",
            "-subj",
            "/CN=fixture CA",
            "-keyout",
            "ca.key",
            "-out",
            "ca.pem",
        ],
    );
    openssl(
        dir,
        &[
            "req",
            "-newkey",
            "rsa:2048",
            "-nodes",
            "-subj",
            "/CN=localhost",
            "-keyout",
            "leaf.key",
            "-out",
            "leaf.csr",
        ],
    );
    openssl(
        dir,
        &[
            "x509",
            "-req",
            "-in",
            "leaf.csr",
            "-CA",
            "ca.pem",
            "-CAkey",
            "ca.key",
            "-CAcreateserial",
            "-days",
            "2",
            "-extfile",
            "leaf.ext",
            "-out",
            "leaf.pem",
        ],
    );
}

#[test]
fn a_private_authority_is_trusted_once_the_machine_names_it_and_loopback_skips_the_proxy() {
    let home = tempfile::tempdir().unwrap();
    let dir = home.path();
    certificates(dir);
    let port = std::net::TcpListener::bind("127.0.0.1:0")
        .unwrap()
        .local_addr()
        .unwrap()
        .port();
    let _server = Server(
        Command::new("openssl")
            .args([
                "s_server", "-quiet", "-www", "-cert", "leaf.pem", "-key", "leaf.key",
            ])
            .args(["-accept", &port.to_string()])
            .current_dir(dir)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .unwrap(),
    );
    for _ in 0..100 {
        if std::net::TcpStream::connect(("127.0.0.1", port)).is_ok() {
            break;
        }
        std::thread::sleep(std::time::Duration::from_millis(50));
    }
    std::fs::create_dir(dir.join(".tokevo")).unwrap();
    std::fs::write(
        dir.join(".tokevo/config.json"),
        format!(
            r#"{{"config_version":5,"api_endpoint":"https://localhost:{port}","api_key":"fixture","default_model":"m","email":"a@example.invalid","logging_enabled":true,"created_at":"2026-01-01T00:00:00.000Z"}}"#
        ),
    )
    .unwrap();
    let status = |trusted: bool| {
        let mut command = Command::new(env!("CARGO_BIN_EXE_tokevo"));
        command
            .args(["auth", "status"])
            .env_clear()
            .env("PATH", std::env::var("PATH").unwrap_or_default())
            .env("HOME", dir)
            // Nothing listens here, so a proxied request fails.
            .env("HTTPS_PROXY", "http://127.0.0.1:1");
        if trusted {
            command.env("SSL_CERT_FILE", dir.join("ca.pem"));
        }
        let output = command.output().unwrap();
        format!(
            "{}{}",
            String::from_utf8_lossy(&output.stdout),
            String::from_utf8_lossy(&output.stderr)
        )
    };
    let untrusted = status(false);
    assert!(untrusted.contains("Could not reach"), "{untrusted}");
    let trusted = status(true);
    assert!(!trusted.contains("Could not reach"), "{trusted}");
    assert!(trusted.contains("API key"), "{trusted}");
}
