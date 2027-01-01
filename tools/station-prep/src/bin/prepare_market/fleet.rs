//! Reconcile municipal type distributions to the independent UF/BR file.
use super::{
    count,
    geography::{display, fold},
    Error, Failure, Geography, Inputs, Kind, Result, Source,
};
use serde::{Serialize, Serializer};
use serde_json::{json, Value};
use std::collections::{BTreeMap, HashMap};

type Counts = [u64; 21];
type Table = HashMap<String, Counts>;
type History = [Option<u64>; 13];

struct Types<'a> {
    labels: &'a [String; 21],
    values: Counts,
}

impl Serialize for Types<'_> {
    fn serialize<S: Serializer>(&self, serializer: S) -> std::result::Result<S::Ok, S::Error> {
        serializer.collect_map(self.labels.iter().zip(self.values))
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Place<'a> {
    name: String,
    uf: String,
    pub total: u64,
    unassigned: u64,
    types: Types<'a>,
    #[serde(skip_serializing_if = "Option::is_none")]
    annual_types: Option<Types<'a>>,
    history: History,
}

#[derive(Serialize)]
pub struct Fleet<'a> {
    month: &'a str,
    months: &'a [String],
    pub places: BTreeMap<String, Place<'a>>,
    sources: Vec<Value>,
}

const REGIONS: [&str; 5] = ["NORTE", "NORDESTE", "CENTROOESTE", "SUDESTE", "SUL"];
// Up to this count the next official zero can be real.
const VERY_SMALL: u64 = 10;
const STATE: &str = "GRANDESREGIOESEUNIDADESDAFEDERACAO";

struct Layout {
    cells: Vec<String>,
    columns: Vec<usize>,
    types: [usize; 21],
    area: usize,
    city: Option<usize>,
    total: usize,
}

impl Layout {
    fn new(cells: Vec<String>, geo: &Geography, city: bool) -> Result<Self> {
        let mut columns = Vec::new();
        let mut fields = HashMap::new();
        for (index, value) in cells.iter().enumerate().filter(|(_, v)| !v.is_empty()) {
            let mut name = fold(value);
            match name.as_str() {
                "CHASSIPLATAF" => name = "CHASSIPLATAFORMA".into(),
                "TRATORESTEI" => name = "TRATORESTEIRA".into(),
                _ => {}
            }
            if fields.insert(name, index).is_some() {
                return Err(Error::Duplicate);
            }
            columns.push(index);
        }
        if columns.len() != 23 + usize::from(city) {
            return Err(Error::InvalidSchema);
        }
        let get = |key: &str| fields.get(key).copied().ok_or(Error::InvalidSchema);
        let mut types = [0; 21];
        for (i, name) in geo.reference.types.iter().enumerate() {
            types[i] = get(&fold(name))?;
        }
        Ok(Self {
            cells,
            columns,
            types,
            area: get(if city { "UF" } else { STATE })?,
            city: city.then(|| get("MUNICIPIO")).transpose()?,
            total: get("TOTAL")?,
        })
    }

    fn parse(&self, row: &[String], geo: &Geography, results: &mut Table) -> Result<()> {
        if row == self.cells && results.is_empty() {
            return Ok(());
        }
        if row.len() <= *self.columns.last().ok_or(Error::InvalidSchema)?
            || row
                .iter()
                .enumerate()
                .any(|(i, v)| !v.is_empty() && !self.columns.contains(&i))
        {
            return Err(Error::InvalidSchema);
        }
        let key = if let Some(city) = self.city {
            geo.city(&row[self.area], &row[city])?
        } else {
            let name = fold(&row[self.area]);
            if REGIONS.contains(&name.as_str()) {
                return Ok(());
            }
            if name == "BRASIL" {
                "BR"
            } else {
                geo.state(&name)?
            }
        };
        let mut types = [0; 21];
        for (value, index) in types.iter_mut().zip(self.types) {
            *value = count(&row[index])?;
        }
        if types.iter().sum::<u64>() != count(&row[self.total])? {
            return Err(Error::Mismatch);
        }
        if results.insert(key.to_owned(), types).is_some() {
            return Err(Error::Duplicate);
        }
        Ok(())
    }
}

// Every word between the subject and the month names the table. A second
// month or a partial scope there says that the counts are of something else.
fn title(text: &str, month: &str, geo: &Geography, city: bool) -> Result<()> {
    let period = geo.period(month);
    let (period, scope) = if city {
        (period, ",SEGUNDOOSMUNICIPIOSDAFEDERACAO")
    } else {
        (&period[..3], ",SEGUNDOASGRANDESREGIOESEUNIDADESDAFEDERACAO")
    };
    let mut text = fold(text);
    text.retain(|c| !matches!(c, '\u{2010}'..='\u{2015}' | '\u{2212}'));
    let words = text
        .strip_prefix("FROTADEVEICULOS,PORTIPOECOMPLACA")
        .and_then(|rest| rest.strip_suffix(&format!("{period}/{}", &month[..4])))
        .ok_or(Error::InvalidSchema)?;
    if words != scope {
        return Err(Error::UnexpectedTitle);
    }
    Ok(())
}

fn table(source: &Source, geo: &Geography) -> Result<(Table, Option<u64>)> {
    let city = source.kind == Kind::City;
    let mut results = Table::new();
    let mut total = None;
    let mut layout = None;
    let mut first = true;
    let mut done = false;
    source.worksheet(|cells| {
        if done {
            return Ok(());
        }
        if first {
            first = false;
            title(&cells.join(" "), &source.month, geo, city)?;
        } else if city && total.is_none() {
            let mut values = cells.iter().filter(|v| !v.is_empty());
            total = Some(count(values.next().ok_or(Error::InvalidSchema)?)?);
            if values.next().is_some() {
                return Err(Error::InvalidSchema);
            }
        } else if layout.is_none() {
            layout = Some(Layout::new(cells, geo, city)?);
        } else if !city
            && cells
                .iter()
                .any(|s| s.starts_with("Tabela 2 - Percentagem"))
        {
            done = true;
        } else if let Some(layout) = &layout {
            layout.parse(&cells, geo, &mut results)?;
        }
        Ok(())
    })?;
    if results.is_empty() {
        return Err(Error::InvalidSchema);
    }
    Ok((results, total))
}

fn reconcile(
    cities: &mut Table,
    states: Table,
    geo: &Geography,
    total: Option<u64>,
) -> Result<u64> {
    if states.len() != geo.reference.states.len() + 1 || !states.contains_key("BR") {
        return Err(Error::InvalidLocation);
    }
    let mut sums: Table = states.keys().map(|code| (code.clone(), [0; 21])).collect();
    for (code, counts) in cities.iter() {
        let state = match code.as_str() {
            "unknown-SP" => "SP",
            _ => &geo.cities.get(code).ok_or(Error::InvalidLocation)?.u,
        };
        for key in [state, "BR"] {
            let sum = sums.get_mut(key).ok_or(Error::InvalidLocation)?;
            for (s, v) in sum.iter_mut().zip(counts) {
                *s += v;
            }
        }
    }
    if sums != states || Some(states["BR"].iter().sum::<u64>()) != total {
        return Err(Error::Mismatch);
    }
    let residual = cities.remove("unknown-SP").unwrap_or_default().iter().sum();
    cities.extend(states);
    Ok(residual)
}

// What no single file shows. A monthly and an annual variation need the same
// municipalities on both sides, and the IBGE table has no creation dates, so a
// new code has no exception. A month is not a copy of an earlier one, and a
// municipality does not lose every vehicle in one month.
fn comparable(
    history: &HashMap<String, History>,
    geo: &Geography,
) -> std::result::Result<(), (usize, Error)> {
    let cities: Vec<_> = history
        .iter()
        .filter(|(code, _)| geo.cities.contains_key(*code))
        .map(|(_, months)| months)
        .collect();
    for base in [0, 11] {
        if cities.iter().all(|months| months[base].is_none()) {
            continue;
        }
        for (absent, present) in [(base, 12), (12, base)] {
            if cities
                .iter()
                .any(|months| months[absent].is_none() && months[present].is_some())
            {
                return Err((absent, Error::MissingPlace));
            }
        }
    }
    for month in 1..13 {
        for earlier in 0..month {
            let mut pairs = cities
                .iter()
                .filter_map(|months| months[earlier].zip(months[month]))
                .peekable();
            if pairs.peek().is_some() && pairs.all(|(before, now)| before == now) {
                return Err((month, Error::RepeatedMonth));
            }
        }
        // The zero is beside the last count before it, also across a gap.
        if cities.iter().any(|months| {
            let before = months[..month].iter().rev().flatten().next();
            months[month] == Some(0) && before.is_some_and(|&n| n > VERY_SMALL)
        }) {
            return Err((month, Error::SuddenZero));
        }
    }
    Ok(())
}

pub fn prepare<'a>(
    inputs: &'a Inputs,
    geo: &'a Geography,
) -> std::result::Result<Fleet<'a>, Failure> {
    let mut sources = Vec::new();
    let mut history: HashMap<String, History> = HashMap::new();
    let mut annual = Table::new();
    let mut current = Table::new();
    let mut unassigned = 0;
    for (index, month) in inputs.months.iter().enumerate() {
        // Historical gaps are represented as null. The coordinator requires
        // both workbooks for every month on the scheduled path.
        let Ok(city) = inputs.get(month, Kind::City) else {
            continue;
        };
        let state = inputs.get(month, Kind::State)?;
        let (mut cities, total) = table(city, geo).map_err(|e| city.failure(e))?;
        let (states, _) = table(state, geo).map_err(|e| state.failure(e))?;
        let rows = [(city, cities.len()), (state, states.len())];
        unassigned = reconcile(&mut cities, states, geo, total).map_err(|e| state.failure(e))?;
        for (source, n) in rows {
            let mut item = source.metadata(n, total.ok_or(Error::InvalidSchema)?);
            item["unassigned"] = json!(unassigned);
            sources.push(item);
        }
        for (code, counts) in &cities {
            history.entry(code.clone()).or_default()[index] = Some(counts.iter().sum());
        }
        if index == 0 {
            annual = cities;
        } else if index == 12 {
            current = cities;
        }
    }
    if let Err((index, error)) = comparable(&history, geo) {
        return Err(inputs
            .get(&inputs.months[index], Kind::City)?
            .failure(error));
    }
    let mut places = BTreeMap::new();
    for (code, counts) in current {
        let (name, uf) = if code == "BR" {
            ("Brasil".to_owned(), code.clone())
        } else if let Some(name) = geo.reference.states.get(&code) {
            (name.clone(), code.clone())
        } else {
            let city = geo.cities.get(&code).ok_or(Error::InvalidLocation)?;
            (display(&city.n), city.u.clone())
        };
        let types = |values| Types {
            labels: &geo.reference.types,
            values,
        };
        let place = Place {
            name,
            uf,
            total: counts.iter().sum(),
            unassigned: if matches!(code.as_str(), "BR" | "SP") {
                unassigned
            } else {
                0
            },
            types: types(counts),
            annual_types: annual.remove(&code).map(types),
            history: history.remove(&code).ok_or(Error::Mismatch)?,
        };
        places.insert(code, place);
    }
    Ok(Fleet {
        month: &inputs.month,
        months: &inputs.months,
        places,
        sources,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn detects_changed_headers_amounts_and_repeated_areas() {
        let geo = Geography::new().unwrap();
        let mut cells = vec!["TOTAL".to_owned(), "UF".to_owned(), "MUNICÍPIO".to_owned()];
        cells.extend(geo.reference.types.iter().rev().cloned());
        let layout = Layout::new(cells.clone(), &geo, true).unwrap();
        cells[4] = "New category".into();
        assert!(Layout::new(cells, &geo, true).is_err());
        let mut results = Table::new();
        layout.parse(&layout.cells, &geo, &mut results).unwrap();
        let mut row = vec!["1".to_owned(); 24];
        row[1] = "MT".into();
        row[2] = "Sorriso".into();
        assert_eq!(layout.parse(&row, &geo, &mut results), Err(Error::Mismatch));
        row[0] = "21".into();
        layout.parse(&row, &geo, &mut results).unwrap();
        assert_eq!(
            layout.parse(&row, &geo, &mut results),
            Err(Error::Duplicate)
        );
        row.pop();
        assert_eq!(
            layout.parse(&row, &geo, &mut results),
            Err(Error::InvalidSchema)
        );
    }

    #[test]
    fn requires_all_ufs_and_matches_individual_type_distributions() {
        let geo = Geography::new().unwrap();
        let mut cities = Table::from([("5107925".into(), [2; 21]), ("unknown-SP".into(), [1; 21])]);
        let mut states = Table::from([
            ("MT".into(), [2; 21]),
            ("SP".into(), [1; 21]),
            ("BR".into(), [3; 21]),
        ]);
        assert_eq!(
            reconcile(&mut cities, states.clone(), &geo, Some(63)),
            Err(Error::InvalidLocation)
        );
        for uf in geo.reference.states.keys() {
            states.entry(uf.clone()).or_default();
        }
        assert_eq!(
            reconcile(&mut cities, states.clone(), &geo, Some(62)),
            Err(Error::Mismatch)
        );
        let mut bad = states.clone();
        bad.get_mut("MT").unwrap()[0] += 1;
        bad.get_mut("MT").unwrap()[1] -= 1;
        assert_eq!(
            reconcile(&mut cities, bad, &geo, Some(63)),
            Err(Error::Mismatch)
        );
        assert_eq!(reconcile(&mut cities, states, &geo, Some(63)).unwrap(), 21);
        assert!(!cities.contains_key("unknown-SP"));
    }

    #[test]
    fn the_whole_title_names_one_month_and_one_complete_table() {
        let geo = Geography::new().unwrap();
        let city = "Frota de veículos, por tipo e com placa, segundo os Municípios da Federação - ";
        let state = "Frota de veículos, por tipo e com placa, segundo as Grandes Regiões e Unidades da Federação - ";
        let check =
            |text: &str, end: &str, city| title(&format!("{text}{end}"), "2026-03", &geo, city);
        assert_eq!(check(city, "MARÇO/2026", true), Ok(()));
        assert_eq!(check(state, "MAR/2026", false), Ok(()));
        // Spaces, capitals and the kind of dash do not change a title.
        assert_eq!(check(state, "mar / 2026", false), Ok(()));
        for dash in ["", "–", "—", "\u{2011}", "\u{2212}"] {
            let text = city.replace('-', dash);
            assert_eq!(check(&text, "MARÇO/2026", true), Ok(()), "{dash}");
        }
        for (text, end, is_city) in [
            (city, "FEVEREIRO/2026", true),
            (city, "MARÇO/2025", true),
            (city, "MAR/2026", true),
            (state, "MARÇO/2026", false),
            ("Frota de tratores - ", "MARÇO/2026", true),
        ] {
            assert_eq!(
                check(text, end, is_city),
                Err(Error::InvalidSchema),
                "{end}"
            );
        }
        let partial = city.replace("Municípios", "Municípios (parcial)");
        let before = city.replace("segundo", "dados parciais, segundo");
        for (text, end, is_city) in [
            (city, "FEVEREIRO/2026 e MARÇO/2026", true),
            (state, "FEV/2026 a MAR/2026", false),
            (partial.as_str(), "MARÇO/2026", true),
            (before.as_str(), "MARÇO/2026", true),
            // The table of the other workbook.
            (state, "MARÇO/2026", true),
            (city, "MAR/2026", false),
        ] {
            assert_eq!(
                check(text, end, is_city),
                Err(Error::UnexpectedTitle),
                "{end}"
            );
        }
    }

    fn series(rows: [(&str, History); 2]) -> HashMap<String, History> {
        let mut history = HashMap::from(rows.map(|(code, months)| (code.to_owned(), months)));
        // UFs and Brazil have a count in every observed month.
        history.insert("BR".into(), [Some(9000); 13]);
        history
    }

    #[test]
    fn a_variation_needs_the_same_municipalities_on_both_sides() {
        let geo = Geography::new().unwrap();
        let full: History = std::array::from_fn(|i| Some(100 + i as u64));
        let other = full.map(|n| n.map(|n| 2 * n));
        let without = |absent: &[usize]| {
            let mut months = other;
            for &month in absent {
                months[month] = None;
            }
            comparable(&series([("5107925", full), ("5107909", months)]), &geo)
        };
        assert_eq!(without(&[]), Ok(()));
        for month in [0, 11, 12] {
            assert_eq!(without(&[month]), Err((month, Error::MissingPlace)));
        }
        // No variation uses the months between them.
        assert_eq!(without(&[1, 5, 10]), Ok(()));
        // A month without files has no variation either.
        let mut gap = full;
        gap[0] = None;
        gap[11] = None;
        let twice = gap.map(|n| n.map(|n| 2 * n));
        assert_eq!(
            comparable(&series([("5107925", gap), ("5107909", twice)]), &geo),
            Ok(())
        );
    }

    #[test]
    fn a_month_that_repeats_every_municipality_is_refused() {
        let geo = Geography::new().unwrap();
        let full: History = std::array::from_fn(|i| Some(100 + i as u64));
        let other = full.map(|n| n.map(|n| 2 * n));
        for month in 1..13 {
            let (mut a, mut b) = (full, other);
            a[month] = a[month - 1];
            // One municipality without a change is usual.
            let usual = series([("5107925", a), ("5107909", b)]);
            assert_eq!(comparable(&usual, &geo), Ok(()));
            b[month] = b[month - 1];
            let repeated = series([("5107925", a), ("5107909", b)]);
            assert_eq!(
                comparable(&repeated, &geo),
                Err((month, Error::RepeatedMonth))
            );
        }
        // Any earlier month of the window counts, with or without a gap.
        for (gap, month, earlier) in [(5, 6, 4), (3, 6, 4), (5, 12, 0)] {
            let (mut a, mut b) = (full, other);
            for months in [&mut a, &mut b] {
                months[gap] = None;
                months[month] = months[earlier];
            }
            assert_eq!(
                comparable(&series([("5107925", a), ("5107909", b)]), &geo),
                Err((month, Error::RepeatedMonth))
            );
        }
    }

    #[test]
    fn a_zero_is_real_only_in_a_very_small_place_or_after_a_zero() {
        let geo = Geography::new().unwrap();
        let full: History = std::array::from_fn(|i| Some(100 + i as u64));
        let place = |before: u64, now: u64, month: usize| {
            let mut months: History = [Some(before); 13];
            months[month] = Some(now);
            comparable(&series([("5107925", full), ("5107909", months)]), &geo)
        };
        for month in 1..13 {
            assert_eq!(place(10, 0, month), Ok(()));
            assert_eq!(place(11, 0, month), Err((month, Error::SuddenZero)));
            // A fall that leaves one vehicle is not a zero.
            assert_eq!(place(5000, 1, month), Ok(()));
        }
        // A place without vehicles in the whole window.
        assert_eq!(place(0, 0, 12), Ok(()));
        // Neither a month without the place nor an older zero excuses it.
        let mut months: History = [Some(50); 13];
        months[0] = Some(0);
        months[5] = None;
        months[6] = Some(0);
        assert_eq!(
            comparable(&series([("5107925", full), ("5107909", months)]), &geo),
            Err((6, Error::SuddenZero))
        );
    }
}
