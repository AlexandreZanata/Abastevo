//! Inmetro PBE Veicular fuel economy per version, read from the layout text
//! of the published PDF. Only identity and energy facts are kept.
use super::text::{br_decimal, slug, squeeze};
use super::{refuse, RoadError};
use serde::Serialize;
use std::collections::BTreeMap;

pub const ECONOMY_FORMAT: &str = "abastevo.fuel-economy-v1";

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct VehicleEconomy {
    pub id: String,
    pub category: String,
    pub brand: String,
    pub model: String,
    pub version: String,
    pub engine: String,
    pub transmission: String,
    pub propulsion: &'static str,
    pub fuel: &'static str,
    pub ethanol_city: Option<i64>,
    pub ethanol_highway: Option<i64>,
    pub gasoline_city: Option<i64>,
    pub gasoline_highway: Option<i64>,
    pub mj_km: Option<i64>,
    pub range_km: Option<i64>,
}

#[derive(Debug, Clone, Serialize)]
pub struct FuelEconomy {
    pub format: &'static str,
    pub edition: String,
    pub source_url: String,
    pub vehicles: Vec<VehicleEconomy>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct EconomyCounts {
    pub rows: usize,
    pub accepted: usize,
    pub duplicates: usize,
    pub refused: usize,
}

/// Categories of the table. The version cell may be blank, so the category is
/// what tells where the brand starts.
const CATEGORIES: [&str; 16] = [
    "Sub Compacto",
    "Compacto",
    "Médio",
    "Grande",
    "Extra Grande",
    "Utilitário Esportivo Compacto",
    "Utilitário Esportivo Compacto 4x4",
    "Utilitário Esportivo Grande",
    "Utilitário Esportivo Grande 4x4",
    "Fora de Estrada Compacto",
    "Fora de Estrada Grande",
    "Picape Compacta",
    "Picape",
    "Comercial",
    "Minivan",
    "Esportivo",
];

/// Split on runs of two or more spaces, the column gap of `pdftotext -layout`.
fn columns(line: &str) -> Vec<String> {
    line.split("  ")
        .map(str::trim)
        .filter(|cell| !cell.is_empty())
        .map(squeeze)
        .collect()
}

fn propulsion(cell: &str) -> Option<&'static str> {
    let folded = cell.to_lowercase();
    match () {
        _ if folded.contains("plug") => Some("PLUGIN_HYBRID"),
        _ if folded.starts_with("híbrido") || folded.starts_with("hibrido") => Some("HYBRID"),
        _ if folded.starts_with("elétrico") || folded.starts_with("eletrico") => Some("ELECTRIC"),
        _ if folded.starts_with("combustão") || folded.starts_with("combustao") => {
            Some("COMBUSTION")
        }
        _ => None,
    }
}

fn parse_row(cells: &[String]) -> Option<VehicleEconomy> {
    // category brand model version engine propulsion transmission air steering fuel …
    let at = (4..=6).find(|at| {
        cells.get(*at).is_some_and(|c| propulsion(c).is_some()) && {
            // Electric rows repeat the word as engine: the second one is the propulsion.
            !cells.get(at + 1).is_some_and(|c| propulsion(c).is_some())
        }
    })?;
    let propulsion = propulsion(&cells[at])?;
    let engine = at - 1;
    let brand = (1..=engine - 2)
        .rev()
        .find(|start| CATEGORIES.contains(&cells[..*start].join(" ").as_str()))?;
    let version = match engine - brand {
        2 => String::new(),
        3 => cells[brand + 2].clone(),
        _ => return None,
    };
    let fuel = match cells.get(at + 4)?.as_str() {
        "F" => "FLEX",
        "G" => "GASOLINE",
        "E" if propulsion == "ELECTRIC" => "ELECTRIC",
        "E" | "A" => "ETHANOL",
        "D" => "DIESEL",
        _ => return None,
    };
    // Fixed tail: …, 6 consumption cells, 2 electric equivalents, 2 plug-in
    // cells, MJ/km, range, two grades, CONPET seal.
    let tail = if matches!(cells.last()?.as_str(), "-" | "SIM" | "NÃO") {
        1
    } else {
        0
    };
    let end = cells.len().checked_sub(tail)?;
    let energy: Vec<&str> = cells
        .get(end.checked_sub(14)?..end)?
        .iter()
        .map(String::as_str)
        .collect();
    let km_l =
        |index: usize| br_decimal(energy[index], 1).filter(|value| (20..=600).contains(value));
    let blank = |index: usize| energy[index] == "\\";
    // Order: ethanol city, highway, combined, gasoline city, highway, combined.
    let shape = (0..12)
        .all(|i| blank(i) || br_decimal(energy[i], 2).is_some() || matches!(energy[i], "-" | "ND"));
    if !shape {
        return None;
    }
    let mj_km = br_decimal(energy[10], 2).filter(|value| (20..=900).contains(value));
    let vehicle = VehicleEconomy {
        id: String::new(),
        category: cells[..brand].join(" "),
        brand: cells[brand].clone(),
        model: cells[brand + 1].clone(),
        version,
        engine: cells[engine].clone(),
        transmission: cells.get(at + 1)?.clone(),
        propulsion,
        fuel,
        ethanol_city: km_l(0),
        ethanol_highway: km_l(1),
        gasoline_city: km_l(3),
        gasoline_highway: km_l(4),
        mj_km,
        range_km: energy[11]
            .parse()
            .ok()
            .filter(|value| (20..=1_200).contains(value)),
    };
    let known = match fuel {
        "ELECTRIC" => vehicle.mj_km.is_some(),
        "FLEX" => {
            vehicle.ethanol_city.is_some()
                && vehicle.gasoline_city.is_some()
                && vehicle.ethanol_highway.is_some()
                && vehicle.gasoline_highway.is_some()
        }
        "ETHANOL" => vehicle.ethanol_city.is_some() && vehicle.ethanol_highway.is_some(),
        _ => vehicle.gasoline_city.is_some() && vehicle.gasoline_highway.is_some(),
    };
    known.then_some(vehicle)
}

/// Parse the table. A row that names a propulsion but does not match the
/// profile is counted as refused, never repaired.
pub fn parse_fuel_economy(
    text: &str,
    edition: &str,
    source_url: &str,
) -> Result<(FuelEconomy, EconomyCounts), RoadError> {
    let mut counts = EconomyCounts {
        rows: 0,
        accepted: 0,
        duplicates: 0,
        refused: 0,
    };
    let mut found: BTreeMap<String, VehicleEconomy> = BTreeMap::new();
    for line in text.lines() {
        let cells = columns(line);
        if cells.len() < 24 || !cells.iter().take(8).any(|cell| propulsion(cell).is_some()) {
            continue;
        }
        counts.rows += 1;
        let Some(mut vehicle) = parse_row(&cells) else {
            counts.refused += 1;
            continue;
        };
        let base = slug(&format!(
            "{} {} {} {} {}",
            vehicle.brand, vehicle.model, vehicle.version, vehicle.engine, vehicle.transmission
        ));
        vehicle.id = base.clone();
        let mut copy = 1;
        let duplicate = loop {
            match found.get(&vehicle.id) {
                None => break false,
                Some(old) if *old == vehicle => break true,
                Some(_) => {
                    copy += 1;
                    vehicle.id = format!("{base}-{copy}");
                }
            }
        };
        if duplicate {
            counts.duplicates += 1;
        } else {
            counts.accepted += 1;
            found.insert(vehicle.id.clone(), vehicle);
        }
    }
    if counts.accepted < 100 || counts.refused * 10 > counts.rows {
        return refuse(format!("fuel economy profile changed: {counts:?}"));
    }
    let mut vehicles: Vec<_> = found.into_values().collect();
    vehicles.sort_by(|a, b| {
        (&a.brand, &a.model, &a.version, &a.id).cmp(&(&b.brand, &b.model, &b.version, &b.id))
    });
    Ok((
        FuelEconomy {
            format: ECONOMY_FORMAT,
            edition: edition.to_string(),
            source_url: source_url.to_string(),
            vehicles,
        },
        counts,
    ))
}

#[cfg(test)]
mod tests {
    use super::*;

    const FLEX: &str = "   Médio     CHEVROLET     ONIX     LT     1.0T - 12V     Combustão     A-6     S     E     F     44     162     5     B     0     121     99     \\     8,6     10,9     9,5     12,1     15,3     13,4     \\     \\     \\     \\     1,59     \\     C     C     -";
    const EV: &str = "   Compacto     MINI     Cooper     SE     Elétrico     Elétrico     A     S     E     E     0     0     0     A     \\     0     0     0     \\     \\     \\     \\     \\     \\     46,1     38,4     \\     \\     0,48     312     A     A     -";

    #[test]
    fn reads_a_flex_and_an_electric_row() {
        let flex = parse_row(&columns(FLEX)).unwrap();
        assert_eq!(
            (flex.brand.as_str(), flex.model.as_str(), flex.fuel),
            ("CHEVROLET", "ONIX", "FLEX")
        );
        assert_eq!(
            (flex.ethanol_city, flex.ethanol_highway),
            (Some(86), Some(109))
        );
        assert_eq!(
            (flex.gasoline_city, flex.gasoline_highway),
            (Some(121), Some(153))
        );
        assert_eq!((flex.mj_km, flex.range_km), (Some(159), None));
        let ev = parse_row(&columns(EV)).unwrap();
        assert_eq!(
            (ev.propulsion, ev.fuel, ev.mj_km, ev.range_km),
            ("ELECTRIC", "ELECTRIC", Some(48), Some(312))
        );
        assert_eq!(ev.gasoline_city, None);
    }

    #[test]
    fn a_blank_version_does_not_shift_the_other_columns() {
        let row = parse_row(&columns(&FLEX.replacen("     LT", "", 1))).unwrap();
        assert_eq!(
            (
                row.category.as_str(),
                row.brand.as_str(),
                row.model.as_str()
            ),
            ("Médio", "CHEVROLET", "ONIX")
        );
        assert_eq!(
            (row.version.as_str(), row.engine.as_str()),
            ("", "1.0T - 12V")
        );
        // Without a category the brand cannot be told from the model.
        assert!(parse_row(&columns(&FLEX.replacen("Médio", "Novo", 1))).is_none());
    }

    #[test]
    fn a_shifted_row_is_refused_not_repaired() {
        let shifted = FLEX.replacen("     10,9", "", 1);
        assert!(parse_row(&columns(&shifted)).is_none());
    }
}
