// Port of lib/formatting.ts.

use chrono::{DateTime, Local, Utc};

/// toLocaleString-style thousands separators: 1500 → "1,500".
pub fn format_number(n: i64) -> String {
    let negative = n < 0;
    let digits = n.unsigned_abs().to_string();
    let mut out = String::new();
    for (i, c) in digits.chars().enumerate() {
        if i > 0 && (digits.len() - i).is_multiple_of(3) {
            out.push(',');
        }
        out.push(c);
    }
    if negative {
        format!("-{out}")
    } else {
        out
    }
}

pub fn format_duration(ms: i64) -> String {
    if ms < 1000 {
        return format!("{ms}ms");
    }
    let total_seconds = ms / 1000;
    let hours = total_seconds / 3600;
    let minutes = (total_seconds % 3600) / 60;
    let seconds = total_seconds % 60;
    // Zero trailing units are noise: 50m, not 50m 0s; 2h, not 2h 0m 0s.
    let mut parts = Vec::new();
    if hours > 0 {
        parts.push(format!("{hours}h"));
    }
    if minutes > 0 {
        parts.push(format!("{minutes}m"));
    }
    if seconds > 0 || parts.is_empty() {
        parts.push(format!("{seconds}s"));
    }
    parts.join(" ")
}

pub fn parse_iso_date(value: &str) -> Option<DateTime<Utc>> {
    DateTime::parse_from_rfc3339(value)
        .ok()
        .map(|dt| dt.with_timezone(&Utc))
        .or_else(|| {
            // Bare dates like "2026-08-20" also parsed in the TS via new Date().
            chrono::NaiveDate::parse_from_str(value, "%Y-%m-%d")
                .ok()
                .and_then(|d| d.and_hms_opt(0, 0, 0))
                .map(|naive| DateTime::from_naive_utc_and_offset(naive, Utc))
        })
}

// Format an ISO build timestamp for display in the user's local timezone,
// including the offset so the time is unambiguous across machines.
// Returns None for an empty/invalid value (e.g. uncompiled dev builds).
pub fn format_build_timestamp(iso_date: &str) -> Option<String> {
    if iso_date.trim().is_empty() {
        return None;
    }
    let date = parse_iso_date(iso_date)?;
    Some(
        date.with_timezone(&Local)
            .format("%b %d, %Y, %H:%M:%S (UTC%:z)")
            .to_string(),
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn formats_numbers_with_thousands_separators() {
        assert_eq!(format_number(0), "0");
        assert_eq!(format_number(999), "999");
        assert_eq!(format_number(1500), "1,500");
        assert_eq!(format_number(1234567), "1,234,567");
        assert_eq!(format_number(-4200), "-4,200");
    }

    #[test]
    fn formats_durations() {
        assert_eq!(format_duration(500), "500ms");
        assert_eq!(format_duration(1000), "1s");
        assert_eq!(format_duration(61_000), "1m 1s");
        assert_eq!(format_duration(3_661_000), "1h 1m 1s");
    }

    #[test]
    fn build_timestamp_handles_empty_and_invalid_values() {
        assert_eq!(format_build_timestamp(""), None);
        assert_eq!(format_build_timestamp("  "), None);
        assert_eq!(format_build_timestamp("not-a-date"), None);
        assert!(format_build_timestamp("2026-08-22T04:38:40.548Z").is_some());
    }
}
