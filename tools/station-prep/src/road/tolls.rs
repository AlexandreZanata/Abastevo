//! Toll catalog: OpenStreetMap positions, ANTT plazas and prices joined
//! under B-BR-ROAD-01 and B-BR-ROAD-02.
use super::geo::{bearing, distance_m, round5, segment_distance_m, turn};
use super::network::{road_ref, OneWay, RoadNetwork, TollNode};
use super::operators::{csv_rows, field, OperatorAlias, TollFacts};
use super::tariffs::{plaza_number, OperatorTariff, Price};
use super::text::{dot_decimal, fold, iso_date, months_between, slug, squeeze};
use super::{refuse, RoadError};
use crate::ev_geography::StateIndex;
use serde::Serialize;
use std::collections::{BTreeMap, BTreeSet, HashMap};

pub const TOLLS_FORMAT: &str = "abastevo.road-tolls-v1";
const CLUSTER_M: f64 = 400.0;
const MATCH_M: f64 = 2_500.0;
/// The regulator's position can be kilometres off; a booth of the same
/// operator with the same name this close is still that plaza.
const NAMED_M: f64 = 8_000.0;
/// The same, when the road is also the same.
const NAMED_ON_ROAD_M: f64 = 15_000.0;
/// A booth this close to a listed plaza is that plaza.
const SAME_SPOT_M: f64 = 300.0;
const ROAD_M: f64 = 1_500.0;
const FRESH_MONTHS: i32 = 12;

pub type Point = (f64, f64, Option<u16>);

#[derive(Debug, Clone, Serialize)]
pub struct Toll {
    pub id: String,
    pub name: String,
    pub kind: &'static str,
    pub operator: Option<String>,
    pub operator_id: Option<String>,
    pub road: Option<String>,
    pub uf: Option<String>,
    pub municipality: Option<String>,
    pub lat: f64,
    pub lon: f64,
    pub points: Vec<Point>,
    pub car: Option<i64>,
    pub moto: Option<i64>,
    pub axle: Option<i64>,
    pub car_weekend: Option<i64>,
    pub moto_weekend: Option<i64>,
    pub axle_weekend: Option<i64>,
    pub price_source: Option<&'static str>,
    pub price_date: Option<String>,
    pub price_status: &'static str,
    pub by_distance: bool,
    /// OSM nodes behind the toll: joins the graph, never published.
    #[serde(skip)]
    pub nodes: Vec<i64>,
}

#[derive(Debug, Clone, Serialize)]
pub struct TollCatalog {
    pub format: &'static str,
    pub generated_on: String,
    pub license: &'static str,
    pub attribution: &'static str,
    pub tolls: Vec<Toll>,
}

#[derive(Debug, Clone, Default, Serialize)]
pub struct TollCounts {
    pub nodes: usize,
    pub not_charging: usize,
    /// Ferries and town entry fees.
    pub not_road_toll: usize,
    pub ended_operator: usize,
    pub without_way: usize,
    /// Booths with neither operator nor price: private gates, parking lots.
    pub unidentified: usize,
    pub outside_brazil: usize,
    pub antt_rows: usize,
    pub antt_matched: usize,
    pub antt_added: usize,
    /// Listed plazas whose booths are mapped a few kilometres away.
    pub antt_repeated: Vec<String>,
    /// ANTT rows far from their road and from any booth of the operator.
    pub antt_off_road: Vec<String>,
    pub antt_inactive: usize,
    pub antt_by_distance: usize,
    pub price_conflicts: usize,
    pub by_status: BTreeMap<&'static str, usize>,
    pub tariffs_without_plaza: Vec<String>,
    pub official_differs_from_osm: Vec<String>,
}

fn weekday_value(part: &str) -> Option<(bool, &str)> {
    let part = part.trim();
    match part.split_once(' ') {
        Some(("Mo-Fr", rest)) => Some((false, rest)),
        Some(("Sa-Su", rest)) => Some((true, rest)),
        Some(_) => None,
        None => Some((false, part)),
    }
}

/// R$ 200, in centavos: several times the dearest toll of a car or of a truck
/// of two axles. Above it the number was not read as its source meant it.
pub const MAX_CHARGE: i64 = 20_000;

/// `9.80BRL/motorcar;4.90BRL/motorcycle;9.80BRL/hgv/axle`. A flat `/hgv`
/// amount is a per-axle price only when it is exactly twice the car's.
pub fn parse_charge(raw: &str) -> Price {
    let mut price = Price::default();
    let mut flat: [Option<i64>; 2] = [None, None];
    for part in raw.split(';') {
        let Some((weekend, body)) = weekday_value(part) else {
            continue;
        };
        let Some((amount, kind)) = body.split_once("BRL/") else {
            continue;
        };
        let Some(value) = dot_decimal(amount, 2).filter(|value| *value <= MAX_CHARGE) else {
            continue;
        };
        let slot = match (kind.trim(), weekend) {
            ("motorcar", false) => &mut price.car,
            ("motorcar", true) => &mut price.car_weekend,
            ("motorcycle", false) => &mut price.moto,
            ("motorcycle", true) => &mut price.moto_weekend,
            ("hgv/axle", false) => &mut price.axle,
            ("hgv/axle", true) => &mut price.axle_weekend,
            ("hgv", weekend) => &mut flat[usize::from(weekend)],
            _ => continue,
        };
        *slot = Some(value);
    }
    let per_axle = |flat: Option<i64>, car: Option<i64>| {
        flat.zip(car).filter(|(f, c)| *f == 2 * c).map(|(_, c)| c)
    };
    price.axle = price.axle.or_else(|| per_axle(flat[0], price.car));
    price.axle_weekend = price
        .axle_weekend
        .or_else(|| per_axle(flat[1], price.car_weekend));
    price
}

/// `BR`, `PE01`, `449`, `1;`: the code of a road or lane.
fn is_code(word: &str) -> bool {
    let rest = word.trim_start_matches(|c: char| c.is_ascii_uppercase());
    word.len() - rest.len() <= 2
        && rest
            .chars()
            .all(|c| c.is_ascii_digit() || matches!(c, '.' | ';'))
}

/// Drop what is not a place: lane numbers, directions, prices and the words
/// that only say "toll".
pub fn place_name(raw: &str) -> Option<String> {
    let mut text = squeeze(raw);
    for cut in [
        "Carros de Passeio",
        "R$",
        " - Km",
        " Km ",
        " Valor em",
        "sentido",
        "Sentido",
        " KM ",
        "Preço",
        "Sem Parar",
    ] {
        if let Some(at) = text.find(cut) {
            text.truncate(at);
        }
    }
    let mut words: Vec<&str> = text
        .split(|c: char| c.is_whitespace() || matches!(c, '-' | '–' | '_' | '"' | '(' | ')' | ','))
        .filter(|word| !word.is_empty())
        .collect();
    let noise = |word: &str| {
        matches!(
            fold(word).as_str(),
            "" | "PEDAGIO"
                | "PRACA"
                | "DE"
                | "DO"
                | "DA"
                | "FREE"
                | "FLOW"
                | "FREEFLOW"
                | "NORTE"
                | "SUL"
                | "LESTE"
                | "OESTE"
                | "PORTICO"
                | "ELETRONICO"
                | "KM"
                | "VALIDADOR"
                | "DECRESCENTE"
                | "CRESCENTE"
                | "AUX"
                | "DEFASADA"
                | "I"
                | "II"
                | "A"
                | "B"
        ) || (plaza_number(word).is_some() && word.len() <= 4)
            || is_code(word)
    };
    while words.first().is_some_and(|word| noise(word)) {
        words.remove(0);
    }
    while words.last().is_some_and(|word| noise(word)) {
        words.pop();
    }
    let name = words.join(" ");
    (name.chars().filter(|c| c.is_alphabetic()).count() >= 3 && name.len() <= 60)
        .then(|| title(&name))
}

/// `SÃO MIGUEL DO IGUAÇU` to `São Miguel do Iguaçu`; mixed case stays.
fn title(name: &str) -> String {
    if name.chars().any(char::is_lowercase) {
        return name.to_string();
    }
    name.split(' ')
        .enumerate()
        .map(|(index, word)| {
            let lower = word.to_lowercase();
            if index > 0 && matches!(lower.as_str(), "de" | "do" | "da" | "dos" | "das" | "e") {
                return lower;
            }
            let mut chars = lower.chars();
            chars
                .next()
                .map(|first| first.to_uppercase().chain(chars).collect())
                .unwrap_or_default()
        })
        .collect::<Vec<String>>()
        .join(" ")
}

/// Operators that charge for a ferry or for entering a town, not for a road.
const NOT_ROAD_TOLLS: [&str; 4] = [
    "Departamento Hidroviário",
    "PEDAGIO - GUARUJÁ",
    "Prefeitura de Ilhabela",
    "TPA Bombinhas",
];

#[derive(Clone)]
struct Located {
    node: TollNode,
    operator: Option<(String, String)>,
    bearing: Option<u16>,
    road: String,
    price: Price,
    checked: Option<String>,
}

impl Located {
    fn operator_id(&self) -> Option<&String> {
        self.operator.as_ref().map(|(id, _)| id)
    }

    /// Gantries of the Dutra express lanes, charged by distance.
    fn by_distance(&self) -> bool {
        self.node.gantry
            && self.operator_id().is_some_and(|id| id == "riosp")
            && self.road != "BR-101"
    }

    fn name(&self) -> Option<String> {
        ["note", "name"]
            .iter()
            .find_map(|key| place_name(self.node.tags.get(*key)?))
    }
}

/// Travel bearing and road of every network node that carries a toll.
fn way_facts(network: &RoadNetwork) -> HashMap<i64, (Option<u16>, String)> {
    let wanted: HashMap<u32, i64> = network
        .tolls
        .iter()
        .filter_map(|toll| {
            network
                .node_ids
                .binary_search(&toll.id)
                .ok()
                .map(|index| (index as u32, toll.id))
        })
        .collect();
    let mut facts: HashMap<i64, (Option<u16>, String, bool)> = HashMap::new();
    for way in &network.ways {
        let nodes = network.nodes(way);
        for (at, node) in nodes.iter().enumerate() {
            let Some(id) = wanted.get(node) else {
                continue;
            };
            let (from, to) = (
                nodes[at.saturating_sub(1)],
                nodes[(at + 1).min(nodes.len() - 1)],
            );
            let forward = bearing(network.point(from), network.point(to));
            let travel = match way.oneway {
                OneWay::Both => None,
                OneWay::Forward => Some(forward),
                OneWay::Reverse => Some((forward + 180) % 360),
            };
            let road = network.refs[usize::from(way.road)].clone();
            let better = facts.get(id).is_none_or(|(_, old_road, classified)| {
                (way.classified, !road.is_empty()) > (*classified, !old_road.is_empty())
            });
            if better {
                facts.insert(*id, (travel, road, way.classified));
            }
        }
    }
    facts
        .into_iter()
        .map(|(id, (travel, road, _))| (id, (travel, road)))
        .collect()
}

/// Grid of named road segments, used to check and snap ANTT positions.
struct RoadIndex<'a> {
    network: &'a RoadNetwork,
    cells: HashMap<(i32, i32), Vec<(u32, u32)>>,
}

impl<'a> RoadIndex<'a> {
    const CELL: f64 = 0.02;

    fn cell(point: (f64, f64)) -> (i32, i32) {
        (
            (point.0 / Self::CELL).floor() as i32,
            (point.1 / Self::CELL).floor() as i32,
        )
    }

    fn new(network: &'a RoadNetwork, around: &[(f64, f64)]) -> Self {
        let mut cells: HashMap<(i32, i32), Vec<(u32, u32)>> = HashMap::new();
        for point in around {
            let (x, y) = Self::cell(*point);
            for dx in -1..=1 {
                for dy in -1..=1 {
                    cells.entry((x + dx, y + dy)).or_default();
                }
            }
        }
        for (index, way) in network.ways.iter().enumerate() {
            for (at, node) in network.nodes(way).iter().enumerate().skip(1) {
                if let Some(list) = cells.get_mut(&Self::cell(network.point(*node))) {
                    list.push((index as u32, at as u32));
                }
            }
        }
        Self { network, cells }
    }

    /// Nearest segment of the road: distance and travel bearing if one-way.
    fn nearest(&self, point: (f64, f64), road: &str) -> Option<(f64, Option<u16>)> {
        let (x, y) = Self::cell(point);
        let mut best: Option<(f64, Option<u16>)> = None;
        for cell in (-1..=1).flat_map(|dx| (-1..=1).map(move |dy| (x + dx, y + dy))) {
            for (way, at) in self.cells.get(&cell).into_iter().flatten() {
                let way = &self.network.ways[*way as usize];
                if self.network.refs[usize::from(way.road)] != road {
                    continue;
                }
                let nodes = self.network.nodes(way);
                let (a, b) = (
                    self.network.point(nodes[*at as usize - 1]),
                    self.network.point(nodes[*at as usize]),
                );
                let distance = segment_distance_m(point, a, b);
                if best.is_none_or(|(old, _)| distance < old) {
                    let travel = match way.oneway {
                        OneWay::Both => None,
                        OneWay::Forward => Some(bearing(a, b)),
                        OneWay::Reverse => Some(bearing(b, a)),
                    };
                    best = Some((distance, travel));
                }
            }
        }
        best
    }
}

#[derive(Debug, Clone)]
struct Plaza {
    operator: String,
    label: String,
    number: Option<u32>,
    road: String,
    uf: String,
    single_direction: bool,
    point: (f64, f64),
}

fn plazas(
    raw: &str,
    table: &[OperatorAlias],
    counts: &mut TollCounts,
) -> Result<Vec<Plaza>, RoadError> {
    let mut found = Vec::new();
    for row in csv_rows(raw, b';')? {
        counts.antt_rows += 1;
        let name = field(&row, "concessionaria")?;
        let Some(alias) = table
            .iter()
            .find(|alias| alias.antt_plaza.as_deref() == Some(name))
        else {
            return refuse(format!("plaza of an unknown concession {name}"));
        };
        let label = field(&row, "praca_de_pedagio")?.trim().to_string();
        let folded = fold(&label);
        let number = alias
            .plazas
            .get(&label)
            .copied()
            .or_else(|| plaza_number(&label));
        if alias.ended.is_some()
            || number == Some(0)
            || fold(field(&row, "situacao")?) != "ATIVO"
            || !field(&row, "data_da_inativacao")?.is_empty()
            || folded.contains("DEFASADA")
        {
            counts.antt_inactive += 1;
            continue;
        }
        // Entry-exit pairs of the Dutra express lanes, charged by distance.
        if folded.contains("PFE") || folded.contains("PPF") {
            counts.antt_by_distance += 1;
            continue;
        }
        let (Ok(lat), Ok(lon)) = (
            field(&row, "latitude")?.parse::<f64>(),
            field(&row, "longitude")?.parse::<f64>(),
        ) else {
            counts.antt_off_road.push(format!("{} {label}", alias.id));
            continue;
        };
        let uf = field(&row, "uf")?.to_string();
        let raw_road = field(&row, "rodovia")?;
        let road = if raw_road.bytes().all(|b| b.is_ascii_digit()) {
            road_ref(&format!("{uf}-{raw_road}"))
        } else {
            road_ref(raw_road)
        };
        found.push(Plaza {
            operator: alias.id.clone(),
            number,
            single_direction: !field(&row, "sentido")?.contains('/'),
            label,
            road,
            uf,
            point: (lat, lon),
        });
    }
    Ok(found)
}

/// Single-linkage groups of indexes closer than `CLUSTER_M` with equal keys.
fn groups<K: PartialEq>(points: &[((f64, f64), K)]) -> Vec<Vec<usize>> {
    let mut owner: Vec<usize> = (0..points.len()).collect();
    fn root(owner: &mut [usize], mut at: usize) -> usize {
        while owner[at] != at {
            owner[at] = owner[owner[at]];
            at = owner[at];
        }
        at
    }
    for a in 0..points.len() {
        for b in 0..a {
            let near = (points[a].0 .0 - points[b].0 .0).abs() < 0.01 && points[a].1 == points[b].1;
            if near && distance_m(points[a].0, points[b].0) <= CLUSTER_M {
                let (ra, rb) = (root(&mut owner, a), root(&mut owner, b));
                owner[ra.max(rb)] = ra.min(rb);
            }
        }
    }
    let mut result: BTreeMap<usize, Vec<usize>> = BTreeMap::new();
    for at in 0..points.len() {
        let top = root(&mut owner, at);
        result.entry(top).or_default().push(at);
    }
    result.into_values().collect()
}

pub struct TollSources<'a> {
    pub network: &'a RoadNetwork,
    pub plazas: &'a str,
    pub operators: &'a [OperatorAlias],
    pub tariffs: &'a BTreeMap<String, OperatorTariff>,
    pub geography: &'a StateIndex,
    pub municipalities: &'a BTreeMap<String, String>,
}

pub fn build_tolls(
    sources: &TollSources<'_>,
    today: &str,
) -> Result<(TollCatalog, TollFacts, TollCounts), RoadError> {
    let mut counts = TollCounts::default();
    let mut located = locate(sources, &mut counts);
    let mut plazas = plazas(sources.plazas, sources.operators, &mut counts)?;
    let around: Vec<(f64, f64)> = plazas.iter().map(|p| p.point).collect();
    let roads = RoadIndex::new(sources.network, &around);
    plazas.retain(|plaza| {
        // A stretch shared by two roads carries only one name on the map, so a
        // booth of the same operator also proves the position.
        let near = roads
            .nearest(plaza.point, &plaza.road)
            .is_some_and(|(distance, _)| distance <= ROAD_M)
            || located.iter().any(|toll| {
                toll.operator_id() == Some(&plaza.operator)
                    && distance_m((toll.node.lat, toll.node.lon), plaza.point) <= MATCH_M
            });
        if !near {
            counts
                .antt_off_road
                .push(format!("{} {}", plaza.operator, plaza.label));
        }
        near
    });
    official_operators(&mut located, &plazas, sources.operators);

    // A plaza that became free flow keeps booths and gantry on the map: they
    // charge once, so the kind does not separate them.
    let keyed: Vec<_> = located
        .iter()
        .map(|toll| {
            (
                (toll.node.lat, toll.node.lon),
                (toll.by_distance(), toll.operator_id().cloned()),
            )
        })
        .collect();
    let mut parts = Vec::new();
    for group in groups(&keyed) {
        parts.extend(split_by_price(&located, &group, &mut counts));
    }
    let mut tolls = Vec::new();
    let mut used = vec![false; plazas.len()];
    for part in join_same_number(&located, parts, &plazas) {
        tolls.push(from_osm(
            &located,
            &part,
            &plazas,
            &mut used,
            sources,
            today,
            &mut counts,
        ));
    }
    let left: Vec<Plaza> = plazas
        .iter()
        .zip(&used)
        .filter(|(_, used)| !**used)
        .map(|(plaza, _)| plaza.clone())
        .collect();
    let keyed: Vec<_> = left
        .iter()
        .map(|plaza| (plaza.point, (plaza.operator.clone(), plaza.number)))
        .collect();
    for group in groups(&keyed) {
        let members: Vec<&Plaza> = group.iter().map(|at| &left[*at]).collect();
        let listed = from_antt(&members, &roads, sources);
        if tolls.iter().any(|mapped| is_same_plaza(mapped, &listed)) {
            counts.antt_repeated.push(listed.id);
            continue;
        }
        tolls.push(listed);
        counts.antt_added += 1;
    }
    let before = tolls.len();
    tolls.retain(|toll| toll.uf.is_some());
    counts.outside_brazil = before - tolls.len();
    disambiguate(&mut tolls);
    tolls.sort_by(|a, b| a.id.cmp(&b.id));
    if tolls.windows(2).any(|pair| pair[0].id == pair[1].id) {
        return refuse("two tolls with one identity");
    }
    let mut facts = TollFacts::default();
    for toll in &tolls {
        *counts.by_status.entry(toll.price_status).or_default() += 1;
        let (Some(id), Some(name)) = (&toll.operator_id, &toll.operator) else {
            continue;
        };
        facts.names.insert(id.clone(), name.clone());
        facts
            .roads
            .entry(id.clone())
            .or_default()
            .extend(toll.road.clone());
        facts
            .ufs
            .entry(id.clone())
            .or_default()
            .extend(toll.uf.clone());
        if toll.kind == "FREE_FLOW" {
            facts.gantries.insert(id.clone());
        }
    }
    for alias in sources.operators {
        let Some(tariff) = alias
            .tariff
            .as_ref()
            .and_then(|slug| sources.tariffs.get(slug))
        else {
            continue;
        };
        let numbers: BTreeSet<u32> = plazas
            .iter()
            .filter(|p| p.operator == alias.id)
            .filter_map(|p| p.number)
            .collect();
        let missing: Vec<String> = tariff
            .by_number
            .keys()
            .filter(|n| !numbers.contains(n))
            .map(|n| format!("P{n}"))
            .collect();
        if !missing.is_empty() && tariff.uniform.is_none() {
            counts
                .tariffs_without_plaza
                .push(format!("{}: {}", alias.id, missing.join(" ")));
        }
    }
    Ok((
        TollCatalog {
            format: TOLLS_FORMAT,
            generated_on: today.to_string(),
            license: "ODbL-1.0",
            attribution: "© colaboradores do OpenStreetMap (ODbL); tarifas federais: ANTT",
            tolls,
        },
        facts,
        counts,
    ))
}

fn locate(sources: &TollSources<'_>, counts: &mut TollCounts) -> Vec<Located> {
    let facts = way_facts(sources.network);
    let mut located: Vec<Located> = Vec::new();
    for node in &sources.network.tolls {
        counts.nodes += 1;
        let raw_operator = node.tags.get("operator").map(|name| squeeze(name));
        let alias = raw_operator.as_ref().and_then(|name| {
            sources
                .operators
                .iter()
                .find(|alias| alias.osm.iter().any(|osm| osm == name))
        });
        if alias.is_some_and(|alias| alias.ended.is_some()) {
            counts.ended_operator += 1;
            continue;
        }
        let ferry = ["note", "name"]
            .iter()
            .filter_map(|key| node.tags.get(*key))
            .any(|text| fold(text).contains("BALSA"));
        if ferry
            || raw_operator
                .as_ref()
                .is_some_and(|name| NOT_ROAD_TOLLS.contains(&name.as_str()))
        {
            counts.not_road_toll += 1;
            continue;
        }
        let price = node
            .tags
            .get("charge")
            .map(|raw| parse_charge(raw))
            .unwrap_or_default();
        if price.car == Some(0)
            && price.axle.unwrap_or(0) == 0
            && price.car_weekend.unwrap_or(0) == 0
        {
            counts.not_charging += 1;
            continue;
        }
        let (travel, road) = match facts.get(&node.id) {
            Some(facts) => facts.clone(),
            None => {
                counts.without_way += 1;
                (None, String::new())
            }
        };
        let tagged = node
            .tags
            .get("direction")
            .and_then(|raw| raw.parse::<u16>().ok())
            .filter(|value| *value < 360);
        located.push(Located {
            operator: match (alias, raw_operator) {
                (Some(alias), _) => Some((alias.id.clone(), alias.name.clone())),
                (None, Some(name)) => Some((slug(&name), name)),
                (None, None) => None,
            },
            bearing: travel.or(tagged),
            road,
            price,
            checked: node
                .tags
                .get("check_date")
                .filter(|date| date.len() == 10 && iso_like(date))
                .cloned(),
            node: node.clone(),
        });
    }
    // A booth without operator takes the one of its own plaza.
    for at in 0..located.len() {
        if located[at].operator.is_some() {
            continue;
        }
        let point = (located[at].node.lat, located[at].node.lon);
        let near = located
            .iter()
            .filter(|other| {
                other.operator.is_some() && other.node.gantry == located[at].node.gantry
            })
            .map(|other| {
                (
                    distance_m(point, (other.node.lat, other.node.lon)),
                    other.operator.clone(),
                )
            })
            .filter(|(distance, _)| *distance <= CLUSTER_M)
            .min_by(|a, b| a.0.total_cmp(&b.0));
        if let Some((_, operator)) = near {
            located[at].operator = operator;
        }
    }
    let before = located.len();
    located.retain(|toll| toll.operator.is_some() || toll.price != Price::default());
    counts.unidentified = before - located.len();
    located
}

/// ANTT plaza of a group of booths: the one with the same name, else the nearest.
fn plaza_of(located: &[Located], group: &[usize], plazas: &[Plaza]) -> Option<(bool, usize)> {
    let operator = group.iter().find_map(|at| located[*at].operator_id())?;
    let names: Vec<String> = group
        .iter()
        .filter_map(|at| located[*at].name().map(|name| fold(&name)))
        .collect();
    plazas
        .iter()
        .enumerate()
        .filter(|(_, plaza)| plaza.operator == *operator)
        .filter_map(|(at, plaza)| {
            let distance = group
                .iter()
                .map(|m| (located[*m].node.lat, located[*m].node.lon))
                .map(|point| distance_m(point, plaza.point))
                .fold(f64::INFINITY, f64::min);
            let named = place_name(&plaza.label).is_some_and(|name| names.contains(&fold(&name)));
            let same_road = group.iter().any(|m| located[*m].road == plaza.road);
            let limit = match (named, same_road) {
                (true, true) => NAMED_ON_ROAD_M,
                (true, false) => NAMED_M,
                (false, _) => MATCH_M,
            };
            (distance <= limit).then_some((!named, distance, at))
        })
        .min_by(|a, b| (a.0).cmp(&b.0).then(a.1.total_cmp(&b.1)))
        .map(|(unnamed, _, at)| (!unnamed, at))
}

/// Volunteers may keep the neighbour or the previous operator on a booth. The
/// regulator's plaza at the same spot says who charges, so the booth is not
/// charged a second time under the other name.
fn official_operators(located: &mut [Located], plazas: &[Plaza], operators: &[OperatorAlias]) {
    for toll in located {
        let point = (toll.node.lat, toll.node.lon);
        let own = plazas.iter().any(|plaza| {
            toll.operator_id() == Some(&plaza.operator) && distance_m(point, plaza.point) <= MATCH_M
        });
        let listed = plazas
            .iter()
            .map(|plaza| (distance_m(point, plaza.point), &plaza.operator))
            .filter(|(distance, _)| *distance <= SAME_SPOT_M)
            .min_by(|a, b| a.0.total_cmp(&b.0))
            .and_then(|(_, id)| operators.iter().find(|alias| alias.id == *id));
        if let (false, Some(alias)) = (own, listed) {
            toll.operator = Some((alias.id.clone(), alias.name.clone()));
        }
    }
}

/// The same operator, name and price a few kilometres apart is one plaza with
/// an imprecise position. A booth without a name got the one of its town.
fn is_same_plaza(mapped: &Toll, listed: &Toll) -> bool {
    let (a, b) = (mapped.car, listed.car);
    mapped.operator_id.is_some()
        && mapped.operator_id == listed.operator_id
        && !mapped.by_distance
        && fold(&mapped.name) == fold(&listed.name)
        && (a.is_none() || b.is_none() || a == b)
        && distance_m((mapped.lat, mapped.lon), (listed.lat, listed.lon)) <= NAMED_M
}

/// Groups that carry the same plaza number of one concession are one toll:
/// each direction may have its own booths up to 2.5 km apart.
fn join_same_number(
    located: &[Located],
    parts: Vec<Vec<usize>>,
    plazas: &[Plaza],
) -> Vec<Vec<usize>> {
    type Numbered = (Option<(String, u32)>, Vec<usize>);
    let mut joined: Vec<Numbered> = Vec::new();
    for part in parts {
        let key = plaza_of(located, &part, plazas)
            .filter(|_| !located[part[0]].by_distance())
            .and_then(|(_, at)| Some((plazas[at].operator.clone(), plazas[at].number?)));
        let car = |part: &[usize]| part.iter().find_map(|at| located[*at].price.car);
        let twin = key.as_ref().and_then(|_| {
            joined.iter_mut().find(|(other, members)| {
                let (a, b) = (car(members), car(&part));
                *other == key && (a.is_none() || b.is_none() || a == b)
            })
        });
        match twin {
            Some((_, members)) => {
                members.extend(part);
                members.sort_unstable();
            }
            None => joined.push((key, part)),
        }
    }
    joined.into_iter().map(|(_, members)| members).collect()
}

fn iso_like(date: &str) -> bool {
    let mut parts = date.split('-');
    let reversed = match (parts.next(), parts.next(), parts.next()) {
        (Some(y), Some(m), Some(d)) => format!("{d}/{m}/{y}"),
        _ => return false,
    };
    iso_date(&reversed).is_some()
}

/// Booths of one plaza that publish different car prices are different tolls
/// only when one serves a ramp beside the main road, in the same direction.
/// Otherwise they are one plaza where only some booths were updated: the
/// newest check wins.
fn split_by_price(
    located: &[Located],
    group: &[usize],
    counts: &mut TollCounts,
) -> Vec<Vec<usize>> {
    let mut by_price: BTreeMap<i64, Vec<usize>> = BTreeMap::new();
    let mut unpriced = Vec::new();
    for at in group {
        match located[*at].price.car {
            Some(car) => by_price.entry(car).or_default().push(*at),
            None => unpriced.push(*at),
        }
    }
    let mut parts: Vec<Vec<usize>> = Vec::new();
    for members in by_price.into_values() {
        let same_side = parts.iter().all(|part| {
            part.iter().any(|a| {
                members
                    .iter()
                    .any(|b| match (located[*a].bearing, located[*b].bearing) {
                        (Some(x), Some(y)) => {
                            turn(x, y) <= 60 && located[*a].road != located[*b].road
                        }
                        _ => false,
                    })
            })
        });
        if parts.is_empty() || same_side {
            parts.push(members);
        } else {
            counts.price_conflicts += 1;
            parts[0].extend(members);
        }
    }
    match parts.first_mut() {
        Some(first) => first.extend(unpriced),
        None => parts.push(unpriced),
    }
    for part in &mut parts {
        part.sort_unstable();
    }
    parts
}

fn center(points: &[Point]) -> (f64, f64) {
    let size = points.len() as f64;
    (
        round5(points.iter().map(|p| p.0).sum::<f64>() / size),
        round5(points.iter().map(|p| p.1).sum::<f64>() / size),
    )
}

struct Place {
    uf: Option<String>,
    municipality: Option<String>,
}

fn place(sources: &TollSources<'_>, point: (f64, f64)) -> Place {
    let found = sources.geography.classify(point.0, point.1);
    Place {
        uf: found.uf,
        municipality: found
            .municipality_code
            .and_then(|code| sources.municipalities.get(&code).cloned()),
    }
}

fn fallback_name(municipality: Option<&String>, road: Option<&String>) -> String {
    municipality
        .cloned()
        .or_else(|| road.cloned())
        .unwrap_or_else(|| "Pedágio".to_string())
}

fn from_osm(
    located: &[Located],
    group: &[usize],
    plazas: &[Plaza],
    used: &mut [bool],
    sources: &TollSources<'_>,
    today: &str,
    counts: &mut TollCounts,
) -> Toll {
    let members: Vec<&Located> = group.iter().map(|at| &located[*at]).collect();
    let mut points: Vec<Point> = members
        .iter()
        .map(|m| (round5(m.node.lat), round5(m.node.lon), m.bearing))
        .collect();
    points.sort_by(|a, b| {
        a.0.total_cmp(&b.0)
            .then(a.1.total_cmp(&b.1))
            .then(a.2.cmp(&b.2))
    });
    points.dedup();
    let (lat, lon) = center(&points);
    let operator = members.iter().find_map(|m| m.operator.clone());
    let place = place(sources, (lat, lon));
    let by_distance = members[0].by_distance();
    let matched = plaza_of(located, group, plazas)
        .filter(|(named, _)| *named || !by_distance)
        .map(|(_, at)| at);
    let plaza = matched.map(|at| &plazas[at]);
    let by_distance = by_distance && plaza.is_none();
    if let Some(plaza) = plaza {
        for (at, (flag, other)) in used.iter_mut().zip(plazas).enumerate() {
            let near = points
                .iter()
                .any(|p| distance_m((p.0, p.1), other.point) <= MATCH_M);
            let same = matched == Some(at) || (other.operator == plaza.operator && near);
            if same && !*flag {
                *flag = true;
                counts.antt_matched += 1;
            }
        }
    }
    let road = members
        .iter()
        .map(|m| m.road.clone())
        .find(|road| !road.is_empty())
        .or_else(|| {
            plaza
                .map(|p| p.road.clone())
                .filter(|road| !road.is_empty())
        });
    let newest = members
        .iter()
        .filter(|m| m.price.car.is_some())
        .max_by(|a, b| {
            let alike = |m: &Located| {
                members
                    .iter()
                    .filter(|o| o.price.car == m.price.car)
                    .count()
            };
            a.checked
                .cmp(&b.checked)
                .then(alike(a).cmp(&alike(b)))
                .then(b.node.id.cmp(&a.node.id))
        });
    let gantry = members.iter().any(|m| m.node.gantry);
    let operator_id = operator.as_ref().map(|o| o.0.clone());
    let tariff = sources
        .operators
        .iter()
        .find(|alias| Some(&alias.id) == operator_id.as_ref())
        .and_then(|alias| sources.tariffs.get(alias.tariff.as_ref()?));
    let decision = if by_distance {
        Decision::unknown()
    } else {
        decide(
            tariff,
            plaza.and_then(|p| p.number),
            newest.map(|m| (&m.price, m.checked.as_deref())),
            today,
        )
    };
    // The map writes names with accents; ANTT mostly in capitals without them.
    let named = members
        .iter()
        .find_map(|m| m.name())
        .or_else(|| plaza.and_then(|p| place_name(&p.label)));
    let name = named.unwrap_or_else(|| fallback_name(place.municipality.as_ref(), road.as_ref()));
    if let (Some("ANTT"), Some(official), Some(osm)) = (
        decision.source,
        decision.price.car,
        newest.and_then(|m| m.price.car),
    ) {
        if official != osm {
            counts.official_differs_from_osm.push(format!(
                "{} {name}: ANTT {official} ({}), OSM {osm} ({})",
                operator_id.as_deref().unwrap_or("-"),
                decision.date.as_deref().unwrap_or("-"),
                newest.and_then(|m| m.checked.as_deref()).unwrap_or("-"),
            ));
        }
    }
    Toll {
        id: format!(
            "osm-{}",
            members.iter().map(|m| m.node.id).min().unwrap_or_default()
        ),
        name,
        kind: if gantry { "FREE_FLOW" } else { "PLAZA" },
        operator: operator.map(|o| o.1),
        operator_id,
        road,
        uf: place.uf.or_else(|| plaza.map(|p| p.uf.clone())),
        municipality: place.municipality,
        lat,
        lon,
        nodes: members.iter().map(|m| m.node.id).collect(),
        points,
        by_distance,
        ..decision.into_toll()
    }
}

fn from_antt(members: &[&Plaza], roads: &RoadIndex<'_>, sources: &TollSources<'_>) -> Toll {
    let first = members[0];
    let mut points: Vec<Point> = members
        .iter()
        .map(|plaza| {
            let travel = roads
                .nearest(plaza.point, &plaza.road)
                .and_then(|(_, travel)| travel)
                .filter(|_| plaza.single_direction);
            (round5(plaza.point.0), round5(plaza.point.1), travel)
        })
        .collect();
    points.sort_by(|a, b| {
        a.0.total_cmp(&b.0)
            .then(a.1.total_cmp(&b.1))
            .then(a.2.cmp(&b.2))
    });
    points.dedup();
    let (lat, lon) = center(&points);
    let place = place(sources, (lat, lon));
    let alias = sources
        .operators
        .iter()
        .find(|alias| alias.id == first.operator);
    let tariff = alias.and_then(|alias| sources.tariffs.get(alias.tariff.as_ref()?));
    let decision = decide(tariff, first.number, None, "");
    let name = place_name(&first.label)
        .unwrap_or_else(|| fallback_name(place.municipality.as_ref(), Some(&first.road)));
    let folded = fold(&first.label);
    Toll {
        id: format!("antt-{}-{}", first.operator, slug(&first.label)),
        name,
        kind: if folded.contains("FREE FLOW")
            || folded.contains("FREEFLOW")
            || folded.contains("VALIDADOR")
        {
            "FREE_FLOW"
        } else {
            "PLAZA"
        },
        operator: alias.map(|alias| alias.name.clone()),
        operator_id: Some(first.operator.clone()),
        road: Some(first.road.clone()).filter(|road| !road.is_empty()),
        uf: place.uf.or_else(|| Some(first.uf.clone())),
        municipality: place.municipality,
        lat,
        lon,
        nodes: Vec::new(),
        points,
        by_distance: false,
        ..decision.into_toll()
    }
}

/// Two tolls of one road with the same name get the state road or the
/// municipality appended, so a list never shows twins.
fn disambiguate(tolls: &mut [Toll]) {
    let mut seen: HashMap<(String, Option<String>, Option<String>), usize> = HashMap::new();
    for toll in tolls.iter() {
        *seen
            .entry((toll.name.clone(), toll.road.clone(), toll.uf.clone()))
            .or_default() += 1;
    }
    for toll in tolls.iter_mut() {
        let key = (toll.name.clone(), toll.road.clone(), toll.uf.clone());
        if seen[&key] < 2 {
            continue;
        }
        if let Some(municipality) = toll.municipality.clone().filter(|m| *m != toll.name) {
            toll.name = format!("{} ({municipality})", toll.name);
        }
    }
}

struct Decision {
    price: Price,
    source: Option<&'static str>,
    date: Option<String>,
    status: &'static str,
}

impl Decision {
    fn unknown() -> Self {
        Self {
            price: Price::default(),
            source: None,
            date: None,
            status: "UNKNOWN",
        }
    }

    fn into_toll(self) -> Toll {
        Toll {
            id: String::new(),
            name: String::new(),
            kind: "PLAZA",
            operator: None,
            operator_id: None,
            road: None,
            uf: None,
            municipality: None,
            lat: 0.0,
            lon: 0.0,
            points: Vec::new(),
            car: self.price.car,
            moto: self.price.moto,
            axle: self.price.axle,
            car_weekend: self.price.car_weekend,
            moto_weekend: self.price.moto_weekend,
            axle_weekend: self.price.axle_weekend,
            price_source: self.source,
            price_date: self.date,
            price_status: self.status,
            by_distance: false,
            nodes: Vec::new(),
        }
    }
}

/// Refuses a toll list that would take the place of a better one: an empty one,
/// or one that lost more than a fifth of the tolls in the stored `tolls.json`.
pub fn check_fall(stored: &str, tolls: usize) -> Result<(), RoadError> {
    #[derive(serde::Deserialize)]
    struct Stored {
        tolls: Vec<serde::de::IgnoredAny>,
    }
    let stored = serde_json::from_str::<Stored>(stored)
        .map_err(|_| RoadError("the stored toll list cannot be read".into()))?
        .tolls
        .len();
    if stored == 0 {
        return refuse("the stored toll list is empty");
    }
    if tolls == 0 {
        return refuse("empty: no toll was read");
    }
    if tolls * 5 < stored * 4 {
        return refuse(format!(
            "row-drop: {tolls} tolls, {stored} in the stored snapshot"
        ));
    }
    Ok(())
}

#[cfg(test)]
impl Toll {
    /// A toll with no facts, for tests of the modules that use tolls.
    pub fn sample() -> Self {
        Decision::unknown().into_toll()
    }
}

/// B-BR-ROAD-02 precedence.
fn decide(
    tariff: Option<&OperatorTariff>,
    number: Option<u32>,
    osm: Option<(&Price, Option<&str>)>,
    today: &str,
) -> Decision {
    if let Some((tariff, price)) = tariff.and_then(|t| Some((t, t.price(number)?))) {
        if price.car.is_none() {
            return Decision::unknown();
        }
        let mut price = price.clone();
        price.moto = price.moto.or_else(|| osm.and_then(|(osm, _)| osm.moto));
        return Decision {
            price,
            source: Some("ANTT"),
            date: Some(tariff.date.clone()),
            status: "OFFICIAL",
        };
    }
    let Some((price, checked)) = osm else {
        return Decision::unknown();
    };
    let Some(car) = price.car else {
        return Decision::unknown();
    };
    let confirmed = tariff.filter(|tariff| tariff.contains(car));
    let fresh = checked
        .and_then(|date| months_between(date, today))
        .is_some_and(|months| (0..FRESH_MONTHS).contains(&months));
    Decision {
        price: price.clone(),
        source: Some("OSM"),
        date: confirmed
            .map(|tariff| tariff.date.clone())
            .or_else(|| checked.map(str::to_string)),
        status: match (confirmed.is_some(), fresh) {
            (true, _) => "OFFICIAL",
            (false, true) => "COMMUNITY",
            (false, false) => "UNCONFIRMED",
        },
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn price(car: i64) -> Price {
        Price {
            car: Some(car),
            moto: Some(0),
            axle: Some(car),
            ..Price::default()
        }
    }

    fn located(id: i64, lat: f64, travel: u16, car: i64, checked: &str) -> Located {
        Located {
            node: TollNode {
                id,
                gantry: false,
                lat,
                lon: -46.0,
                tags: BTreeMap::new(),
            },
            operator: Some(("x".into(), "X".into())),
            bearing: Some(travel),
            road: "BR-116".into(),
            price: price(car),
            checked: Some(checked.into()),
        }
    }

    #[test]
    fn charges_keep_weekends_and_refuse_a_flat_truck_price() {
        let plain = parse_charge("9.80BRL/motorcar;4.90BRL/motorcycle;9.80BRL/hgv/axle");
        assert_eq!(
            (plain.car, plain.moto, plain.axle),
            (Some(980), Some(490), Some(980))
        );
        let weekend = parse_charge(
            "Mo-Fr 4.90BRL/motorcar;Sa-Su 8.10BRL/motorcar;Mo-Fr 4.90BRL/hgv;Sa-Su 16.20BRL/hgv",
        );
        assert_eq!((weekend.car, weekend.car_weekend), (Some(490), Some(810)));
        assert_eq!((weekend.axle, weekend.axle_weekend), (None, Some(810)));
        assert_eq!(parse_charge("free"), Price::default());
    }

    #[test]
    fn precedence_is_table_then_confirmed_then_fresh_then_old() {
        let table = OperatorTariff {
            date: "2026-11-05".into(),
            uniform: None,
            by_number: BTreeMap::from([(1, price(500)), (2, price(900))]),
        };
        let osm = price(900);
        let today = "2026-12-21";
        let official = decide(
            Some(&table),
            Some(1),
            Some((&osm, Some("2026-12-01"))),
            today,
        );
        assert_eq!(
            (official.price.car, official.source, official.status),
            (Some(500), Some("ANTT"), "OFFICIAL")
        );
        let confirmed = decide(Some(&table), None, Some((&osm, None)), today);
        assert_eq!(
            (
                confirmed.source,
                confirmed.status,
                confirmed.date.as_deref()
            ),
            (Some("OSM"), "OFFICIAL", Some("2026-11-05"))
        );
        assert_eq!(
            decide(None, None, Some((&osm, Some("2026-07-01"))), today).status,
            "COMMUNITY"
        );
        assert_eq!(
            decide(None, None, Some((&osm, Some("2025-07-01"))), today).status,
            "UNCONFIRMED"
        );
        assert_eq!(
            decide(None, None, Some((&osm, None)), today).status,
            "UNCONFIRMED"
        );
        assert_eq!(decide(Some(&table), None, None, today).status, "UNKNOWN");
    }

    #[test]
    fn a_plaza_listed_without_a_car_price_never_takes_the_map_value() {
        let table = OperatorTariff {
            date: "2026-11-05".into(),
            uniform: None,
            by_number: BTreeMap::from([(1, price(1080)), (3, Price::default())]),
        };
        let osm = price(1080);
        let decision = decide(
            Some(&table),
            Some(3),
            Some((&osm, Some("2026-12-01"))),
            "2026-12-21",
        );
        assert_eq!(
            (decision.status, decision.source, decision.price),
            ("UNKNOWN", None, Price::default())
        );
    }

    #[test]
    fn a_ramp_is_a_toll_of_its_own_but_a_stale_side_is_not() {
        let mut counts = TollCounts::default();
        let mut ramp = [
            located(1, -23.0, 40, 1000, "2026-07-01"),
            located(2, -23.0005, 45, 500, "2026-07-01"),
        ];
        assert_eq!(split_by_price(&ramp, &[0, 1], &mut counts).len(), 1);
        ramp[1].road = String::new();
        assert_eq!(split_by_price(&ramp, &[0, 1], &mut counts).len(), 2);
        counts.price_conflicts = 0;
        let stale = [
            located(1, -23.0, 40, 1000, "2026-07-01"),
            located(2, -23.0005, 220, 950, "2025-07-01"),
        ];
        assert_eq!(
            split_by_price(&stale, &[0, 1], &mut counts),
            vec![vec![0, 1]]
        );
        assert_eq!(counts.price_conflicts, 1);
    }

    fn plaza(label: &str, number: Option<u32>, lat: f64) -> Plaza {
        Plaza {
            operator: "x".into(),
            label: label.into(),
            number,
            road: "BR-116".into(),
            uf: "SP".into(),
            single_direction: false,
            point: (lat, -46.0),
        }
    }

    #[test]
    fn each_direction_of_one_plaza_number_is_the_same_toll() {
        let mut booths = [
            located(1, -23.0, 40, 1000, "2026-07-01"),
            located(2, -23.015, 220, 1000, "2026-07-01"),
            located(3, -23.016, 220, 700, "2026-07-01"),
        ];
        let numbered = [plaza("P3 - Alfa", Some(3), -23.005)];
        let parts = || vec![vec![0], vec![1], vec![2]];
        assert_eq!(
            join_same_number(&booths, parts(), &numbered),
            [vec![0, 1], vec![2]]
        );
        let named = [plaza("Alfa", None, -23.005)];
        assert_eq!(join_same_number(&booths, parts(), &named).len(), 3);
        booths[2].price = Price::default();
        assert_eq!(join_same_number(&booths, parts(), &numbered).len(), 1);
    }

    #[test]
    fn the_same_name_wins_over_the_nearest_plaza() {
        let mut booth = located(1, -23.0, 40, 1000, "2026-07-01");
        let plazas = [
            plaza("P1 - Alfa", Some(1), -23.001),
            plaza("P2 - Beta", Some(2), -23.01),
        ];
        assert_eq!(plaza_of(&[booth.clone()], &[0], &plazas), Some((false, 0)));
        booth.node.tags.insert("note".into(), "Beta - 2".into());
        assert_eq!(plaza_of(&[booth.clone()], &[0], &plazas), Some((true, 1)));
        booth.node.lat = -23.05;
        assert_eq!(plaza_of(&[booth.clone()], &[0], &plazas), Some((true, 1)));
        booth.node.lat = -23.12;
        assert_eq!(plaza_of(&[booth.clone()], &[0], &plazas), Some((true, 1)));
        booth.road = "BR-381".into();
        assert_eq!(plaza_of(&[booth.clone()], &[0], &plazas), None);
        booth.road = "BR-116".into();
        booth.node.lat = -23.16;
        assert_eq!(plaza_of(&[booth], &[0], &plazas), None);
    }

    #[test]
    fn the_listed_plaza_at_the_same_spot_says_who_charges() {
        let alias = |id: &str| OperatorAlias {
            id: id.into(),
            name: id.to_uppercase(),
            ..OperatorAlias::default()
        };
        let operators = [alias("x"), alias("y")];
        let mut listed = plaza("P5 - Alfa", Some(5), -23.001);
        listed.operator = "y".into();
        let operator = |plazas: &[Plaza]| {
            let mut booths = [located(1, -23.0, 40, 1000, "2026-07-01")];
            official_operators(&mut booths, plazas, &operators);
            booths[0].operator_id().cloned().unwrap()
        };
        assert_eq!(operator(&[listed.clone()]), "y");
        assert_eq!(
            operator(&[listed.clone(), plaza("P1 - Beta", Some(1), -23.01)]),
            "x"
        );
        listed.point.0 = -23.004;
        assert_eq!(operator(&[listed]), "x");
    }

    #[test]
    fn a_listed_plaza_already_mapped_with_the_same_name_is_not_added() {
        let toll = |lat: f64, name: &str, car: Option<i64>| Toll {
            name: name.into(),
            operator_id: Some("x".into()),
            lat,
            lon: -46.0,
            car,
            ..Toll::sample()
        };
        let mapped = toll(-23.0, "Alfa", Some(870));
        assert!(is_same_plaza(&mapped, &toll(-23.04, "ALFA", Some(870))));
        assert!(is_same_plaza(&mapped, &toll(-23.04, "Alfa", None)));
        assert!(!is_same_plaza(&mapped, &toll(-23.04, "Alfa", Some(500))));
        assert!(!is_same_plaza(&mapped, &toll(-23.04, "Beta", Some(870))));
        assert!(!is_same_plaza(&mapped, &toll(-23.09, "Alfa", Some(870))));
    }

    #[test]
    fn names_lose_lane_numbers_and_shouting() {
        for (raw, name) in [
            ("São Miguel do Iguaçu - 2", Some("São Miguel do Iguaçu")),
            ("P07 SÃO MIQUEL DO IGUAÇU", Some("São Miquel do Iguaçu")),
            ("Free Flow Jarú -  P03", Some("Jarú")),
            (
                "Mauá da Serra / Ortigueira Carros de Passeio: R$ 12,80",
                Some("Mauá da Serra / Ortigueira"),
            ),
            ("Km 411,850", None),
            ("P5", None),
            (
                "Pedágio Campo Limpo (sentido Interior)",
                Some("Campo Limpo"),
            ),
            ("São Vicente - Sentido Capital", Some("São Vicente")),
            ("São Luiz do Purunã PP 01 BR", Some("São Luiz do Purunã")),
            ("PE01 Floresta", Some("Floresta")),
            ("MT 449 Lucas do Rio Verde", Some("Lucas do Rio Verde")),
            ("Aracruz 1; BR", Some("Aracruz")),
            ("BR 369 KM 126 em Jataizinho", None),
            ("Sentido Sorocaba/Interior", None),
            ("Sem Parar", None),
            ("Itupeva 1 Valor em 10/2026", Some("Itupeva")),
            ("Pedágio free flow", None),
        ] {
            assert_eq!(place_name(raw).as_deref(), name, "{raw}");
        }
    }

    #[test]
    fn groups_need_the_same_key_and_distance() {
        let points = [
            ((-23.0, -46.0), 1),
            ((-23.003, -46.0), 1),
            ((-23.006, -46.0), 1),
            ((-23.0, -46.0), 2),
            ((-23.1, -46.0), 1),
        ];
        assert_eq!(groups(&points), vec![vec![0, 1, 2], vec![3], vec![4]]);
    }

    #[test]
    fn an_empty_or_much_shorter_list_never_replaces_the_stored_one() {
        let stored = |count: usize| format!("{{\"tolls\":[{}]}}", vec!["{}"; count].join(","));
        assert_eq!(check_fall(&stored(100), 100), Ok(()));
        assert_eq!(check_fall(&stored(100), 80), Ok(()));
        assert_eq!(check_fall(&stored(100), 150), Ok(()));
        let short = check_fall(&stored(100), 79).unwrap_err();
        assert!(short.0.starts_with("row-drop: 79 tolls, 100 "), "{short}");
        assert!(check_fall(&stored(3), 0)
            .unwrap_err()
            .0
            .starts_with("empty"));
        // Without a stored list nothing says how many tolls there should be.
        for unknown in ["", "{}", "{\"tolls\":[]}"] {
            assert!(check_fall(unknown, 500).is_err(), "{unknown}");
        }
    }
}
