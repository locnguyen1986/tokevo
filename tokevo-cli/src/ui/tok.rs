use std::io::{IsTerminal, Write};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::thread::JoinHandle;
use std::time::Duration;

use crate::ui::style;

const FACES: [&str; 8] = [
    "▐ • • ▌",
    "▐ • • ▌",
    "▐• •  ▌",
    "▐• •  ▌",
    "▐ – – ▌",
    "▐  • •▌",
    "▐  • •▌",
    "▐ • • ▌",
];
const FRAME: Duration = Duration::from_millis(260);
const CLEAR: &str = "\r\x1b[2K";

fn face(frame: usize) -> &'static str {
    FACES[frame % FACES.len()]
}

pub struct Waiting {
    stop: Arc<AtomicBool>,
    thread: Option<JoinHandle<()>>,
}

impl Waiting {
    pub fn show(text: &str) -> Self {
        let stop = Arc::new(AtomicBool::new(false));
        let quiet = std::env::var_os("CI").is_some()
            || std::env::var("TERM").is_ok_and(|term| term == "dumb")
            || !std::io::stderr().is_terminal()
            || !style::colors_enabled();
        let thread = (!quiet).then(|| {
            let (stop, text) = (stop.clone(), text.to_string());
            std::thread::spawn(move || {
                let mut frame = 0;
                while !stop.load(Ordering::Relaxed) {
                    eprint!("{CLEAR}{} {text}", style::yellow(face(frame)));
                    let _ = std::io::stderr().flush();
                    frame += 1;
                    std::thread::park_timeout(FRAME);
                }
                eprint!("{CLEAR}");
                let _ = std::io::stderr().flush();
            })
        });
        Self { stop, thread }
    }
}

impl Drop for Waiting {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        if let Some(thread) = self.thread.take() {
            thread.thread().unpark();
            let _ = thread.join();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_face_has_the_same_width() {
        for face in FACES {
            assert_eq!(face.chars().count(), 7, "{face}");
        }
    }

    #[test]
    fn nothing_is_drawn_when_nobody_watches() {
        assert!(Waiting::show("Starting").thread.is_none());
    }
}
