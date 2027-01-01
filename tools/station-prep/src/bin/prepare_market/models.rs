//! A municipality is the unit of duplicate detection, never the whole
//! archive. UF and BR totals are accumulated before selecting the top ten.
use super::{
    archive::Member, count, fleet::Fleet, geography::fold, Error, Failure, Geography, Inputs, Kind,
    Result, Source,
};
use serde::Serialize;
use serde_json::{json, Value};
use std::{
    collections::{BTreeMap, HashMap, HashSet},
    io::{BufRead, BufReader, Read},
    sync::LazyLock,
};
use unicode_normalization::UnicodeNormalization;

const RESIDUAL: [&str; 3] = ["Sem Informação", "Não Identificado", "Não se Aplica"];
// A description is missing in any case, with or without accents.
static MISSING: LazyLock<[String; 3]> = LazyLock::new(|| RESIDUAL.map(fold));
const HEADER: [&str; 5] = [
    "UF",
    "Município",
    "Marca Modelo",
    "Ano Fabricação Veículo CRV",
    "Qtd. Veículos",
];
const CONTROL: [&str; 4] = ["UF", "Município", "Combustível Veículo", "Qtd. Veículos"];
const MAX_LINE: u64 = 1024;

// Label identifiers are dense. Indexing quantities avoids allocating and
// hashing a second key for each year of a description. Reset only touched
// entries when reusing the municipal buffer.
#[derive(Default)]
struct Totals {
    amounts: Vec<u64>,
    active: Vec<usize>,
    total: u64,
}

impl Totals {
    fn add(&mut self, id: usize, amount: u64) {
        if amount == 0 {
            return;
        }
        if id >= self.amounts.len() {
            self.amounts.resize(id + 1, 0);
        }
        if self.amounts[id] == 0 {
            self.active.push(id);
        }
        self.amounts[id] += amount;
        self.total += amount;
    }

    fn include(&mut self, other: &Self) {
        for &id in &other.active {
            self.add(id, other.amounts[id]);
        }
    }

    fn clear(&mut self) {
        for id in self.active.drain(..) {
            self.amounts[id] = 0;
        }
        self.total = 0;
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Ranking {
    total: u64,
    brands: Vec<(String, u64)>,
    models: Vec<(String, u64)>,
    unknown_brands: u64,
    unknown_models: u64,
}

#[derive(Serialize)]
pub struct Models {
    month: String,
    places: BTreeMap<String, Ranking>,
    source: Value,
}

pub fn quantity(value: &str) -> Result<u64> {
    let value = value.trim_start_matches(' ');
    let integer = if let Some((whole, frac)) = value.split_once('.') {
        if frac.is_empty() || !frac.bytes().all(|b| b == b'0') {
            return Err(Error::InvalidCount);
        }
        whole
    } else {
        value
    };
    count(integer)
}

fn year(raw: &str) -> Result<u16> {
    if raw.len() == 4 && raw.as_bytes().iter().all(u8::is_ascii_digit) {
        return raw.parse().map_err(|_| Error::InvalidSchema);
    }
    RESIDUAL
        .iter()
        .position(|&v| v == raw)
        .map(|v| 10000 + v as u16)
        .ok_or(Error::InvalidSchema)
}

fn location<'a>(geo: &'a Geography, state: &str, city: &str) -> Result<&'a str> {
    if state == city {
        if let Some(&name) = RESIDUAL.iter().find(|&&s| s == state) {
            return Ok(name);
        }
    }
    let code = geo.city(state, city)?;
    if !geo.cities.contains_key(code) {
        return Err(Error::InvalidLocation);
    }
    Ok(code)
}

#[derive(Default)]
struct Labels {
    ids: HashMap<String, usize>,
    names: Vec<(Option<String>, Option<String>)>,
}

impl Labels {
    fn id(&mut self, raw: &str, geo: &Geography) -> Result<usize> {
        if let Some(&id) = self.ids.get(raw) {
            return Ok(id);
        }
        let id = self.names.len();
        // Two spellings that differ only by normal form are one description.
        let name: String = raw.trim().nfc().collect();
        if id >= 100_000
            || name.is_empty()
            || name.chars().count() > 100
            || name
                .chars()
                .any(|c| c.is_control() || (c != ' ' && c.is_whitespace()))
        {
            return Err(Error::InvalidSchema);
        }
        let aliases = &geo.reference.brands;
        let label = name.to_uppercase();
        let pair = if MISSING.contains(&fold(&name)) {
            (None, None)
        } else if let Some((prefix, suffix)) = label.split_once('/') {
            let code = match prefix {
                "I" | "IMP" => suffix.split(' ').next().unwrap_or_default(),
                "JTA" if suffix.starts_with("SUZUKI ") => "SUZUKI",
                _ => prefix,
            };
            let brand = aliases.get(code).cloned();
            (Some(label), brand)
        } else if let Some(brand) = aliases.get(&label) {
            (None, Some(brand.clone()))
        } else {
            (Some(label), None)
        };
        self.ids.insert(raw.to_owned(), id);
        self.names.push(pair);
        Ok(id)
    }

    fn rank(&self, counts: &Totals) -> Ranking {
        let mut brands = HashMap::new();
        let mut models = HashMap::with_capacity(counts.active.len());
        let mut unknown_brands = 0;
        let mut unknown_models = 0;
        for &id in &counts.active {
            let amount = counts.amounts[id];
            let (model, brand) = &self.names[id];
            if let Some(name) = model {
                *models.entry(name.as_str()).or_default() += amount;
            } else {
                unknown_models += amount;
            }
            if let Some(name) = brand {
                *brands.entry(name.as_str()).or_default() += amount;
            } else {
                unknown_brands += amount;
            }
        }
        Ranking {
            total: counts.total,
            brands: top(brands),
            models: top(models),
            unknown_brands,
            unknown_models,
        }
    }
}

fn top(values: HashMap<&str, u64>) -> Vec<(String, u64)> {
    let mut ordered: Vec<_> = values.into_iter().filter(|(_, n)| *n > 0).collect();
    let order = |a: &(&str, u64), b: &(&str, u64)| b.1.cmp(&a.1).then_with(|| a.0.cmp(b.0));
    if ordered.len() > 10 {
        ordered.select_nth_unstable_by(10, order);
        ordered.truncate(10);
    }
    ordered.sort_unstable_by(order);
    ordered
        .into_iter()
        .map(|(label, n)| (label.to_owned(), n))
        .collect()
}

#[derive(Default)]
struct Group {
    state: String,
    city: String,
    seen: Vec<u32>,
    totals: Totals,
}

#[derive(Default)]
struct Aggregate {
    places: BTreeMap<String, Ranking>,
    residuals: BTreeMap<String, u64>,
    states: HashMap<String, Totals>,
    labels: Labels,
    rows: usize,
    total: u64,
}

impl Aggregate {
    fn finish(&mut self, group: &mut Group, geo: &Geography) -> Result<()> {
        if group.seen.is_empty() {
            return Ok(());
        }
        group.seen.sort_unstable();
        if group.seen.windows(2).any(|pair| pair[0] == pair[1]) {
            return Err(Error::Duplicate);
        }
        let key = location(geo, &group.state, &group.city)?;
        if let Some(city) = geo.cities.get(key) {
            if self
                .places
                .insert(key.to_owned(), self.labels.rank(&group.totals))
                .is_some()
            {
                return Err(Error::Duplicate);
            }
            let state = self.states.entry(city.u.clone()).or_default();
            state.include(&group.totals);
        } else {
            let total = group.totals.total;
            if self.residuals.insert(key.to_owned(), total).is_some() {
                return Err(Error::Duplicate);
            }
        }
        group.totals.clear();
        group.seen.clear();
        Ok(())
    }

    fn add(&mut self, geo: &Geography, group: &mut Group, fields: [&str; 5]) -> Result<()> {
        let [state, city, model, manufactured, amount] = fields;
        if state != group.state || city != group.city {
            self.finish(group, geo)?;
            state.clone_into(&mut group.state);
            city.clone_into(&mut group.city);
        }
        if group.seen.len() >= 500_000 {
            return Err(Error::InvalidSchema);
        }
        let id = self.labels.id(model, geo)?;
        // At most 100,000 raw labels, with 14 bits for the year
        // (0000–9999 and three residual codes). One u32 per source row.
        group
            .seen
            .push(((id as u32) << 14) | u32::from(year(manufactured)?));
        // Every subtotal is bounded by this monotone checked sum.
        let amount = quantity(amount)?;
        self.total = self.total.checked_add(amount).ok_or(Error::InvalidCount)?;
        group.totals.add(id, amount);
        self.rows += 1;
        Ok(())
    }

    fn finalize(&mut self) -> Result<()> {
        if self.states.is_empty() {
            return Err(Error::InvalidLocation);
        }
        let mut national = Totals::default();
        for (state, totals) in self.states.drain() {
            self.places.insert(state, self.labels.rank(&totals));
            national.include(&totals);
        }
        self.places.insert("BR".into(), self.labels.rank(&national));
        Ok(())
    }
}

fn columns<const N: usize>(values: &[&str], expected: [&str; N]) -> Result<[usize; N]> {
    if values.len() != N {
        return Err(Error::InvalidSchema);
    }
    let mut indices = [0; N];
    for (i, field) in expected.iter().enumerate() {
        indices[i] = values
            .iter()
            .position(|v| v == field)
            .ok_or(Error::InvalidSchema)?;
    }
    Ok(indices)
}

// The csv crate accepts partially quoted fields. Validate the quote
// boundaries before handing it the escaped record for decoding.
fn validate_quotes(line: &str, delimiter: char) -> Result<()> {
    let mut chars = line.chars().peekable();
    let mut start = true;
    let mut quoted = false;
    while let Some(ch) = chars.next() {
        if matches!(ch, '\r' | '\n') {
            return Err(Error::InvalidSchema);
        }
        if ch == '"' && quoted {
            if chars.next_if_eq(&'"').is_none() {
                if chars.peek().is_some_and(|&c| c != delimiter) {
                    return Err(Error::InvalidSchema);
                }
                quoted = false;
            }
        } else if ch == '"' {
            if !start {
                return Err(Error::InvalidSchema);
            }
            quoted = true;
        }
        start = ch == delimiter && !quoted;
    }
    if quoted {
        return Err(Error::InvalidSchema);
    }
    Ok(())
}

// A physical line is a complete RENAVAM record. The grammar excludes
// embedded newlines, even in quoted descriptions. Bound allocations before
// invoking the CSV reader on the rare escaped record.
fn fields<'a>(
    line: &'a str,
    delimiter: char,
    escaped: &'a mut csv::StringRecord,
) -> Result<[&'a str; 5]> {
    if line.contains('"') {
        validate_quotes(line, delimiter)?;
        let mut reader = csv::ReaderBuilder::new()
            .has_headers(false)
            .delimiter(delimiter as u8)
            .from_reader(line.as_bytes());
        if !reader
            .read_record(escaped)
            .map_err(|_| Error::InvalidSchema)?
            || escaped.len() != 5
        {
            return Err(Error::InvalidSchema);
        }
        return Ok(std::array::from_fn(|i| &escaped[i]));
    }
    let mut parts = line.split(delimiter);
    let mut values = [""; 5];
    for value in &mut values {
        *value = parts.next().ok_or(Error::InvalidSchema)?;
    }
    if parts.next().is_some() {
        return Err(Error::InvalidSchema);
    }
    Ok(values)
}

fn stream(reader: impl Read, geo: &Geography) -> Result<Aggregate> {
    let mut input = BufReader::with_capacity(128 << 10, reader);
    let mut line = String::with_capacity(MAX_LINE as usize);
    let mut escaped = csv::StringRecord::new();
    let mut aggregate = Aggregate::default();
    let mut group = Group::default();
    let mut header: Option<(char, [usize; 5])> = None;
    loop {
        line.clear();
        let n = (&mut input)
            .take(MAX_LINE + 1)
            .read_line(&mut line)
            .map_err(|_| Error::InvalidArchive)?;
        if n == 0 {
            break;
        }
        if n > MAX_LINE as usize {
            return Err(Error::InvalidSchema);
        }
        let text = line.trim_end_matches(['\n', '\r']);
        if let Some((delimiter, order)) = header {
            let values = fields(text, delimiter, &mut escaped)?;
            aggregate.add(geo, &mut group, order.map(|i| values[i]))?;
        } else {
            let text = text.strip_prefix('\u{feff}').unwrap_or(text);
            let delimiter = text
                .chars()
                .find(|&c| matches!(c, ';' | ',' | '\t' | '|'))
                .ok_or(Error::InvalidSchema)?;
            header = Some((
                delimiter,
                columns(&text.split(delimiter).collect::<Vec<_>>(), HEADER)?,
            ));
        }
    }
    aggregate.finish(&mut group, geo)?;
    aggregate.finalize()?;
    Ok(aggregate)
}

#[derive(Default)]
struct Control<'a> {
    columns: Option<[usize; 4]>,
    seen: HashSet<(&'a str, String)>,
    totals: HashMap<&'a str, u64>,
    closed: bool,
}

impl<'a> Control<'a> {
    fn observe(&mut self, geo: &'a Geography, row: &[String]) -> Result<()> {
        if row.len() != CONTROL.len() || self.closed {
            return Err(Error::InvalidSchema);
        }
        if let Some([state, city, category, amount]) = self.columns {
            // The table of August 2026 ends with its sum, without a label.
            if [state, city, category].iter().all(|&i| row[i].is_empty()) {
                self.closed = true;
                if count(&row[amount])? != self.totals.values().sum::<u64>() {
                    return Err(Error::Mismatch);
                }
                return Ok(());
            }
            let key = location(geo, &row[state], &row[city])?;
            if row[category].is_empty() {
                return Err(Error::InvalidSchema);
            }
            if !self.seen.insert((key, row[category].clone())) {
                return Err(Error::Duplicate);
            }
            *self.totals.entry(key).or_default() += count(&row[amount])?;
        } else {
            self.columns = Some(columns(
                &row.iter().map(String::as_str).collect::<Vec<_>>(),
                CONTROL,
            )?);
        }
        Ok(())
    }

    fn verify(self, data: &Aggregate) -> Result<usize> {
        let mut expected: HashMap<&str, u64> = data
            .places
            .iter()
            .filter(|(key, _)| key.len() == 7)
            .map(|(key, rank)| (key.as_str(), rank.total))
            .collect();
        expected.extend(data.residuals.iter().map(|(k, v)| (k.as_str(), *v)));
        if self.totals != expected {
            return Err(Error::Mismatch);
        }
        Ok(self.seen.len())
    }
}

fn control(source: &Source, geo: &Geography, data: &Aggregate) -> Result<usize> {
    let mut check = Control::default();
    source.worksheet(|row| check.observe(geo, &row))?;
    check.verify(data)
}

fn parse(source: &Source, geo: &Geography) -> Result<Aggregate> {
    let expected = format!(
        "i_frota_por_uf_municipio_marca_e_modelo_ano_{}_{}.txt",
        geo.period(&source.month).to_ascii_lowercase(),
        &source.month[..4]
    );
    let id = source.id.as_deref().ok_or(Error::InvalidInput)?;
    if !source.url.ends_with(&format!(
        "/{id}/download/{}",
        expected.replace(".txt", ".zip")
    )) {
        return Err(Error::InvalidInput);
    }
    let member = Member::open(source.verified(256 << 20)?, &expected)?;
    stream(member, geo)
}

pub fn prepare(
    inputs: &Inputs,
    geo: &Geography,
    fleet: &Fleet,
) -> std::result::Result<Models, Failure> {
    let source = inputs.get(&inputs.month, Kind::Models)?;
    let fuel = inputs.get(&inputs.month, Kind::ModelsControl)?;
    let mut data = parse(source, geo).map_err(|e| source.failure(e))?;
    if data.places.keys().ne(fleet.places.keys()) {
        return Err(source.failure(Error::InvalidLocation));
    }
    let differing = data
        .places
        .iter()
        .filter(|(key, value)| fleet.places[*key].total != value.total)
        .count();
    let assigned = data.places["BR"].total;
    let unassigned: u64 = data.residuals.values().sum();
    let total = assigned + unassigned;
    if total != data.total {
        return Err(source.failure(Error::Mismatch));
    }
    // Release the distinct-label dictionary before reading the fuel workbook.
    data.labels = Labels::default();
    let rows = control(fuel, geo, &data).map_err(|e| fuel.failure(e))?;
    let mut info = source.metadata(data.rows, total);
    info["schema"] = json!(1);
    info["rules"] = json!(geo.reference.rules);
    info["assigned"] = json!(assigned);
    info["unassigned"] = json!(unassigned);
    info["unassignedByLabel"] = json!(data.residuals);
    info["differingPlaces"] = json!(differing);
    info["crosscheck"] = fuel.metadata(rows, total);
    Ok(Models {
        month: inputs.month.clone(),
        places: data.places,
        source: info,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample(geo: &Geography, body: &str) -> Result<Aggregate> {
        let data = format!("{}\n{body}\n", HEADER.join(";"));
        stream(data.as_bytes(), geo)
    }

    #[test]
    fn sums_years_and_separates_geographic_residuals() {
        let geo = Geography::new().unwrap();
        let data = sample(
            &geo,
            concat!(
                "MT;SORRISO;VW/GOL 1.0;2010; 7.0\n",
                "MT;SORRISO;VW/GOL 1.0;2011; 1.0\n",
                "MT;SORRISO;VW/GOL 1.0 GIV;2011; 5.0\n",
                "MT;SORRISO;IMP/VW GOLF GL;1995; 2.0\n",
                "MT;SORRISO;HARLEY DAVIDSON/FXCWC;2009; 5.0\n",
                "MT;SORRISO;SR/RANDON SR CA;Sem Informação; 2.0\n",
                "MT;SORRISO;Sem Informação;Sem Informação; 3.0\n",
                "MT;SORRISO;FORD WITHOUT DELIMITER;2013; 7.0\n",
                "Sem Informação;Sem Informação;VW/GOL 1.0;2010; 2.0"
            ),
        )
        .unwrap();
        assert_eq!(data.rows, 9);
        assert_eq!(data.residuals["Sem Informação"], 2);
        for code in ["BR", "MT", "5107925"] {
            let rank = &data.places[code];
            assert_eq!(rank.total, 32);
            assert_eq!(
                rank.brands,
                [("Volkswagen".into(), 15), ("Harley-Davidson".into(), 5)]
            );
            assert_eq!((rank.unknown_brands, rank.unknown_models), (12, 3));
            assert_eq!(rank.models[0], ("VW/GOL 1.0".into(), 8));
            assert_eq!(rank.models[2], ("HARLEY DAVIDSON/FXCWC".into(), 5));
            assert_eq!(rank.models[3], ("VW/GOL 1.0 GIV".into(), 5));
        }
    }

    #[test]
    fn aggregates_before_truncation() {
        let geo = Geography::new().unwrap();
        let mut rows = Vec::new();
        for city in ["SORRISO", "SINOP"] {
            for i in 0..10 {
                rows.push(format!("MT;{city};VW/{city}{i};2009;5"));
            }
            rows.push(format!("MT;{city};VW/COMMON;2010;4"));
        }
        let data = sample(&geo, &rows.join("\n")).unwrap();
        assert_eq!(data.places["5107925"].models.len(), 10);
        for code in ["BR", "MT"] {
            assert_eq!(data.places[code].models[0], ("VW/COMMON".into(), 8));
        }
    }

    #[test]
    fn a_missing_description_is_read_in_any_case_accent_or_normal_form() {
        let geo = Geography::new().unwrap();
        let spellings = [
            "Sem Informação",
            "SEM INFORMAÇÃO",
            "sem informacao",
            "Sem Informac\u{327}a\u{303}o",
            "NÃO IDENTIFICADO",
            "Nao Identificado",
            "Na\u{303}o se aplica",
            "NÃO SE APLICA",
        ];
        let mut rows = vec!["MT;SORRISO;VW/GOL;2000;5".to_owned()];
        rows.extend(spellings.map(|label| format!("MT;SORRISO;{label};2000;2")));
        // A description that only begins like one of them is a model.
        rows.push("MT;SORRISO;SEM INFORMACAO 2;2000;1".into());
        let data = sample(&geo, &rows.join("\n")).unwrap();
        for code in ["BR", "MT", "5107925"] {
            let rank = &data.places[code];
            assert_eq!((rank.total, rank.unknown_models), (22, 16));
            assert_eq!(rank.unknown_brands, 17);
            assert_eq!(
                rank.models,
                [("VW/GOL".into(), 5), ("SEM INFORMACAO 2".into(), 1)]
            );
        }
    }

    #[test]
    fn adds_descriptions_that_differ_only_by_normal_form() {
        let geo = Geography::new().unwrap();
        let data = sample(
            &geo,
            concat!(
                "MT;SORRISO;VW/GÔL;2000;2\n",
                "MT;SORRISO;VW/GO\u{302}L;2000;3\n",
                "MT;SORRISO;VW/GOL;2000;4\n",
                "MT;SINOP;VW/go\u{302}l;2001;7"
            ),
        )
        .unwrap();
        assert_eq!(
            data.places["5107925"].models,
            [("VW/GÔL".into(), 5), ("VW/GOL".into(), 4)]
        );
        for code in ["BR", "MT"] {
            assert_eq!(
                data.places[code].models,
                [("VW/GÔL".into(), 12), ("VW/GOL".into(), 4)]
            );
            assert_eq!(data.places[code].brands, [("Volkswagen".into(), 16)]);
        }
        // The limit of a description counts its letters in that form too.
        let long = |n| sample(&geo, &format!("MT;SORRISO;{};2000;1", "A\u{303}".repeat(n)));
        assert!(long(100).is_ok());
        assert!(long(101).is_err());
    }

    #[test]
    fn reordered_header_quoted_model_and_bom() {
        let geo = Geography::new().unwrap();
        let input="\u{feff}Município,Marca Modelo,UF,Qtd. Veículos,Ano Fabricação Veículo CRV\r\nSORRISO,\"VW/GOL,\"\"A\"\"\",MT,2.0,2001\r\n";
        let data = stream(input.as_bytes(), &geo).unwrap();
        assert_eq!(data.places["BR"].models, [("VW/GOL,\"A\"".into(), 2)]);
    }

    #[test]
    fn checks_each_fuel_dimension_and_residual_independently() {
        let geo = Geography::new().unwrap();
        let data = sample(
            &geo,
            "MT;SORRISO;VW/GOL;2000;3\nSem Informação;Sem Informação;FORD/KA;1998;9",
        )
        .unwrap();
        let check = |totals: &[([&str; 3], &str)]| {
            let mut control = Control::default();
            control.observe(&geo, &CONTROL.map(String::from))?;
            for &([state, city, category], n) in totals {
                control.observe(&geo, &[state, city, category, n].map(String::from))?;
            }
            control.verify(&data)
        };
        let a = ["MT", "SORRISO", "A"];
        let b = ["MT", "SORRISO", "B"];
        let c = ["Sem Informação", "Sem Informação", "C"];
        assert_eq!(check(&[(a, "2"), (b, "1"), (c, "9")]), Ok(3));
        assert_eq!(
            check(&[(a, "3"), (c, "9"), (c, "0")]),
            Err(Error::Duplicate)
        );
        assert_eq!(check(&[(a, "3")]), Err(Error::Mismatch));
        assert_eq!(check(&[(a, "4"), (c, "8")]), Err(Error::Mismatch));
    }

    #[test]
    fn accepts_only_a_last_unlabelled_row_with_the_sum_of_the_table() {
        let geo = Geography::new().unwrap();
        let data = sample(&geo, "MT;SORRISO;VW/GOL;2000;3\nMT;SINOP;VW/GOL;2000;4").unwrap();
        let check = |rows: &[[&str; 4]]| {
            let mut control = Control::default();
            control.observe(&geo, &CONTROL.map(String::from))?;
            for row in rows {
                control.observe(&geo, &row.map(String::from))?;
            }
            control.verify(&data)
        };
        let a = ["MT", "SORRISO", "A", "3"];
        let b = ["MT", "SINOP", "A", "4"];
        let total = ["", "", "", "7"];
        // The grand total is not a row of the table.
        assert_eq!(check(&[a, b, total]), Ok(2));
        for wrong in ["0", "6", "8", "14"] {
            let row = ["", "", "", wrong];
            assert_eq!(check(&[a, b, row]), Err(Error::Mismatch), "{wrong}");
        }
        assert_eq!(check(&[a, b, ["", "", "", "x"]]), Err(Error::InvalidCount));
        // In another place, twice or with any label it is not a grand total.
        let early = ["", "", "", "3"];
        assert_eq!(check(&[a, early, b]), Err(Error::InvalidSchema));
        assert_eq!(check(&[a, b, total, total]), Err(Error::InvalidSchema));
        for labelled in [
            ["Total", "", "", "7"],
            ["", "Total", "", "7"],
            ["", "", "Total", "7"],
        ] {
            assert_eq!(check(&[a, b, labelled]), Err(Error::InvalidLocation));
        }
    }

    #[test]
    fn rejects_bad_fields_ordering_and_duplicates() {
        let geo = Geography::new().unwrap();
        let line = "MT;SORRISO;VW/GOL;2000;1.0";
        for invalid in [
            "MT",
            "",
            "MT;SORRISO;VW/GOL;2000;1.0;1",
            "MT;SORRISO;VW/GOL;20x0;1.0",
            "MT;SORRISO;VW/GOL;2000;1.2",
            "MT;SORRISO;;2000;1.0",
            "MT;SORRISO;FORD/KA;2000;\"1",
            "MT;SORRISO;\"FORD/KA\"V;2000;1",
            "MT;TOTAL;VW/GOL;2000;1.0",
            "SP;MUNICIPIO NAO INFORMADO;VW/GOL;2000;1.0",
            "MT;SORRISO;VW/GOL;2000;2.0",
            "MT;SINOP;VW/GOL;2000;1.0\nMT;SORRISO;VW/GOL;2001;1.0",
        ] {
            assert!(
                sample(&geo, &format!("{line}\n{invalid}")).is_err(),
                "{invalid}"
            );
        }
        assert!(sample(&geo, &"A".repeat(1025)).is_err());
        assert!(stream("UF;UF;UF;UF;UF\n".as_bytes(), &geo).is_err());
    }
}
