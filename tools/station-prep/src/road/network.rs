//! Road network and toll points from an OpenStreetMap PBF extract.
//!
//! Three bounded parallel passes: toll nodes and municipality seats, ways,
//! then only the coordinates that the kept ways use. No contributor name,
//! changeset or timestamp is read into the result.
use super::{refuse, RoadError};
use pbf_craft::models::{Element, ElementType, Tag};
use pbf_craft::readers::PbfReader;
use std::collections::{BTreeMap, HashSet};
use std::io::{Read, Write};
use std::path::Path;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Mutex;

const MAGIC: &[u8; 8] = b"abrnet2\n";
const MAX_WAYS: usize = 6_000_000;
const MISSING: u64 = u64::MAX;
/// Tags of a toll node that the catalog reads.
const TOLL_TAGS: [&str; 7] = [
    "charge",
    "check_date",
    "direction",
    "name",
    "note",
    "operator",
    "ref",
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OneWay {
    Both,
    Forward,
    Reverse,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Way {
    pub oneway: OneWay,
    pub speed_kmh: u8,
    /// True for the classified network, false for a lane kept for its toll.
    pub classified: bool,
    pub road: u16,
    pub nodes: std::ops::Range<usize>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct TollNode {
    pub id: i64,
    pub gantry: bool,
    pub lat: f64,
    pub lon: f64,
    pub tags: BTreeMap<String, String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Seat {
    pub ibge: String,
    pub lat: f64,
    pub lon: f64,
}

#[derive(Debug, Default)]
pub struct RoadNetwork {
    /// Sorted OSM node ids; positions are the node indexes.
    pub node_ids: Vec<i64>,
    /// Latitude and longitude in 1e-7 degrees.
    pub coords: Vec<(i32, i32)>,
    pub ways: Vec<Way>,
    pub way_nodes: Vec<u32>,
    pub refs: Vec<String>,
    pub tolls: Vec<TollNode>,
    pub seats: Vec<Seat>,
}

fn tag<'a>(tags: &'a [Tag], key: &str) -> Option<&'a str> {
    tags.iter().find(|t| t.key == key).map(|t| t.value.as_str())
}

/// Reference speed of a class, in km/h, before surface and signed limits.
fn class_speed(highway: &str) -> Option<u8> {
    Some(match highway {
        "motorway" => 100,
        "trunk" => 85,
        "primary" => 75,
        "secondary" => 60,
        "tertiary" => 45,
        "motorway_link" | "trunk_link" => 50,
        "primary_link" | "secondary_link" | "tertiary_link" => 40,
        _ => return None,
    })
}

fn unpaved(surface: &str) -> bool {
    matches!(
        surface,
        "unpaved"
            | "dirt"
            | "ground"
            | "gravel"
            | "earth"
            | "sand"
            | "compacted"
            | "fine_gravel"
            | "mud"
            | "grass"
            | "clay"
    )
}

pub(crate) fn speed(tags: &[Tag]) -> Option<u8> {
    let mut value = f64::from(class_speed(tag(tags, "highway")?)?);
    if let Some(limit) = tag(tags, "maxspeed").and_then(|v| v.parse::<f64>().ok()) {
        if (10.0..=130.0).contains(&limit) {
            value = value.min(limit * 0.9);
        }
    }
    if tag(tags, "surface").is_some_and(unpaved) {
        value *= 0.5;
    }
    Some(value.round().max(5.0) as u8)
}

pub(crate) fn oneway(tags: &[Tag]) -> OneWay {
    match tag(tags, "oneway") {
        Some("yes" | "true" | "1") => OneWay::Forward,
        Some("-1" | "reverse") => OneWay::Reverse,
        Some("no" | "false" | "0") => OneWay::Both,
        _ if tag(tags, "highway") == Some("motorway")
            || matches!(tag(tags, "junction"), Some("roundabout" | "circular")) =>
        {
            OneWay::Forward
        }
        _ => OneWay::Both,
    }
}

fn closed(tags: &[Tag]) -> bool {
    ["access", "vehicle", "motor_vehicle"].iter().any(|key| {
        matches!(
            tag(tags, key),
            Some("no" | "private" | "agricultural" | "forestry" | "military")
        )
    })
}

/// `BR-116;BR-101` to `BR-116`; other shapes stay as an empty name.
pub fn road_ref(raw: &str) -> String {
    let first = raw
        .split([';', '/'])
        .next()
        .unwrap_or("")
        .trim()
        .to_uppercase()
        .replace(' ', "-");
    let Some((prefix, number)) = first.split_once('-') else {
        return String::new();
    };
    let digits: String = number.chars().take_while(char::is_ascii_digit).collect();
    if prefix.is_empty()
        || prefix.len() > 4
        || digits.is_empty()
        || digits.len() > 4
        || !prefix.chars().all(|c| c.is_ascii_uppercase())
    {
        return String::new();
    }
    format!("{prefix}-{digits:0>3}")
}

fn toll_kind(tags: &[Tag]) -> Option<bool> {
    if tag(tags, "highway") == Some("toll_gantry") {
        return Some(true);
    }
    (tag(tags, "barrier") == Some("toll_booth")).then_some(false)
}

struct RawWay {
    id: i64,
    way: Way,
    road: String,
    nodes: Vec<i64>,
}

fn reader(path: &Path) -> Result<PbfReader<std::io::BufReader<std::fs::File>>, RoadError> {
    PbfReader::from_path(path).map_err(|error| RoadError(format!("PBF: {error}")))
}

fn pass<F: Fn(&Element) + Send + Sync>(
    path: &Path,
    kind: Option<&ElementType>,
    visit: F,
) -> Result<(), RoadError> {
    reader(path)?
        .par_find(kind, |element| {
            visit(element);
            false
        })
        .map(|_| ())
        .map_err(|error| RoadError(format!("PBF: {error}")))
}

fn degrees(nano: i64) -> f64 {
    nano as f64 / 1e9
}

pub fn extract(path: &Path) -> Result<RoadNetwork, RoadError> {
    let tolls = Mutex::new(Vec::new());
    let centres: Mutex<BTreeMap<String, i64>> = Mutex::new(BTreeMap::new());
    pass(path, None, |element| match element {
        Element::Node(node) => {
            if let Some(gantry) = toll_kind(&node.tags) {
                let tags = node
                    .tags
                    .iter()
                    .filter(|t| TOLL_TAGS.contains(&t.key.as_str()))
                    .map(|t| (t.key.clone(), t.value.clone()))
                    .collect();
                tolls.lock().unwrap().push(TollNode {
                    id: node.id,
                    gantry,
                    lat: degrees(node.latitude),
                    lon: degrees(node.longitude),
                    tags,
                });
            }
        }
        Element::Relation(relation) => {
            if tag(&relation.tags, "admin_level") != Some("8") {
                return;
            }
            let Some(code) = tag(&relation.tags, "IBGE:GEOCODIGO") else {
                return;
            };
            if code.len() != 7 || !code.bytes().all(|b| b.is_ascii_digit()) {
                return;
            }
            let member = |role: &str| {
                relation
                    .members
                    .iter()
                    .find(|m| m.role == role && matches!(m.member_type, ElementType::Node))
                    .map(|m| m.member_id)
            };
            if let Some(id) = member("admin_centre").or_else(|| member("label")) {
                centres.lock().unwrap().insert(code.to_string(), id);
            }
        }
        Element::Way(_) => {}
    })?;
    let mut tolls = tolls.into_inner().unwrap();
    tolls.sort_by_key(|toll: &TollNode| toll.id);
    let centres = centres.into_inner().unwrap();
    if tolls.is_empty() || centres.is_empty() {
        return refuse("extract without toll nodes or municipality seats");
    }
    let toll_ids: HashSet<i64> = tolls.iter().map(|toll| toll.id).collect();

    let raw: Mutex<Vec<RawWay>> = Mutex::new(Vec::new());
    pass(path, Some(&ElementType::Way), |element| {
        let Element::Way(way) = element else {
            return;
        };
        let Some(highway) = tag(&way.tags, "highway") else {
            return;
        };
        if closed(&way.tags) || way.way_nodes.len() < 2 {
            return;
        }
        let classified = speed(&way.tags);
        let lane = matches!(highway, "service" | "unclassified" | "residential" | "road")
            && way.way_nodes.iter().any(|node| toll_ids.contains(&node.id));
        let Some(speed_kmh) = classified.or(lane.then_some(20)) else {
            return;
        };
        let entry = RawWay {
            id: way.id,
            way: Way {
                oneway: oneway(&way.tags),
                speed_kmh,
                classified: classified.is_some(),
                road: 0,
                nodes: 0..0,
            },
            road: tag(&way.tags, "ref").map(road_ref).unwrap_or_default(),
            nodes: way.way_nodes.iter().map(|node| node.id).collect(),
        };
        raw.lock().unwrap().push(entry);
    })?;
    let mut raw = raw.into_inner().unwrap();
    if raw.is_empty() || raw.len() > MAX_WAYS {
        return refuse(format!("way budget refused: {}", raw.len()));
    }
    raw.sort_by_key(|way| way.id);

    let mut node_ids: Vec<i64> = raw
        .iter()
        .flat_map(|way| way.nodes.iter().copied())
        .chain(centres.values().copied())
        .collect();
    node_ids.sort_unstable();
    node_ids.dedup();
    let packed: Vec<AtomicU64> = node_ids.iter().map(|_| AtomicU64::new(MISSING)).collect();
    pass(path, Some(&ElementType::Node), |element| {
        let Element::Node(node) = element else {
            return;
        };
        if let Ok(index) = node_ids.binary_search(&node.id) {
            let lat = (node.latitude / 100) as i32;
            let lon = (node.longitude / 100) as i32;
            packed[index].store(
                (u64::from(lat as u32) << 32) | u64::from(lon as u32),
                Ordering::Relaxed,
            );
        }
    })?;
    let missing = packed
        .iter()
        .filter(|value| value.load(Ordering::Relaxed) == MISSING)
        .count();
    if missing * 1_000 > node_ids.len() {
        return refuse(format!("{missing} referenced nodes are missing"));
    }
    let coords: Vec<(i32, i32)> = packed
        .iter()
        .map(|value| {
            let value = value.load(Ordering::Relaxed);
            ((value >> 32) as u32 as i32, value as u32 as i32)
        })
        .collect();
    let known = |id: i64| {
        let index = node_ids.binary_search(&id).ok()?;
        (packed[index].load(Ordering::Relaxed) != MISSING).then_some(index)
    };

    let mut refs: Vec<String> = raw.iter().map(|way| way.road.clone()).collect();
    refs.push(String::new());
    refs.sort();
    refs.dedup();
    if refs.len() > usize::from(u16::MAX) {
        return refuse("too many road names");
    }
    let mut ways = Vec::with_capacity(raw.len());
    let mut way_nodes = Vec::new();
    for entry in raw {
        let start = way_nodes.len();
        way_nodes.extend(
            entry
                .nodes
                .iter()
                .filter_map(|id| known(*id))
                .map(|index| index as u32),
        );
        if way_nodes.len() - start < 2 {
            way_nodes.truncate(start);
            continue;
        }
        ways.push(Way {
            road: refs.binary_search(&entry.road).unwrap_or(0) as u16,
            nodes: start..way_nodes.len(),
            ..entry.way
        });
    }
    let seats = centres
        .into_iter()
        .filter_map(|(ibge, id)| {
            let (lat, lon) = coords[known(id)?];
            Some(Seat {
                ibge,
                lat: f64::from(lat) / 1e7,
                lon: f64::from(lon) / 1e7,
            })
        })
        .collect();
    Ok(RoadNetwork {
        node_ids,
        coords,
        ways,
        way_nodes,
        refs,
        tolls,
        seats,
    })
}

impl RoadNetwork {
    pub fn point(&self, node: u32) -> (f64, f64) {
        let (lat, lon) = self.coords[node as usize];
        (f64::from(lat) / 1e7, f64::from(lon) / 1e7)
    }

    pub fn nodes(&self, way: &Way) -> &[u32] {
        &self.way_nodes[way.nodes.clone()]
    }

    /// Private work file between the binaries; never a published artifact.
    pub fn save(&self, out: &mut impl Write) -> std::io::Result<()> {
        out.write_all(MAGIC)?;
        for size in [self.node_ids.len(), self.ways.len(), self.way_nodes.len()] {
            out.write_all(&(size as u64).to_le_bytes())?;
        }
        for id in &self.node_ids {
            out.write_all(&id.to_le_bytes())?;
        }
        for (lat, lon) in &self.coords {
            out.write_all(&lat.to_le_bytes())?;
            out.write_all(&lon.to_le_bytes())?;
        }
        for way in &self.ways {
            let direction = match way.oneway {
                OneWay::Both => 0u8,
                OneWay::Forward => 1,
                OneWay::Reverse => 2,
            };
            out.write_all(&[direction, way.speed_kmh, u8::from(way.classified)])?;
            out.write_all(&way.road.to_le_bytes())?;
            out.write_all(&(way.nodes.len() as u32).to_le_bytes())?;
        }
        for node in &self.way_nodes {
            out.write_all(&node.to_le_bytes())?;
        }
        let side = serde_json::json!({
            "refs": self.refs,
            "tolls": self.tolls.iter().map(|t| serde_json::json!([t.id, t.gantry, t.lat, t.lon, t.tags])).collect::<Vec<_>>(),
            "seats": self.seats.iter().map(|s| serde_json::json!([s.ibge, s.lat, s.lon])).collect::<Vec<_>>(),
        });
        serde_json::to_writer(out, &side)?;
        Ok(())
    }

    pub fn load(input: &mut impl Read) -> Result<Self, RoadError> {
        Self::read(input).map_err(|error| RoadError(format!("network work file: {error}")))
    }

    fn read(input: &mut impl Read) -> std::io::Result<Self> {
        let invalid =
            |detail: &str| std::io::Error::new(std::io::ErrorKind::InvalidData, detail.to_string());
        fn take<const N: usize>(input: &mut impl Read) -> std::io::Result<[u8; N]> {
            let mut buffer = [0u8; N];
            input.read_exact(&mut buffer)?;
            Ok(buffer)
        }
        if &take::<8>(input)? != MAGIC {
            return Err(invalid("unknown format"));
        }
        let mut sizes = [0usize; 3];
        for size in &mut sizes {
            *size = u64::from_le_bytes(take(input)?) as usize;
            if *size > 200_000_000 {
                return Err(invalid("size budget"));
            }
        }
        let mut network = Self::default();
        for _ in 0..sizes[0] {
            network.node_ids.push(i64::from_le_bytes(take(input)?));
        }
        for _ in 0..sizes[0] {
            network.coords.push((
                i32::from_le_bytes(take(input)?),
                i32::from_le_bytes(take(input)?),
            ));
        }
        let mut start = 0usize;
        for _ in 0..sizes[1] {
            let [direction, speed_kmh, classified] = take::<3>(input)?;
            let road = u16::from_le_bytes(take(input)?);
            let length = u32::from_le_bytes(take(input)?) as usize;
            let oneway = match direction {
                0 => OneWay::Both,
                1 => OneWay::Forward,
                _ => OneWay::Reverse,
            };
            network.ways.push(Way {
                oneway,
                speed_kmh,
                classified: classified == 1,
                road,
                nodes: start..start + length,
            });
            start += length;
        }
        if start != sizes[2] {
            return Err(invalid("way nodes do not add up"));
        }
        for _ in 0..sizes[2] {
            network.way_nodes.push(u32::from_le_bytes(take(input)?));
        }
        type StoredToll = (i64, bool, f64, f64, BTreeMap<String, String>);
        #[derive(serde::Deserialize)]
        struct Side {
            refs: Vec<String>,
            tolls: Vec<StoredToll>,
            seats: Vec<(String, f64, f64)>,
        }
        let side: Side = serde_json::from_reader(input)?;
        network.refs = side.refs;
        network.tolls = side
            .tolls
            .into_iter()
            .map(|(id, gantry, lat, lon, tags)| TollNode {
                id,
                gantry,
                lat,
                lon,
                tags,
            })
            .collect();
        network.seats = side
            .seats
            .into_iter()
            .map(|(ibge, lat, lon)| Seat { ibge, lat, lon })
            .collect();
        Ok(network)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tags(pairs: &[(&str, &str)]) -> Vec<Tag> {
        pairs
            .iter()
            .map(|(k, v)| Tag {
                key: (*k).into(),
                value: (*v).into(),
            })
            .collect()
    }

    #[test]
    fn speed_uses_class_limit_and_surface() {
        assert_eq!(speed(&tags(&[("highway", "motorway")])), Some(100));
        assert_eq!(
            speed(&tags(&[("highway", "trunk"), ("maxspeed", "60")])),
            Some(54)
        );
        assert_eq!(
            speed(&tags(&[("highway", "secondary"), ("surface", "dirt")])),
            Some(30)
        );
        assert_eq!(speed(&tags(&[("highway", "residential")])), None);
    }

    #[test]
    fn direction_is_explicit_or_implied() {
        assert_eq!(oneway(&tags(&[("highway", "motorway")])), OneWay::Forward);
        assert_eq!(
            oneway(&tags(&[("highway", "motorway"), ("oneway", "no")])),
            OneWay::Both
        );
        assert_eq!(
            oneway(&tags(&[("highway", "trunk"), ("oneway", "-1")])),
            OneWay::Reverse
        );
        assert_eq!(oneway(&tags(&[("highway", "trunk")])), OneWay::Both);
        assert!(closed(&tags(&[("access", "private")])));
    }

    #[test]
    fn road_names_are_normalized() {
        assert_eq!(road_ref("BR-40"), "BR-040");
        assert_eq!(road_ref("BR-116;BR-101"), "BR-116");
        assert_eq!(road_ref("SP 330"), "SP-330");
        assert_eq!(road_ref("SPI-102/300"), "SPI-102");
        assert_eq!(road_ref("Avenida"), "");
    }

    #[test]
    fn work_file_round_trips() {
        let network = RoadNetwork {
            node_ids: vec![5, 9],
            coords: vec![(-230_000_000, -460_000_000), (-230_000_100, -460_000_200)],
            ways: vec![Way {
                oneway: OneWay::Reverse,
                speed_kmh: 85,
                classified: true,
                road: 1,
                nodes: 0..2,
            }],
            way_nodes: vec![1, 0],
            refs: vec![String::new(), "BR-116".into()],
            tolls: vec![TollNode {
                id: 9,
                gantry: true,
                lat: -23.0,
                lon: -46.0,
                tags: BTreeMap::from([("note".into(), "Jaú".into())]),
            }],
            seats: vec![Seat {
                ibge: "3550308".into(),
                lat: -23.5,
                lon: -46.6,
            }],
        };
        let mut bytes = Vec::new();
        network.save(&mut bytes).unwrap();
        let back = RoadNetwork::load(&mut bytes.as_slice()).unwrap();
        assert_eq!(back.node_ids, network.node_ids);
        assert_eq!(back.coords, network.coords);
        assert_eq!(back.ways, network.ways);
        assert_eq!(back.tolls, network.tolls);
        assert_eq!(back.seats, network.seats);
        assert!(RoadNetwork::load(&mut &bytes[..40]).is_err());
    }
}
