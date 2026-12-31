use super::{Error, Result};
use serde::Deserialize;
use station_prep::municipality::normalize_name;
use std::collections::HashMap;

#[derive(Deserialize)]
pub struct Reference {
    pub states: HashMap<String, String>,
    aliases: HashMap<String, String>,
    pub brands: HashMap<String, String>,
    pub rules: String,
    pub months: [String; 12],
    pub types: [String; 21],
}

#[derive(Deserialize)]
pub struct City {
    pub u: String,
    pub n: String,
}

pub struct Geography {
    pub reference: Reference,
    pub cities: HashMap<String, City>,
    by_state: HashMap<String, String>,
    by_name: HashMap<(String, String), String>,
}

pub fn fold(raw: &str) -> String {
    let mut name = normalize_name(raw);
    name.retain(|c| !matches!(c, ' ' | '\'' | '’' | '`' | '-' | '\u{0300}'..='\u{036f}'));
    name
}

pub fn display(raw: &str) -> String {
    raw.split_whitespace()
        .map(|word| match word {
            "DA" | "DE" | "DO" | "DAS" | "DOS" | "E" => word.to_lowercase(),
            "II" | "III" | "IV" | "V" | "VI" | "VII" | "VIII" | "IX" | "X" => word.to_owned(),
            _ => {
                let mut output = String::new();
                let mut first = true;
                for c in word.chars() {
                    if first {
                        output.extend(c.to_uppercase());
                    } else {
                        output.extend(c.to_lowercase());
                    }
                    first = !c.is_alphabetic();
                }
                if word.starts_with("D'") {
                    output.replace_range(..1, "d");
                }
                output
            }
        })
        .collect::<Vec<_>>()
        .join(" ")
}

impl Geography {
    pub fn new() -> Result<Self> {
        let reference: Reference =
            serde_json::from_str(include_str!("../../../../market-prep/reference.json"))
                .map_err(|_| Error::InvalidInput)?;
        let cities: HashMap<String, City> = serde_json::from_str(include_str!(
            "../../../../../backend/internal/platform/municipalities/ibge-municipalities.json"
        ))
        .map_err(|_| Error::InvalidInput)?;
        let mut by_state = HashMap::new();
        for (uf, name) in &reference.states {
            by_state.insert(fold(name), uf.clone());
            by_state.insert(uf.clone(), uf.clone());
        }
        let mut by_name = HashMap::new();
        for (id, city) in &cities {
            for name in std::iter::once(&city.n).chain(reference.aliases.get(id)) {
                if by_name
                    .insert((city.u.clone(), fold(name)), id.clone())
                    .is_some_and(|old| &old != id)
                {
                    return Err(Error::Duplicate);
                }
            }
        }
        Ok(Self {
            reference,
            cities,
            by_state,
            by_name,
        })
    }

    pub fn state(&self, name: &str) -> Result<&str> {
        self.by_state
            .get(&fold(name))
            .map(String::as_str)
            .ok_or(Error::InvalidLocation)
    }

    pub fn city(&self, state: &str, name: &str) -> Result<&str> {
        let uf = self.state(state)?;
        let name = fold(name);
        if uf == "SP" && name == "MUNICIPIONAOINFORMADO" {
            return Ok("unknown-SP");
        }
        self.by_name
            .get(&(uf.to_owned(), name))
            .map(String::as_str)
            .ok_or(Error::InvalidLocation)
    }

    // All callers pass a month checked against the canonical calendar.
    pub fn period(&self, month: &str) -> &str {
        let n = month[5..].parse::<usize>().expect("validated month");
        &self.reference.months[n - 1]
    }
}
