//! ANTT toll tables: one page per concession, category 1 per plaza.
use super::text::{br_decimal, dot_decimal, fold, html_tables, iso_date, strip_tags};
use super::tolls::MAX_CHARGE;
use super::{refuse, RoadError};
use std::collections::{BTreeMap, BTreeSet};

#[derive(Debug, Clone, Default, PartialEq, Eq, serde::Serialize)]
pub struct Price {
    pub car: Option<i64>,
    pub moto: Option<i64>,
    pub axle: Option<i64>,
    pub car_weekend: Option<i64>,
    pub moto_weekend: Option<i64>,
    pub axle_weekend: Option<i64>,
}

#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize)]
pub struct OperatorTariff {
    pub date: String,
    /// One value for every plaza of the concession.
    pub uniform: Option<Price>,
    pub by_number: BTreeMap<u32, Price>,
}

impl OperatorTariff {
    pub fn price(&self, number: Option<u32>) -> Option<&Price> {
        self.uniform
            .as_ref()
            .or_else(|| self.by_number.get(&number?))
    }

    pub fn contains(&self, car: i64) -> bool {
        self.uniform
            .iter()
            .chain(self.by_number.values())
            .any(|price| price.car == Some(car))
    }
}

/// Plaza number of labels like `P5`, `P05 Cascavel`, `Praça 01 - Florestal`,
/// `Free Flow 05 - Pedra Preta`, `Free Flow Jarú - P03`, `1 Norte`.
pub fn plaza_number(label: &str) -> Option<u32> {
    let folded = fold(label);
    let words: Vec<&str> = folded.split(' ').collect();
    let leading = |word: &str| {
        let digits: String = word.chars().take_while(char::is_ascii_digit).collect();
        let rest = &word[digits.len()..];
        (!digits.is_empty() && digits.len() <= 2 && rest.len() <= 1)
            .then(|| digits.parse().ok())
            .flatten()
    };
    for (index, word) in words.iter().enumerate() {
        if let Some(number) = word.strip_prefix('P').and_then(leading) {
            return Some(number);
        }
        let named = matches!(*word, "P" | "PRACA") || (*word == "FLOW" && index > 0);
        if named {
            if let Some(number) = words.get(index + 1).and_then(|next| leading(next)) {
                return Some(number);
            }
        }
    }
    leading(words.first()?)
}

fn trimmed(row: &[String]) -> &[String] {
    let start = row.iter().position(|c| !c.is_empty()).unwrap_or(row.len());
    let end = row
        .iter()
        .rposition(|c| !c.is_empty())
        .map_or(start, |at| at + 1);
    &row[start..end]
}

/// A price in centavos, or nothing for a cell without a digit, such as a dash.
/// `11,40` and `11.40` are the same price. Dots separate thousands only beside a
/// comma, so `1.140` and `1140` have no certain meaning and hold the page, as a
/// price that no toll can have does (B-BR-ROAD-02).
fn amount(cell: &str) -> Result<Option<i64>, RoadError> {
    if !cell.contains(|c: char| c.is_ascii_digit()) {
        return Ok(None);
    }
    let text = cell.trim().trim_start_matches("R$").trim();
    let value = match (text.split_once(','), text.split_once('.')) {
        (Some((whole, _)), _) => {
            let mut groups = whole.split('.');
            let first = groups.next().map_or(0, str::len);
            let grouped = groups.all(|group| group.len() == 3);
            (grouped && (first <= 3 || !whole.contains('.')))
                .then(|| br_decimal(text, 2))
                .flatten()
        }
        (None, Some((_, fraction))) if fraction.len() <= 2 => dot_decimal(text, 2),
        _ => None,
    };
    match value {
        Some(value) if value <= MAX_CHARGE => Ok(Some(value)),
        _ => refuse(format!("toll price without a certain meaning: {cell:?}")),
    }
}

/// Values after the multiplier column of a category row.
fn category_values(row: &[String]) -> Result<Option<Vec<Option<i64>>>, RoadError> {
    let cells = trimmed(row);
    let multiplier = cells
        .iter()
        .skip(2)
        .position(|cell| matches!(fold(cell).as_str(), "SIMPLES" | "DUPLA"));
    multiplier
        .and_then(|at| cells.get(at + 4..))
        .map(|values| values.iter().map(|cell| amount(cell)).collect())
        .transpose()
}

/// Motorcycle price per plaza. The row carries dashes or nothing when the
/// contract exempts motorcycles; one dash among prices is only a missing value.
fn motorcycle_values(row: &[String], plazas: usize) -> Result<Vec<Option<i64>>, RoadError> {
    let mut values = category_values(row)?.unwrap_or_default();
    if values.iter().any(Option::is_some) {
        values.resize(plazas, None);
        return Ok(values);
    }
    if trimmed(row)
        .iter()
        .skip(2)
        .any(|cell| cell.contains([',', '.']))
    {
        return refuse("motorcycle row with prices in unknown columns");
    }
    Ok(vec![Some(0); plazas])
}

fn header_numbers(row: &[String]) -> Option<Vec<(u32, bool)>> {
    let cells = trimmed(row);
    cells
        .iter()
        .map(|cell| {
            let folded = fold(cell);
            let words: Vec<&str> = folded.split(' ').collect();
            let weekend = words.last() == Some(&"FDS");
            (words.len() <= 3)
                .then(|| plaza_number(cell).map(|number| (number, weekend)))
                .flatten()
        })
        .collect()
}

pub fn parse_tariff_page(page: &str) -> Result<OperatorTariff, RoadError> {
    let text = strip_tags(page);
    let date = ["Atualizado em ", "Publicado em "]
        .iter()
        .find_map(|label| {
            text.split_once(label)
                .and_then(|(_, rest)| iso_date(rest.get(..10)?))
        })
        .ok_or_else(|| RoadError("tariff page without date".into()))?;
    let mut found: Option<OperatorTariff> = None;
    for table in html_tables(page) {
        let Some(tariff) = table_tariff(&table, &date)? else {
            continue;
        };
        match &found {
            Some(old) if *old != tariff => return refuse("tariff page with two different tables"),
            _ => found = Some(tariff),
        }
    }
    found.ok_or_else(|| RoadError("tariff page without a category table".into()))
}

fn table_tariff(table: &[Vec<String>], date: &str) -> Result<Option<OperatorTariff>, RoadError> {
    let position = |wanted: &str, kind: &str| {
        table.iter().position(|row| {
            let cells = trimmed(row);
            cells.len() > 5 && cells[0] == wanted && fold(&cells[1]).starts_with(kind)
        })
    };
    let Some(car_row) = position("1", "AUTOMOVEL") else {
        return Ok(None);
    };
    let Some(cars) = category_values(&table[car_row])? else {
        return refuse("tariff table without values");
    };
    let motos = table
        .iter()
        .find(|row| {
            trimmed(row)
                .get(1)
                .is_some_and(|cell| fold(cell).starts_with("MOTOCICLETA"))
        })
        .map(|row| motorcycle_values(row, cars.len()))
        .transpose()?;
    let trucks = match position("2", "CAMINHAO") {
        Some(at) => category_values(&table[at])?,
        None => None,
    };
    let price = |index: usize| Price {
        car: cars[index],
        moto: cars[index].and_then(|_| motos.as_ref().and_then(|values| values[index])),
        axle: trucks
            .as_ref()
            .and_then(|values| values.get(index).copied().flatten())
            .filter(|value| value % 2 == 0)
            .map(|value| value / 2)
            .or(cars[index]),
        ..Price::default()
    };
    let mut tariff = OperatorTariff {
        date: date.to_string(),
        uniform: None,
        by_number: BTreeMap::new(),
    };
    if cars.len() == 1 {
        tariff.uniform = Some(price(0));
        return Ok(Some(tariff));
    }
    let numbers = table[..car_row]
        .iter()
        .rev()
        .find_map(|row| header_numbers(row).filter(|numbers| numbers.len() == cars.len()))
        .ok_or_else(|| {
            RoadError(format!(
                "tariff header does not match {} values",
                cars.len()
            ))
        })?;
    for (index, (number, weekend)) in numbers.into_iter().enumerate() {
        let value = price(index);
        let entry = tariff.by_number.entry(number).or_default();
        if weekend {
            (entry.car_weekend, entry.moto_weekend, entry.axle_weekend) =
                (value.car, value.moto, value.axle);
        } else if entry.car.is_some() {
            return refuse(format!("plaza {number} appears twice"));
        } else {
            (entry.car, entry.moto, entry.axle) = (value.car, value.moto, value.axle);
        }
    }
    let distinct: BTreeSet<_> = tariff
        .by_number
        .values()
        .map(|p| (p.car, p.moto, p.axle, p.car_weekend))
        .collect();
    if distinct.len() == 1 {
        tariff.uniform = tariff.by_number.values().next().cloned();
    }
    Ok(Some(tariff))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn page(rows: &str) -> String {
        format!("<p>Publicado em 01/06/2022 08h42 Atualizado em 05/11/2026 14h43</p><table>{rows}</table>")
    }

    #[test]
    fn numbers_are_read_from_every_known_label() {
        for (label, number) in [
            ("P5", Some(5)),
            ("P05 CASCAVEL", Some(5)),
            ("P 01", Some(1)),
            ("P3-Gravatai", Some(3)),
            ("Praça 01 - Florestal", Some(1)),
            ("Free Flow 05 - Pedra Preta", Some(5)),
            ("Free Flow Jarú -  P03", Some(3)),
            ("Free Flow Jandaia - P03B", Some(3)),
            ("1 Norte (Mairiporã)", Some(1)),
            ("P9 FREEFLOW VITORINO", Some(9)),
            ("Moreira César Norte", None),
            ("Validador 7012 Rolândia_", None),
            ("PE01 - Floresta", None),
        ] {
            assert_eq!(plaza_number(label), number, "{label}");
        }
    }

    #[test]
    fn reads_plazas_weekends_and_exempt_motorcycles() {
        let tariff = parse_tariff_page(&page(
            "<tr><th>Categoria</th></tr><tr><td>Praça 7</td><td>Praça 8</td><td>P8 FDS</td><td></td></tr>\
             <tr><td>1</td><td>Automóvel, caminhonete e furgão</td><td>2</td><td>Simples</td><td>1,0</td><td>14,70</td><td>4,90</td><td>8,10</td></tr>\
             <tr><td>2</td><td>Caminhão leve</td><td>2</td><td>Dupla</td><td>2,0</td><td>29,40</td><td>9,80</td><td>16,20</td></tr>\
             <tr><td>11</td><td>Motocicletas, motonetas</td><td>-</td><td>-</td><td>-</td><td>-</td><td>-</td><td>-</td></tr>",
        ))
        .unwrap();
        assert_eq!(tariff.date, "2026-11-05");
        let eighth = tariff.price(Some(8)).unwrap();
        assert_eq!(
            (eighth.car, eighth.car_weekend, eighth.moto, eighth.axle),
            (Some(490), Some(810), Some(0), Some(490))
        );
        assert!(tariff.uniform.is_none() && tariff.contains(1470) && !tariff.contains(1471));
        assert!(tariff.price(None).is_none());
    }

    #[test]
    fn one_value_serves_every_plaza() {
        let tariff = parse_tariff_page(&page(
            "<tr><td>P1, P2, P3 e P4</td></tr><tr><td></td><td>1</td><td>Automóvel</td><td>2</td><td>Simples</td><td>1,0</td><td>3,00</td><td></td></tr>\
             <tr><td>9</td><td>Motocicletas</td><td>2</td><td>Simples</td><td>0,5</td><td>1,50</td></tr>",
        ))
        .unwrap();
        assert_eq!(tariff.price(None).unwrap().moto, Some(150));
    }

    #[test]
    fn one_dash_does_not_exempt_motorcycles_everywhere() {
        let rows = |moto: &str| {
            page(&format!(
                "<tr><td>P1</td><td>P2</td><td>P3</td></tr>\
                 <tr><td>1</td><td>Automóvel</td><td>2</td><td>Simples</td><td>1,0</td><td>10,80</td><td>10,80</td><td>-</td></tr>\
                 <tr><td>11</td><td>Motocicletas</td>{moto}</tr>"
            ))
        };
        let read = |moto: &str| parse_tariff_page(&rows(moto));
        let paid =
            read("<td>2</td><td>Simples</td><td>0,5</td><td>5,40</td><td>5,40</td><td>-</td>")
                .unwrap();
        assert_eq!(paid.price(Some(2)).unwrap().moto, Some(540));
        assert_eq!(paid.price(Some(3)), Some(&Price::default()));
        let exempt = read("<td>-</td><td>Dupla</td><td>-</td><td>-</td><td>-</td><td>-</td>");
        assert_eq!(exempt.unwrap().price(Some(1)).unwrap().moto, Some(0));
        assert!(read("<td>2</td><td>0,5</td><td>5,40</td><td>5,40</td><td>-</td>").is_err());
    }

    /// One plaza: a car, a truck of two axles and a motorcycle.
    fn one_plaza(car: &str, truck: &str, moto: &str) -> Result<OperatorTariff, RoadError> {
        parse_tariff_page(&page(&format!(
            "<tr><td>1</td><td>Automóvel</td><td>2</td><td>Simples</td><td>1,0</td><td>{car}</td></tr>\
             <tr><td>2</td><td>Caminhão leve</td><td>2</td><td>Dupla</td><td>2,0</td><td>{truck}</td></tr>\
             <tr><td>9</td><td>Motocicletas</td><td>2</td><td>Simples</td><td>0,5</td><td>{moto}</td></tr>"
        )))
    }

    #[test]
    fn a_decimal_point_and_a_comma_are_the_same_price() {
        let comma = one_plaza("11,40", "22,80", "5,70").unwrap();
        assert_eq!(comma.price(None).unwrap().car, Some(1140));
        assert_eq!(comma.price(None).unwrap().axle, Some(1140));
        assert_eq!(comma.price(None).unwrap().moto, Some(570));
        assert_eq!(one_plaza("11.40", "22.80", "5.70").unwrap(), comma);
        assert_eq!(one_plaza("R$ 11.40", "R$ 22,80", "5,7").unwrap(), comma);
    }

    #[test]
    fn a_price_without_a_certain_meaning_holds_the_page() {
        for cell in [
            "1.140", "1140", "11", "1.140,00", "200,01", "1.1,40", "11.4.0", "11,40*", "11,405",
            "-11,40",
        ] {
            assert!(one_plaza(cell, "22,80", "5,70").is_err(), "car {cell}");
            assert!(one_plaza("11,40", cell, "5,70").is_err(), "truck {cell}");
            assert!(one_plaza("11,40", "22,80", cell).is_err(), "moto {cell}");
        }
        assert_eq!(
            one_plaza("200,00", "", "5,70")
                .unwrap()
                .price(None)
                .unwrap(),
            &Price {
                car: Some(20_000),
                moto: Some(570),
                axle: Some(20_000),
                ..Price::default()
            }
        );
    }

    #[test]
    fn motorcycle_prices_with_a_point_in_unknown_columns_are_not_an_exemption() {
        let read = |price: &str| {
            parse_tariff_page(&page(&format!(
                "<tr><td>1</td><td>Automóvel</td><td>2</td><td>Simples</td><td>1,0</td><td>11,40</td></tr>\
                 <tr><td>9</td><td>Motocicletas</td><td>2</td><td>-</td><td>{price}</td></tr>"
            )))
        };
        assert!(read("5,70").is_err());
        assert!(read("5.70").is_err());
        assert_eq!(read("-").unwrap().price(None).unwrap().moto, Some(0));
    }

    #[test]
    fn a_header_that_does_not_match_is_refused() {
        let broken = page("<tr><td>P1</td><td>P2</td></tr><tr><td>1</td><td>Automóvel</td><td>2</td><td>Simples</td><td>1,0</td><td>3,00</td><td>4,00</td><td>5,00</td></tr>");
        assert!(parse_tariff_page(&broken).is_err());
    }
}
