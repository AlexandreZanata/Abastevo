//! ANEEL residential tariffs (B1 conventional) and the tariff flag in force.
use super::text::{br_decimal, slug};
use super::{refuse, RoadError};
use serde::{Deserialize, Serialize};
use std::collections::BTreeMap;

pub const ENERGY_FORMAT: &str = "abastevo.home-energy-v1";

#[derive(Deserialize)]
struct Envelope {
    result: ResultPage,
}

#[derive(Deserialize)]
struct ResultPage {
    records: Vec<TariffRecord>,
}

#[derive(Deserialize)]
struct TariffRecord {
    #[serde(rename = "DscREH")]
    act: Option<String>,
    #[serde(rename = "SigAgente")]
    agent: String,
    #[serde(rename = "NumCNPJDistribuidora")]
    cnpj: String,
    #[serde(rename = "DatInicioVigencia")]
    valid_from: String,
    #[serde(rename = "DatFimVigencia")]
    valid_to: String,
    #[serde(rename = "DscBaseTarifaria")]
    base: String,
    #[serde(rename = "DscSubGrupo")]
    subgroup: String,
    #[serde(rename = "DscModalidadeTarifaria")]
    modality: String,
    #[serde(rename = "DscSubClasse")]
    subclass: String,
    #[serde(rename = "DscDetalhe")]
    detail: String,
    #[serde(rename = "DscUnidadeTerciaria")]
    unit: String,
    #[serde(rename = "VlrTUSD")]
    tusd: String,
    #[serde(rename = "VlrTE")]
    te: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct Distributor {
    pub id: String,
    pub name: String,
    pub cnpj: String,
    pub kwh_e4: i64,
    pub valid_from: String,
    pub valid_to: String,
    /// ANEEL leaves the act empty for a few distributors.
    pub act: Option<String>,
}

#[derive(Debug, Clone, Serialize)]
pub struct Flag {
    pub name: String,
    pub month: String,
    pub surcharge_e4: i64,
}

#[derive(Debug, Clone, Serialize)]
pub struct HomeEnergy {
    pub format: &'static str,
    pub generated_on: String,
    pub source_url: String,
    pub flag: Flag,
    pub distributors: Vec<Distributor>,
}

/// Tariffs valid on `today`; a R$/MWh value with centavos is R$/kWh with five
/// decimals, rounded half up to ten-thousandths.
pub fn parse_home_energy(
    tariffs: &str,
    flags: &str,
    flag_values: &str,
    today: &str,
    source_url: &str,
) -> Result<HomeEnergy, RoadError> {
    let page: Envelope = serde_json::from_str(tariffs)
        .map_err(|error| RoadError(format!("ANEEL tariffs: {error}")))?;
    let mut found: BTreeMap<String, Distributor> = BTreeMap::new();
    for row in page.result.records {
        let wanted = row.subgroup == "B1"
            && row.modality == "Convencional"
            && row.subclass == "Residencial"
            && row.base == "Tarifa de Aplicação"
            && row.detail == "Não se aplica"
            && row.unit == "MWh"
            && row.valid_from.as_str() <= today
            && today <= row.valid_to.as_str();
        if !wanted {
            continue;
        }
        let (Some(tusd), Some(te)) = (br_decimal(&row.tusd, 2), br_decimal(&row.te, 2)) else {
            return refuse(format!("ANEEL value of {} is not a number", row.agent));
        };
        let kwh_e4 = (tusd + te + 5) / 10;
        if !(2_000..=30_000).contains(&kwh_e4) {
            return refuse(format!("ANEEL tariff of {} out of range", row.agent));
        }
        let id = slug(&row.agent);
        let entry = Distributor {
            id: id.clone(),
            name: row.agent,
            cnpj: row.cnpj,
            kwh_e4,
            valid_from: row.valid_from,
            valid_to: row.valid_to,
            act: row.act,
        };
        match found.get(&id) {
            Some(old) if old.valid_from > entry.valid_from => {}
            _ => {
                found.insert(id, entry);
            }
        }
    }
    if found.len() < 80 {
        return refuse(format!("only {} distributors in force", found.len()));
    }
    Ok(HomeEnergy {
        format: ENERGY_FORMAT,
        generated_on: today.to_string(),
        source_url: source_url.to_string(),
        flag: flag_in_force(flags, flag_values, today)?,
        distributors: found.into_values().collect(),
    })
}

fn csv_rows(raw: &str) -> Vec<Vec<String>> {
    raw.lines()
        .skip(1)
        .map(|line| {
            line.split(';')
                .map(|cell| cell.trim().trim_matches('"').to_string())
                .collect()
        })
        .collect()
}

/// The flag of the current month; its surcharge is the value of the newest act
/// in force for that flag. Green has no surcharge.
pub fn flag_in_force(flags: &str, values: &str, today: &str) -> Result<Flag, RoadError> {
    let month = today
        .get(..7)
        .ok_or_else(|| RoadError("invalid flag month".into()))?;
    let Some(row) = csv_rows(flags)
        .into_iter()
        .find(|row| row.len() >= 3 && row[1].starts_with(month))
    else {
        return refuse(format!("no tariff flag for {month}"));
    };
    let name = row[2].clone();
    let surcharge_e4 = if name == "Verde" {
        0
    } else {
        csv_rows(values)
            .into_iter()
            .filter(|value| value.len() >= 5 && value[3] == name && value[2].as_str() <= today)
            .max_by(|a, b| a[2].cmp(&b[2]))
            .and_then(|value| br_decimal(&value[4], 2))
            .map(|value| (value + 5) / 10)
            .ok_or_else(|| RoadError(format!("no surcharge for flag {name}")))?
    };
    Ok(Flag {
        name,
        month: month.to_string(),
        surcharge_e4,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn flag_surcharge_uses_the_newest_act_in_force() {
        let flags =
            "h\n\"g\";\"2026-09-01\";\"Amarela\";\"18,85\"\n\"g\";\"2026-12-01\";\"Verde\";\",00\"";
        let values = "h\n\"g\";\"a\";\"2022-07-01\";\"Amarela\";\"29,89\"\n\"g\";\"b\";\"2024-04-01\";\"Amarela\";\"18,85\"\n\"g\";\"c\";\"2027-01-01\";\"Amarela\";\"99,00\"";
        let yellow = flag_in_force(flags, values, "2026-09-10").unwrap();
        assert_eq!(
            (yellow.name.as_str(), yellow.surcharge_e4),
            ("Amarela", 189)
        );
        assert_eq!(
            flag_in_force(flags, values, "2026-12-21")
                .unwrap()
                .surcharge_e4,
            0
        );
        assert!(flag_in_force(flags, values, "2027-01-02").is_err());
    }

    #[test]
    fn only_tariffs_in_force_count_and_an_empty_act_stays_empty() {
        let row = |agent: &str, from: &str, to: &str, act: &str, tusd: &str| {
            format!(
                r#"{{"DscREH":{act},"SigAgente":"{agent}","NumCNPJDistribuidora":"1","DatInicioVigencia":"{from}","DatFimVigencia":"{to}","DscBaseTarifaria":"Tarifa de Aplicação","DscSubGrupo":"B1","DscModalidadeTarifaria":"Convencional","DscSubClasse":"Residencial","DscDetalhe":"Não se aplica","DscUnidadeTerciaria":"MWh","VlrTUSD":"{tusd}","VlrTE":"300,05"}}"#
            )
        };
        let mut rows: Vec<String> = (0..80)
            .map(|n| {
                row(
                    &format!("Agent {n}"),
                    "2026-06-01",
                    "2027-05-31",
                    "\"REH 1\"",
                    "500,00",
                )
            })
            .collect();
        rows.push(row("CEA", "2026-04-13", "2027-05-24", "null", "784,10"));
        rows.push(row(
            "Agent 0",
            "2025-06-01",
            "2026-05-31",
            "\"REH 0\"",
            "400,00",
        ));
        let page = format!("{{\"result\":{{\"records\":[{}]}}}}", rows.join(","));
        let flags = "h\n\"g\";\"2026-12-01\";\"Verde\";\",00\"";
        let home = parse_home_energy(&page, flags, "h", "2026-12-21", "u").unwrap();
        assert_eq!(home.distributors.len(), 81);
        let cea = home.distributors.iter().find(|d| d.name == "CEA").unwrap();
        assert_eq!((cea.kwh_e4, cea.act.as_deref()), (10_842, None));
        let first = home
            .distributors
            .iter()
            .find(|d| d.name == "Agent 0")
            .unwrap();
        assert_eq!((first.kwh_e4, first.act.as_deref()), (8_001, Some("REH 1")));
    }

    #[test]
    fn a_short_list_is_refused() {
        assert!(
            parse_home_energy("{\"result\":{\"records\":[]}}", "", "", "2026-12-21", "").is_err()
        );
    }
}
