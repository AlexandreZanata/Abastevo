//! ANP lubricant monitoring (PML): counts by brand and year.
use super::text::{fold, squeeze};
use super::{refuse, RoadError};
use serde::Serialize;
use std::collections::BTreeMap;

pub const OILS_FORMAT: &str = "abastevo.motor-oils-v1";
/// Brands and failures older than this many years are history, not guidance.
const WINDOW_YEARS: i32 = 5;

#[derive(Debug, Clone, Serialize)]
pub struct YearCount {
    pub year: i32,
    pub samples: u32,
    pub nonconforming: u32,
}

#[derive(Debug, Clone, Serialize)]
pub struct BrandCount {
    pub brand: String,
    pub holder: String,
    pub samples: u32,
    pub nonconforming: u32,
    pub last_year: i32,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub struct Failure {
    pub year: i32,
    pub brand: String,
    pub holder: String,
    pub grade: String,
    pub level: String,
    pub batch: String,
    pub bulletin: String,
    pub summary: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct MotorOils {
    pub format: &'static str,
    pub generated_on: String,
    pub source_url: String,
    pub window_from: i32,
    pub years: Vec<YearCount>,
    pub brands: Vec<BrandCount>,
    pub recent_nonconforming: Vec<Failure>,
}

pub fn parse_motor_oils(text: &str, today: &str, source_url: &str) -> Result<MotorOils, RoadError> {
    let mut reader = csv::ReaderBuilder::new()
        .delimiter(b';')
        .flexible(true)
        .from_reader(text.as_bytes());
    let header: Vec<String> = reader
        .headers()
        .map_err(|error| RoadError(format!("PML header: {error}")))?
        .iter()
        .map(fold)
        .collect();
    let column = |name: &str| {
        header
            .iter()
            .position(|cell| cell == name)
            .ok_or_else(|| RoadError(format!("PML column {name} missing")))
    };
    let (holder, brand, grade, level, batch, result, summary, bulletin, year) = (
        column("DETENTOR")?,
        column("MARCA COMERCIAL")?,
        column("GRAU SAE")?,
        column("NIVEL DESEMPENHO")?,
        column("LOTE")?,
        column("RESULTADO FINAL")?,
        column("RESUMO")?,
        column("BOLETIM")?,
        column("ANO")?,
    );
    let current: i32 = today[..4]
        .parse()
        .map_err(|_| RoadError("invalid date".into()))?;
    let window_from = current - WINDOW_YEARS + 1;
    let mut years: BTreeMap<i32, YearCount> = BTreeMap::new();
    let mut brands: BTreeMap<(String, String), BrandCount> = BTreeMap::new();
    let mut failures = Vec::new();
    let (mut rows, mut refused) = (0usize, 0usize);
    for record in reader.records() {
        rows += 1;
        let Ok(record) = record else {
            refused += 1;
            continue;
        };
        let cell = |index: usize| squeeze(record.get(index).unwrap_or(""));
        let failed = match fold(&cell(result)).as_str() {
            "CONFORME" => false,
            "NAO CONFORME" => true,
            _ => {
                refused += 1;
                continue;
            }
        };
        let Some(sampled) = cell(year)
            .parse::<i32>()
            .ok()
            .filter(|y| (2010..=current).contains(y))
        else {
            refused += 1;
            continue;
        };
        let count = years.entry(sampled).or_insert(YearCount {
            year: sampled,
            samples: 0,
            nonconforming: 0,
        });
        count.samples += 1;
        count.nonconforming += u32::from(failed);
        if sampled < window_from || cell(brand).is_empty() {
            continue;
        }
        let key = (fold(&cell(brand)), fold(&cell(holder)));
        let entry = brands.entry(key).or_insert_with(|| BrandCount {
            brand: cell(brand),
            holder: cell(holder),
            samples: 0,
            nonconforming: 0,
            last_year: sampled,
        });
        entry.samples += 1;
        entry.nonconforming += u32::from(failed);
        entry.last_year = entry.last_year.max(sampled);
        if failed && sampled >= current - 1 {
            failures.push(Failure {
                year: sampled,
                brand: cell(brand),
                holder: cell(holder),
                grade: cell(grade),
                level: cell(level),
                batch: cell(batch),
                bulletin: cell(bulletin),
                summary: cell(summary),
            });
        }
    }
    if rows < 1_000 || refused * 20 > rows {
        return refuse(format!(
            "PML profile changed: {rows} rows, {refused} refused"
        ));
    }
    failures.sort_by(|a, b| b.year.cmp(&a.year).then_with(|| a.cmp(b)));
    failures.dedup();
    Ok(MotorOils {
        format: OILS_FORMAT,
        generated_on: today.to_string(),
        source_url: source_url.to_string(),
        window_from,
        years: years.into_values().rev().collect(),
        brands: brands.into_values().collect(),
        recent_nonconforming: failures,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn counts_by_brand_ignore_case_of_the_result() {
        let mut text = String::from("AMOSTRA;DETENTOR;CNPJ_DETENTOR;MARCA_COMERCIAL;GRAU_SAE;REGISTRO;NÍVEL_DESEMPENHO;LOTE;DATA_FABRICAÇÃO;RESULTADO_FINAL;RESULTADO_REGISTRO;RESULTADO_QUALIDADE;RESUMO;MUNICÍPIO;UF;BOLETIM;ANO;OBSERVAÇÃO\n");
        for index in 0..1_000 {
            let result = match index {
                0 => "NÃO CONFORME",
                1 => "Não Conforme",
                _ => "Conforme",
            };
            text.push_str(&format!(
                "a;ACME  S.A.;c;OIL X;5W30;1;SN;L{index};d;{result};x;x;motivo;m;PR;1º;2026;\n"
            ));
        }
        let oils = parse_motor_oils(&text, "2026-12-21", "u").unwrap();
        assert_eq!(
            (oils.years[0].samples, oils.years[0].nonconforming),
            (1_000, 2)
        );
        assert_eq!(
            (oils.brands[0].holder.as_str(), oils.brands[0].samples),
            ("ACME S.A.", 1_000)
        );
        assert_eq!(oils.recent_nonconforming.len(), 2);
        assert!(parse_motor_oils("A;B\n1;2\n", "2026-12-21", "u").is_err());
    }
}
