//! Road operators: reviewed names, official help numbers and payment links,
//! and ANTT operational bases.
use super::network::road_ref;
use super::text::{br_decimal, fold, squeeze};
use super::{refuse, RoadError};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};

pub const OPERATORS_FORMAT: &str = "abastevo.road-operators-v1";
const OPERATOR_TABLE: &str = include_str!("operators.json");

/// One reviewed row that ties the names each source uses for an operator.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct OperatorAlias {
    pub id: String,
    pub name: String,
    pub antt_plaza: Option<String>,
    pub antt_id: Option<String>,
    pub tariff: Option<String>,
    #[serde(default)]
    pub osm: Vec<String>,
    pub help: Option<String>,
    pub free_flow: Option<String>,
    /// Plaza number of ANTT labels that carry only a name, read from the text
    /// of the tariff page; 0 marks a plaza that the page no longer lists.
    #[serde(default)]
    pub plazas: BTreeMap<String, u32>,
    /// Month in which the concession stopped charging.
    pub ended: Option<String>,
}

pub fn operator_table() -> Result<Vec<OperatorAlias>, RoadError> {
    let table: Vec<OperatorAlias> = serde_json::from_str(OPERATOR_TABLE)
        .map_err(|error| RoadError(format!("operator table: {error}")))?;
    let ids: BTreeSet<_> = table.iter().map(|row| &row.id).collect();
    let names: Vec<_> = table.iter().flat_map(|row| &row.osm).collect();
    if ids.len() != table.len() || names.iter().collect::<BTreeSet<_>>().len() != names.len() {
        return refuse("operator table repeats an identity");
    }
    Ok(table)
}

#[derive(Debug, Clone, Serialize)]
pub struct Operator {
    pub id: String,
    pub name: String,
    pub roads: Vec<String>,
    pub ufs: Vec<String>,
    pub phone: Option<String>,
    pub whatsapp: Option<String>,
    pub site: Option<String>,
    pub free_flow: bool,
    pub payment_url: Option<String>,
    pub source_url: Option<String>,
    pub checked_on: Option<String>,
}

#[derive(Debug, Clone, Serialize)]
pub struct Base {
    pub operator_id: String,
    pub operator: String,
    pub road: String,
    pub uf: String,
    pub km: String,
    pub lat: f64,
    pub lon: f64,
}

#[derive(Debug, Clone, Serialize)]
pub struct Emergency {
    pub name: String,
    pub number: String,
    pub uf: Option<String>,
}

#[derive(Debug, Clone, Serialize)]
pub struct Operators {
    pub format: &'static str,
    pub generated_on: String,
    pub attribution: &'static str,
    pub operators: Vec<Operator>,
    pub bases: Vec<Base>,
    pub emergency: Vec<Emergency>,
    pub free_flow_due_days: u32,
}

/// Operator facts that the toll catalog adds: roads, states and gantries.
#[derive(Debug, Clone, Default)]
pub struct TollFacts {
    pub names: BTreeMap<String, String>,
    pub roads: BTreeMap<String, BTreeSet<String>>,
    pub ufs: BTreeMap<String, BTreeSet<String>>,
    pub gantries: BTreeSet<String>,
}

pub type Row = BTreeMap<String, String>;

pub fn csv_rows(text: &str, delimiter: u8) -> Result<Vec<Row>, RoadError> {
    let mut reader = csv::ReaderBuilder::new()
        .delimiter(delimiter)
        .from_reader(text.as_bytes());
    let header: Vec<String> = reader
        .headers()
        .map_err(|error| RoadError(format!("CSV header: {error}")))?
        .iter()
        .map(str::to_string)
        .collect();
    reader
        .records()
        .map(|record| {
            let record = record.map_err(|error| RoadError(format!("CSV row: {error}")))?;
            Ok(header
                .iter()
                .cloned()
                .zip(record.iter().map(squeeze))
                .collect())
        })
        .collect()
}

pub(crate) fn field<'a>(row: &'a Row, key: &str) -> Result<&'a str, RoadError> {
    row.get(key)
        .map(String::as_str)
        .ok_or_else(|| RoadError(format!("CSV column {key} missing")))
}

#[derive(Deserialize)]
struct Concession {
    id: String,
    ufs: Vec<String>,
    rod: Vec<String>,
    site: Option<String>,
    antt: Option<String>,
    tel: Option<String>,
    wa: Option<WhatsApp>,
}

#[derive(Deserialize)]
struct WhatsApp {
    n: Option<String>,
}

/// `0800 7 23 0153` and `0800-017-3536` to `0800 723 0153`, `0800 017 3536`.
fn phone(raw: &str) -> Option<String> {
    let digits: String = raw.chars().filter(char::is_ascii_digit).collect();
    match digits.len() {
        11 if digits.starts_with("0800") => Some(format!(
            "{} {} {}",
            &digits[..4],
            &digits[4..7],
            &digits[7..]
        )),
        11 => Some(format!(
            "({}) {}-{}",
            &digits[..2],
            &digits[2..7],
            &digits[7..]
        )),
        _ => None,
    }
}

fn secure(url: Option<&str>) -> Option<String> {
    url.filter(|value| value.starts_with("https://"))
        .map(str::to_string)
}

fn list(raw: &str) -> Vec<String> {
    raw.split(';')
        .map(str::trim)
        .filter(|v| !v.is_empty() && *v != "n/d")
        .map(str::to_string)
        .collect()
}

pub struct OperatorSources<'a> {
    pub concessions: &'a str,
    pub help: &'a str,
    pub free_flow: &'a str,
    pub emergency: &'a str,
    pub buildings: &'a str,
}

pub fn build_operators(
    table: &[OperatorAlias],
    sources: &OperatorSources<'_>,
    facts: &TollFacts,
    today: &str,
) -> Result<Operators, RoadError> {
    let concessions: Vec<Concession> = serde_json::from_str(sources.concessions)
        .map_err(|error| RoadError(format!("ANTT concessions: {error}")))?;
    let help = csv_rows(sources.help, b',')?;
    let free_flow = csv_rows(sources.free_flow, b',')?;
    let find = |rows: &[Row], key: &str, name: &Option<String>| {
        name.as_ref()
            .and_then(|name| rows.iter().find(|row| row.get(key) == Some(name)).cloned())
    };
    let mut operators = Vec::new();
    for alias in table.iter().filter(|alias| alias.ended.is_none()) {
        let antt = concessions
            .iter()
            .find(|c| Some(&c.id) == alias.antt_id.as_ref());
        let help_row = find(&help, "concessao", &alias.help);
        let flow = find(&free_flow, "concessionaria", &alias.free_flow);
        let mut roads: BTreeSet<String> = facts.roads.get(&alias.id).cloned().unwrap_or_default();
        let mut ufs: BTreeSet<String> = facts.ufs.get(&alias.id).cloned().unwrap_or_default();
        if let Some(concession) = antt {
            roads.extend(concession.rod.iter().cloned());
            ufs.extend(concession.ufs.iter().cloned());
        }
        for row in [&help_row, &flow].into_iter().flatten() {
            roads.extend(
                list(field(row, "rodovias")?)
                    .iter()
                    .map(|r| road_ref(r))
                    .filter(|r| !r.is_empty()),
            );
            ufs.extend(
                list(field(row, "ufs")?)
                    .into_iter()
                    .filter(|uf| uf.len() == 2),
            );
        }
        let help_phone = help_row
            .as_ref()
            .and_then(|row| phone(row.get("telefone_socorro")?));
        let charging = flow
            .as_ref()
            .is_some_and(|row| row.get("status").is_some_and(|s| s == "ativo"));
        let gantry = facts.gantries.contains(&alias.id);
        operators.push(Operator {
            id: alias.id.clone(),
            name: alias.name.clone(),
            roads: roads.into_iter().collect(),
            ufs: ufs.into_iter().collect(),
            phone: help_phone.or_else(|| antt.and_then(|c| phone(c.tel.as_deref()?))),
            whatsapp: antt.and_then(|c| phone(c.wa.as_ref()?.n.as_deref()?)),
            site: antt.and_then(|c| secure(c.site.as_deref())),
            free_flow: charging || gantry,
            payment_url: flow
                .as_ref()
                .filter(|_| charging)
                .and_then(|row| secure(row.get("url_oficial").map(String::as_str))),
            source_url: help_row
                .as_ref()
                .and_then(|row| secure(row.get("url_verificacao").map(String::as_str)))
                .or_else(|| antt.and_then(|c| secure(c.antt.as_deref()))),
            checked_on: help_row
                .as_ref()
                .and_then(|row| row.get("verificado_em").cloned())
                .or_else(|| {
                    flow.as_ref()
                        .and_then(|row| row.get("atualizado_em").cloned())
                }),
        });
    }
    // Operators that only the toll map knows stay listed without a number.
    for (id, name) in &facts.names {
        if table.iter().any(|alias| alias.id == *id) {
            continue;
        }
        operators.push(Operator {
            id: id.clone(),
            name: name.clone(),
            roads: facts.roads.get(id).into_iter().flatten().cloned().collect(),
            ufs: facts.ufs.get(id).into_iter().flatten().cloned().collect(),
            phone: None,
            whatsapp: None,
            site: None,
            free_flow: facts.gantries.contains(id),
            payment_url: None,
            source_url: None,
            checked_on: None,
        });
    }
    operators.sort_by(|a, b| a.id.cmp(&b.id));
    let emergency = csv_rows(sources.emergency, b',')?
        .iter()
        .map(|row| {
            let uf = field(row, "uf")?;
            Ok(Emergency {
                name: field(row, "orgao")?.to_string(),
                number: field(row, "numero")?.to_string(),
                uf: (uf != "BR").then(|| uf.to_string()),
            })
        })
        .collect::<Result<_, RoadError>>()?;
    Ok(Operators {
        format: OPERATORS_FORMAT,
        generated_on: today.to_string(),
        attribution:
            "ANTT; Sem Parar dados abertos (CC BY 4.0); © colaboradores do OpenStreetMap (ODbL)",
        operators,
        bases: bases(table, sources.buildings)?,
        emergency,
        free_flow_due_days: 30,
    })
}

fn bases(table: &[OperatorAlias], raw: &str) -> Result<Vec<Base>, RoadError> {
    let mut found = Vec::new();
    for row in csv_rows(raw, b';')? {
        if fold(field(&row, "tipo_de_edificação")?) != "BASE OPERACIONAL"
            || fold(field(&row, "situacao")?) != "ATIVO"
        {
            continue;
        }
        let name = field(&row, "concessionaria")?;
        let Some(alias) = table
            .iter()
            .find(|alias| alias.antt_plaza.as_deref() == Some(name))
        else {
            return refuse(format!("base of an unknown concession {name}"));
        };
        if alias.ended.is_some() {
            continue;
        }
        let coordinate = |key: &str| -> Result<Option<f64>, RoadError> {
            let raw = field(&row, key)?.replace(',', ".");
            Ok(raw.parse::<f64>().ok())
        };
        let (Some(lat), Some(lon)) = (coordinate("latitude")?, coordinate("longitude")?) else {
            continue;
        };
        if !(-34.0..=6.0).contains(&lat) || !(-74.0..=-34.0).contains(&lon) {
            continue;
        }
        let km = field(&row, "km_m")?;
        found.push(Base {
            operator_id: alias.id.clone(),
            operator: alias.name.clone(),
            road: road_ref(field(&row, "rodovia")?),
            uf: field(&row, "uf")?.to_string(),
            km: br_decimal(km, 3).map_or_else(
                || km.to_string(),
                |m| format!("{}.{}", m / 1000, m % 1000 / 100),
            ),
            lat: super::geo::round5(lat),
            lon: super::geo::round5(lon),
        });
    }
    found.sort_by(|a, b| {
        (&a.operator_id, &a.road, &a.uf)
            .cmp(&(&b.operator_id, &b.road, &b.uf))
            .then(a.lat.total_cmp(&b.lat))
            .then(a.lon.total_cmp(&b.lon))
    });
    Ok(found)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_reviewed_table_is_consistent() {
        let table = operator_table().unwrap();
        assert!(table.len() > 60);
        assert!(table.iter().all(|row| row
            .id
            .chars()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-')));
    }

    #[test]
    fn phones_are_normalized_or_dropped() {
        assert_eq!(phone("0800-017-3536").as_deref(), Some("0800 017 3536"));
        assert_eq!(phone("0800 72 30 153").as_deref(), Some("0800 723 0153"));
        assert_eq!(phone("(31) 97201-6455").as_deref(), Some("(31) 97201-6455"));
        assert_eq!(phone("n/d"), None);
        assert_eq!(secure(Some("http://x")), None);
    }

    #[test]
    fn ended_concessions_have_no_operator_nor_base() {
        let table = operator_table().unwrap();
        let sources = OperatorSources {
            concessions: "[]",
            help: "concessao,rodovias,ufs,telefone_socorro,url_verificacao,verificado_em\nEPR Iguaçu,BR-277,PR,0800 277 0163,https://x,2026-11-09\n",
            free_flow: "concessionaria,rodovias,ufs,status,url_oficial,atualizado_em\nEPR Iguaçu,BR-277,PR,ativo,https://pay,2026-08-25\nVia Campo,BR-369,PR,adiado,https://no,2026-08-25\n",
            emergency: "orgao,numero,uf\nPRF,191,BR\n",
            buildings: "concessionaria;tipo_de_edificação;rodovia;uf;km_m;situacao;latitude;longitude\nECOSUL;Base operacional;BR-116;RS;1,5;Ativo;-31,0;-52,0\nEPR IGUAÇU;Base operacional;BR-277;PR;704,95;Ativo;-25,427031;-54,3641\n",
        };
        let result =
            build_operators(&table, &sources, &TollFacts::default(), "2026-12-21").unwrap();
        assert!(result.operators.iter().all(|o| o.id != "ecovias-sul"));
        let epr = result
            .operators
            .iter()
            .find(|o| o.id == "epr-iguacu")
            .unwrap();
        assert_eq!(
            (
                epr.phone.as_deref(),
                epr.payment_url.as_deref(),
                epr.free_flow
            ),
            (Some("0800 277 0163"), Some("https://pay"), true)
        );
        let campo = result
            .operators
            .iter()
            .find(|o| o.id == "via-campo")
            .unwrap();
        assert_eq!(
            (campo.free_flow, campo.payment_url.as_deref()),
            (false, None)
        );
        assert_eq!(result.bases.len(), 1);
        assert_eq!(
            (result.bases[0].km.as_str(), result.bases[0].lat),
            ("704.9", -25.42703)
        );
    }
}
