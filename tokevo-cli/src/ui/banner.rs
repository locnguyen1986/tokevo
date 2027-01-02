use crate::ui::style;

const BANNER: [&str; 5] = [
    "       ▄▄",
    "  ▄▄▄▄▄██▄▄▄▄▄",
    "  ████ ███ ███   ▀█▀ █▀█ █▄▀ █▀▀ █ █ █▀█",
    "  ▀▀▀▀▀██▀▀▀▀▀    █  █▄█ █ █ ██▄ ▀▄▀ █▄█",
    "       ▀█▄▄▄",
];

pub fn print_banner() {
    println!("{}", banner_text());
}

pub fn banner_text() -> String {
    let mut out = String::from("\n");
    for line in BANNER {
        out.push_str(&style::yellow(line));
        out.push('\n');
    }
    out
}
