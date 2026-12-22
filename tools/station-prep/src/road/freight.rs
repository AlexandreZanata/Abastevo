//! ANTT freight floor: the four coefficient tables of Annex II of Resolution
//! 5.867/2020, read from the act in force (an official text).
use super::text::{br_decimal, fold, html_tables, strip_tags};
use super::{refuse, RoadError};
use serde::Serialize;
use std::collections::BTreeMap;

pub const FREIGHT_FORMAT: &str = "abastevo.freight-floor-v1";
const AXLES: [u8; 7] = [2, 3, 4, 5, 6, 7, 9];

/// Cargo wording of the act and the stable code of each kind.
const CARGO: [(&str, &str); 12] = [
    ("GRANEL SOLIDO", "SOLID_BULK"),
    ("GRANEL LIQUIDO", "LIQUID_BULK"),
    ("FRIGORIFICADA OU AQUECIDA", "REFRIGERATED"),
    ("CONTEINERIZADA", "CONTAINER"),
    ("CARGA GERAL", "GENERAL"),
    ("NEOGRANEL", "NEO_BULK"),
    ("PERIGOSA GRANEL SOLIDO", "DANGEROUS_SOLID_BULK"),
    ("PERIGOSA GRANEL LIQUIDO", "DANGEROUS_LIQUID_BULK"),
    (
        "PERIGOSA FRIGORIFICADA OU AQUECIDA",
        "DANGEROUS_REFRIGERATED",
    ),
    ("PERIGOSA CONTEINERIZADA", "DANGEROUS_CONTAINER"),
    ("PERIGOSA CARGA GERAL", "DANGEROUS_GENERAL"),
    ("CARGA GRANEL PRESSURIZADA", "PRESSURIZED_BULK"),
];

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Coefficients {
    /// Displacement coefficient, ten-thousandths of a real per km.
    pub ccd_e4: i64,
    /// Loading and unloading coefficient, centavos.
    pub cc: i64,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct CargoRow {
    pub cargo: &'static str,
    pub axles: BTreeMap<u8, Coefficients>,
}

#[derive(Debug, Clone, Serialize)]
pub struct FreightTable {
    pub code: &'static str,
    pub combination: bool,
    pub high_performance: bool,
    pub rows: Vec<CargoRow>,
}

#[derive(Debug, Clone, Serialize)]
pub struct FreightFloor {
    pub format: &'static str,
    pub act: String,
    pub act_date: String,
    pub effective_from: String,
    pub diesel_reference_milli: i64,
    pub source_url: String,
    pub tables: Vec<FreightTable>,
}

/// Parse the act page. `effective_from` is reviewed input: the act enters
/// into force the day after publication, which the page itself does not date.
pub fn parse_freight_act(
    page: &str,
    act: &str,
    act_date: &str,
    effective_from: &str,
    source_url: &str,
) -> Result<FreightFloor, RoadError> {
    let text = strip_tags(page);
    let folded = fold(&text);
    let mut wanted = fold(act);
    // The page writes "PORTARIA SUROC Nº 22", the short name is "22/2026".
    if let Some((number, _)) = act.rsplit_once('/') {
        wanted = fold(number).replacen("SUROC ", "SUROC N ", 1);
    }
    let normalized = folded
        .replace("SUROC Nº", "SUROC N")
        .replace("SUROC NO ", "SUROC N ");
    if !normalized.contains(&wanted) {
        return refuse(format!("freight act {act} not found in the page"));
    }
    let diesel_reference_milli = text
        .split_once("R$ ")
        .and_then(|(_, rest)| rest.split_whitespace().next())
        .and_then(|value| br_decimal(value, 3))
        .ok_or_else(|| RoadError("freight act without the diesel reference price".into()))?;
    let mut blocks: Vec<Vec<CargoRow>> = Vec::new();
    for table in html_tables(page) {
        let rows = cargo_rows(&table)?;
        // The official page prints table D twice; only an exact repeat of
        // the table just read is the same table.
        if !rows.is_empty() && blocks.last() != Some(&rows) {
            blocks.push(rows);
        }
    }
    if blocks.len() != 4 {
        return refuse(format!(
            "freight act has {} tables, expected 4",
            blocks.len()
        ));
    }
    let layout = [
        ("A", true, false),
        ("B", false, false),
        ("C", true, true),
        ("D", false, true),
    ];
    let mut tables = Vec::new();
    for ((code, combination, high_performance), rows) in layout.into_iter().zip(blocks) {
        if rows.len() != CARGO.len() {
            return refuse(format!("table {code} has {} cargo rows", rows.len()));
        }
        tables.push(FreightTable {
            code,
            combination,
            high_performance,
            rows,
        });
    }
    Ok(FreightFloor {
        format: FREIGHT_FORMAT,
        act: act.to_string(),
        act_date: act_date.to_string(),
        effective_from: effective_from.to_string(),
        diesel_reference_milli,
        source_url: source_url.to_string(),
        tables,
    })
}

fn cargo_rows(table: &[Vec<String>]) -> Result<Vec<CargoRow>, RoadError> {
    let mut rows = Vec::new();
    let mut pending: Option<(&'static str, Vec<Option<i64>>)> = None;
    for cells in table {
        let joined = fold(&cells.join(" "));
        if joined.contains("DESLOCAMENTO CCD") {
            let cargo = cells
                .iter()
                .find_map(|cell| {
                    let name = fold(cell);
                    CARGO
                        .iter()
                        .find(|(label, _)| *label == name)
                        .map(|(_, code)| *code)
                })
                .ok_or_else(|| RoadError(format!("unknown cargo in {joined}")))?;
            pending = Some((cargo, values(cells, 4)?));
        } else if joined.contains("CARGA E DESCARGA CC") {
            let (cargo, ccd) = pending
                .take()
                .ok_or_else(|| RoadError("loading row without displacement row".into()))?;
            let cc = values(cells, 2)?;
            let mut axles = BTreeMap::new();
            for ((axle, ccd), cc) in AXLES.into_iter().zip(ccd).zip(cc) {
                match (ccd, cc) {
                    (Some(ccd_e4), Some(cc)) if ccd_e4 > 0 && cc > 0 => {
                        axles.insert(axle, Coefficients { ccd_e4, cc });
                    }
                    (None, None) => {}
                    _ => return refuse(format!("{cargo} with {axle} axles is incomplete")),
                }
            }
            if axles.is_empty() {
                return refuse(format!("{cargo} has no coefficients"));
            }
            rows.push(CargoRow { cargo, axles });
        }
    }
    Ok(rows)
}

/// The seven axle columns after the unit cell; an empty cell is not offered.
fn values(cells: &[String], digits: usize) -> Result<Vec<Option<i64>>, RoadError> {
    let unit = cells
        .iter()
        .position(|cell| matches!(cell.as_str(), "R$/km" | "R$"))
        .ok_or_else(|| RoadError("coefficient row without unit".into()))?;
    let columns = &cells[unit + 1..];
    if columns.len() != AXLES.len() {
        return refuse(format!("coefficient row has {} columns", columns.len()));
    }
    columns
        .iter()
        .map(|cell| match cell.trim() {
            "" | "-" => Ok(None),
            value => br_decimal(value, digits)
                .map(Some)
                .ok_or_else(|| RoadError(format!("invalid coefficient {value}"))),
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Four tables that differ in one coefficient, as in the act.
    fn page(rows: &str) -> String {
        let tables: Vec<String> = ["1.067,06", "1.067,07", "1.067,08", "1.067,09"]
            .iter()
            .map(|cc| {
                format!(
                    "<table><tr><td>Tipo de carga</td></tr>{}</table>",
                    rows.replacen("1.067,06", cc, 1)
                )
            })
            .collect();
        format!(
            "<p>PORTARIA SUROC Nº 22, DE 28 DE SETEMBRO DE 2026</p><p>R$ 7,33 por litro</p>{}",
            tables.concat()
        )
    }

    fn all_rows() -> String {
        let names = [
            "Granel sólido",
            "Granel líquido",
            "Frigorificada ou Aquecida",
            "Conteinerizada",
            "Carga Geral",
            "Neogranel",
            "Perigosa (granel sólido)",
            "Perigosa (granel líquido)",
            "Perigosa (frigorificada ou aquecida)",
            "Perigosa (conteinerizada)",
            "Perigosa (carga geral)",
            "Carga Granel Pressurizada",
        ];
        names
            .iter()
            .map(|name| {
                format!(
                    "<tr><td>{name}</td><td>Deslocamento (CCD)</td><td>R$/km</td><td></td><td>5,2177</td><td>5,9180</td><td>6,8284</td><td>7,5347</td><td>8,2727</td><td>9,4114</td></tr>\
                     <tr><td>Carga e descarga (CC)</td><td>R$</td><td></td><td>541,86</td><td>588,86</td><td>657,56</td><td>671,93</td><td>831,66</td><td>1.067,06</td></tr>"
                )
            })
            .collect()
    }

    #[test]
    fn reads_four_tables_and_keeps_missing_axles_out() {
        let floor = parse_freight_act(
            &page(&all_rows()),
            "Portaria SUROC 22/2026",
            "2026-09-28",
            "2026-09-30",
            "u",
        )
        .unwrap();
        assert_eq!(floor.diesel_reference_milli, 7330);
        assert_eq!(
            floor.tables.iter().map(|t| t.code).collect::<Vec<_>>(),
            ["A", "B", "C", "D"]
        );
        let general = floor.tables[0]
            .rows
            .iter()
            .find(|r| r.cargo == "GENERAL")
            .unwrap();
        assert_eq!(
            general.axles[&5],
            Coefficients {
                ccd_e4: 68_284,
                cc: 65_756
            }
        );
        assert_eq!(general.axles[&9].cc, 106_706);
        assert!(!general.axles.contains_key(&2));
    }

    #[test]
    fn a_repeated_table_is_read_once_and_a_changed_one_refuses() {
        let good = page(&all_rows());
        let last = &good[good.rfind("<table>").unwrap()..];
        let read = |page: &str| parse_freight_act(page, "Portaria SUROC 22/2026", "", "", "");
        assert_eq!(read(&format!("{good}{last}")).unwrap().tables.len(), 4);
        assert!(read(&format!("{good}{}", last.replacen("541,86", "541,87", 1))).is_err());
    }

    #[test]
    fn refuses_another_act_a_missing_table_and_half_a_row() {
        let good = page(&all_rows());
        assert!(parse_freight_act(&good, "Portaria SUROC 23/2026", "", "", "").is_err());
        let three = good.replacen("<table>", "<div>", 1);
        assert!(parse_freight_act(&three, "Portaria SUROC 22/2026", "", "", "").is_err());
        let half = good.replacen("<td>541,86</td>", "<td></td>", 1);
        assert!(parse_freight_act(&half, "Portaria SUROC 22/2026", "", "", "").is_err());
    }
}
