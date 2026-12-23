use crate::http::api_get_raw;
use crate::ui::select::{opt, prompt_select, SelectConfig};
use serde::Deserialize;

#[derive(Clone, Debug, Deserialize)]
pub struct Team {
    pub id: i64,
    pub name: String,
    #[serde(default)]
    pub slug: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub organization_id: i64,
    #[serde(default)]
    pub path_slug: String,
    #[serde(default)]
    pub path_names: Vec<String>,
    #[serde(default)]
    pub kind_label: String,
    #[serde(default)]
    pub depth: u32,
}

impl Team {
    pub fn path(&self) -> &str {
        if self.path_slug.is_empty() {
            &self.slug
        } else {
            &self.path_slug
        }
    }

    fn display_name(&self) -> String {
        if self.path_names.len() > 1 {
            self.path_names.join(" / ")
        } else {
            self.name.clone()
        }
    }
}

pub fn list(endpoint: &str, token: &str, organization_id: i64) -> Result<Vec<Team>, String> {
    let response = api_get_raw(
        &format!(
            "{}/v1/usage/me/teams?organization_id={organization_id}",
            endpoint.trim_end_matches('/')
        ),
        token,
    )?;
    serde_json::from_value(response.get("data").cloned().ok_or("Missing team list")?)
        .map_err(|e| format!("Invalid team list: {e}"))
}

pub fn select(teams: &[Team], target: Option<&str>, interactive: bool) -> Result<i64, String> {
    if let Some(target) = target {
        let wanted = target.trim();
        if wanted.is_empty() || wanted.eq_ignore_ascii_case("none") {
            return Ok(0);
        }
        let path = wanted.trim_matches('/');
        if path.contains('/') {
            if let Some(team) = teams.iter().find(|t| t.path() == path) {
                return Ok(team.id);
            }
        }
        let matches: Vec<_> = teams
            .iter()
            .filter(|t| {
                t.id.to_string() == wanted
                    || t.name == wanted
                    || t.slug == wanted
                    || t.path() == path
            })
            .collect();
        return match matches.as_slice() {
            [team] => Ok(team.id),
            [] => Err(format!(
                "No team matches {wanted}. You are not on a team in this organization, or the name is misspelled."
            )),
            _ => {
                let paths: Vec<_> = matches.iter().map(|t| t.path().to_string()).collect();
                Err(format!(
                    "Team name is ambiguous ({}); use its path or numeric ID.",
                    paths.join(", ")
                ))
            }
        };
    }
    match teams {
        [] => Ok(0),
        [team] => Ok(team.id),
        _ if !interactive => Ok(0),
        _ => {
            let mut options = vec![opt("No team attribution".to_string(), "0".to_string())];
            let mut sorted: Vec<_> = teams.iter().collect();
            sorted.sort_by(|a, b| a.path().cmp(b.path()));
            options.extend(sorted.iter().map(|t| {
                let indent = "  ".repeat(t.depth as usize);
                let kind = if t.kind_label.is_empty() {
                    String::new()
                } else {
                    format!(" · {}", t.kind_label)
                };
                opt(
                    format!("{indent}{}{kind} ({})", t.display_name(), t.path()),
                    t.id.to_string(),
                )
            }));
            prompt_select(SelectConfig::new(
                "Attribute this key's usage to a team (fixed once created)",
                options,
            ))
            .map_err(|e| e.to_string())?
            .parse()
            .map_err(|_| "Invalid team selection".into())
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn team(id: i64, name: &str, slug: &str) -> Team {
        Team {
            id,
            name: name.into(),
            slug: slug.into(),
            organization_id: 1,
            path_slug: String::new(),
            path_names: Vec::new(),
            kind_label: String::new(),
            depth: 0,
        }
    }

    fn nested(id: i64, name: &str, slug: &str, path: &str, depth: u32) -> Team {
        Team {
            path_slug: path.into(),
            path_names: path.split('/').map(str::to_string).collect(),
            depth,
            ..team(id, name, slug)
        }
    }

    #[test]
    fn a_slug_path_resolves_exactly_and_disambiguates_duplicate_names() {
        let teams = vec![
            nested(1, "Infra", "infra", "engineering/platform/infra", 2),
            nested(2, "Infra", "infra", "business/infra", 1),
            nested(3, "Platform", "platform", "engineering/platform", 1),
        ];
        assert_eq!(select(&teams, Some("business/infra"), false).unwrap(), 2);
        assert_eq!(
            select(&teams, Some("/engineering/platform/infra/"), false).unwrap(),
            1
        );
        assert_eq!(
            select(&teams, Some("engineering/platform"), false).unwrap(),
            3
        );
        let err = select(&teams, Some("infra"), false).unwrap_err();
        assert!(
            err.contains("engineering/platform/infra") && err.contains("business/infra"),
            "{err}"
        );
        assert_eq!(
            select(&[team(9, "Solo", "solo")], Some("solo"), false).unwrap(),
            9
        );
    }

    #[test]
    fn a_single_team_is_taken_without_asking() {
        assert_eq!(
            select(&[team(7, "Platform", "platform")], None, false).unwrap(),
            7
        );
    }

    #[test]
    fn no_team_is_not_an_error() {
        assert_eq!(select(&[], None, true).unwrap(), 0);
        assert_eq!(
            select(&[team(1, "A", "a"), team(2, "B", "b")], Some("none"), false).unwrap(),
            0
        );
    }

    #[test]
    fn several_teams_unattended_attribute_nothing_rather_than_failing() {
        assert_eq!(
            select(&[team(1, "A", "a"), team(2, "B", "b")], None, false).unwrap(),
            0
        );
    }

    #[test]
    fn a_named_team_resolves_by_id_name_or_slug_and_rejects_ambiguity() {
        let teams = vec![team(1, "Team", "one"), team(2, "Team", "two")];
        assert_eq!(select(&teams, Some("2"), false).unwrap(), 2);
        assert_eq!(select(&teams, Some("two"), false).unwrap(), 2);
        assert!(select(&teams, Some("Team"), false).is_err());
        assert!(select(&teams, Some("3"), false).is_err());
    }
}
