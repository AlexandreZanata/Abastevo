//! Raw public sources plus the road-network work file to the reviewed
//! road-costs snapshot. Offline; the same inputs give the same bytes.
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use station_prep::ev_geography::{StateIndex, STATES};
use station_prep::road::network::RoadNetwork;
use station_prep::road::operators::{build_operators, operator_table, OperatorSources};
use station_prep::road::tariffs::{parse_tariff_page, OperatorTariff};
use station_prep::road::text::decode;
use station_prep::road::tolls::{build_tolls, check_fall, TollSources};
use station_prep::road::{energy, freight, fuel_economy, graph, motor_oil};
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;

/// Facts about the snapshot that no source file states by itself.
#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Run {
    generated_on: String,
    freight_act: String,
    freight_act_date: String,
    freight_effective_from: String,
    freight_url: String,
    economy_edition: String,
    economy_url: String,
    energy_url: String,
    motor_oil_url: String,
    osm_snapshot: String,
    osm_sha256: String,
}

#[derive(Deserialize)]
struct Municipality {
    #[serde(rename = "municipio-id")]
    id: u32,
    #[serde(rename = "municipio-nome")]
    name: String,
    #[serde(rename = "UF-sigla")]
    uf: String,
}

struct Raw {
    dir: PathBuf,
    seen: BTreeMap<String, (usize, String)>,
}

impl Raw {
    fn bytes(&mut self, name: &str) -> Result<Vec<u8>> {
        let bytes =
            std::fs::read(self.dir.join(name)).map_err(|error| format!("{name}: {error}"))?;
        self.seen
            .insert(name.to_string(), (bytes.len(), digest(&bytes)));
        Ok(bytes)
    }

    fn text(&mut self, name: &str) -> Result<String> {
        Ok(decode(&self.bytes(name)?))
    }
}

fn digest(bytes: &[u8]) -> String {
    Sha256::digest(bytes)
        .iter()
        .map(|byte| format!("{byte:02x}"))
        .collect()
}

/// One record per line: a reviewer reads the change, not a blob.
fn lines<T: Serialize>(value: &T, lists: &[&str]) -> Result<Vec<u8>> {
    let serde_json::Value::Object(map) = serde_json::to_value(value)? else {
        return Err("snapshot root must be an object".into());
    };
    let mut parts = Vec::new();
    for (key, value) in map {
        let body = match (&value, lists.contains(&key.as_str())) {
            (serde_json::Value::Array(rows), true) if !rows.is_empty() => {
                let rows = rows
                    .iter()
                    .map(serde_json::to_string)
                    .collect::<std::result::Result<Vec<_>, _>>()?;
                format!("[\n{}\n]", rows.join(",\n"))
            }
            _ => serde_json::to_string(&value)?,
        };
        parts.push(format!("{}: {body}", serde_json::to_string(&key)?));
    }
    Ok(format!("{{{}}}\n", parts.join(",\n")).into_bytes())
}

fn tariffs(
    raw: &mut Raw,
    slugs: impl Iterator<Item = String>,
) -> Result<BTreeMap<String, OperatorTariff>> {
    let mut found = BTreeMap::new();
    for slug in slugs {
        let page = raw.text(&format!("tariffs/{slug}.html"))?;
        let tariff = parse_tariff_page(&page).map_err(|error| format!("{slug}: {error}"))?;
        found.insert(slug, tariff);
    }
    Ok(found)
}

/// Inspect only the watched source. The daily check does not need an OSM extract.
fn inspect_tariff(page: &str) -> Result<serde_json::Value> {
    Ok(serde_json::to_value(parse_tariff_page(page)?)?)
}

fn read_floor(raw: &mut Raw, run: &Run) -> Result<freight::FreightFloor> {
    Ok(freight::parse_freight_act(
        &raw.text("freight_act.html")?,
        &run.freight_act,
        &run.freight_act_date,
        &run.freight_effective_from,
        &run.freight_url,
    )?)
}

fn inspect(kind: &str, path: &str, args: &[String]) -> Result<()> {
    let mut raw = Raw {
        dir: PathBuf::from(path),
        seen: BTreeMap::new(),
    };
    let value = match (kind, args) {
        ("tariff", []) => inspect_tariff(&decode(&std::fs::read(path)?))?,
        ("freight", []) => {
            let run: Run = serde_json::from_slice(&raw.bytes("run.json")?)?;
            serde_json::to_value(read_floor(&mut raw, &run)?)?
        }
        ("flag", [date]) => serde_json::to_value(energy::flag_in_force(
            &raw.text("aneel_flags.csv")?,
            &raw.text("aneel_flag_values.csv")?,
            date,
        )?)?,
        _ => return Err("expected tariff FILE, freight RAW_DIR or flag RAW_DIR DATE".into()),
    };
    println!("{value}");
    Ok(())
}

fn main() -> Result<()> {
    let args: Vec<String> = std::env::args().collect();
    if let [_, option, kind, path, rest @ ..] = args.as_slice() {
        if option == "--inspect" {
            return inspect(kind, path, rest);
        }
    }
    let [_, raw_dir, network, stored, out, threads] = args.as_slice() else {
        return Err("usage: prepare_road_costs RAW_DIR NETWORK_FILE STORED_SNAPSHOT_DIR NEW_OUTPUT_DIR THREADS".into());
    };
    let stored_tolls = std::fs::read_to_string(Path::new(stored).join("tolls.json"))
        .map_err(|error| format!("stored snapshot: {error}"))?;
    let out = Path::new(out);
    std::fs::create_dir(out)?;
    let threads: usize = threads.parse()?;
    let mut raw = Raw {
        dir: PathBuf::from(raw_dir),
        seen: BTreeMap::new(),
    };
    let run: Run = serde_json::from_slice(&raw.bytes("run.json")?)?;
    let today = run.generated_on.as_str();
    let mut files: BTreeMap<&str, Vec<u8>> = BTreeMap::new();

    let floor = read_floor(&mut raw, &run)?;
    files.insert("freight-floor.json", lines(&floor, &["tables"])?);
    let (economy, economy_counts) = fuel_economy::parse_fuel_economy(
        &raw.text("pbev_2026.txt")?,
        &run.economy_edition,
        &run.economy_url,
    )?;
    files.insert("vehicles.json", lines(&economy, &["vehicles"])?);
    let home = energy::parse_home_energy(
        &raw.text("aneel_b1.json")?,
        &raw.text("aneel_flags.csv")?,
        &raw.text("aneel_flag_values.csv")?,
        today,
        &run.energy_url,
    )?;
    files.insert("energy.json", lines(&home, &["distributors"])?);
    let oils = motor_oil::parse_motor_oils(&raw.text("anp_pml.csv")?, today, &run.motor_oil_url)?;
    files.insert(
        "motor-oils.json",
        lines(&oils, &["years", "brands", "recent_nonconforming"])?,
    );

    let municipalities: Vec<Municipality> =
        serde_json::from_slice(&raw.bytes("ibge_municipalities.json")?)?;
    let names: BTreeMap<String, (String, String)> = municipalities
        .into_iter()
        .map(|m| (m.id.to_string(), (m.name, m.uf)))
        .collect();
    let geography = StateIndex::from_bytes(&raw.bytes("ibge_boundaries.geojson")?)?;
    let network = RoadNetwork::load(&mut std::io::BufReader::with_capacity(
        1 << 20,
        std::fs::File::open(network)?,
    ))?;
    let table = operator_table()?;
    let tariffs = tariffs(
        &mut raw,
        table.iter().filter_map(|alias| alias.tariff.clone()),
    )?;
    let plazas = raw.text("antt_plazas.csv")?;
    let municipality_names = names
        .iter()
        .map(|(code, (name, _))| (code.clone(), name.clone()))
        .collect();
    let (catalog, facts, toll_counts) = build_tolls(
        &TollSources {
            network: &network,
            plazas: &plazas,
            operators: &table,
            tariffs: &tariffs,
            geography: &geography,
            municipalities: &municipality_names,
        },
        today,
    )?;
    check_fall(&stored_tolls, catalog.tolls.len())?;
    files.insert("tolls.json", lines(&catalog, &["tolls"])?);
    let operators = build_operators(
        &table,
        &OperatorSources {
            concessions: &raw.text("antt_concessions.json")?,
            help: &raw.text("help_numbers.csv")?,
            free_flow: &raw.text("ff_operators.csv")?,
            emergency: &raw.text("emergency.csv")?,
            buildings: &raw.text("antt_buildings.csv")?,
        },
        &facts,
        today,
    )?;
    files.insert(
        "operators.json",
        lines(&operators, &["operators", "bases", "emergency"])?,
    );

    let (graph, graph_counts) = graph::build(
        &network,
        &catalog.tolls,
        &geography,
        &names,
        &STATES,
        threads,
    )?;
    files.insert("road-graph.bin", graph.encode(&STATES));
    let checks: Vec<serde_json::Value> = [
        ("São Paulo - Rio de Janeiro", "3550308", "3304557"),
        ("São Paulo - Curitiba", "3550308", "4106902"),
        ("São Paulo - Belo Horizonte", "3550308", "3106200"),
        ("Curitiba - Foz do Iguaçu", "4106902", "4108304"),
        ("Brasília - Goiânia", "5300108", "5208707"),
        ("Porto Alegre - Florianópolis", "4314902", "4205407"),
        ("Salvador - Recife", "2927408", "2611606"),
        ("Cuiabá - Santos", "5103403", "3548500"),
        ("São Paulo - Fortaleza", "3550308", "2304400"),
    ]
    .iter()
    .map(|(label, from, to)| {
        let show = |avoid| {
            graph.route(from, to, avoid).map(|route| {
                let car: i64 = route.tolls.iter().filter_map(|at| catalog.tolls[usize::from(*at)].car).sum();
                serde_json::json!({
                    "km": (route.meters / 1_000.0).round(), "hours": (route.seconds / 360.0).round() / 10.0,
                    "tolls": route.tolls.iter().map(|at| catalog.tolls[usize::from(*at)].name.clone()).collect::<Vec<_>>(), "car_centavos": car,
                })
            })
        };
        serde_json::json!({"route": label, "fastest": show(false), "without_tolls": show(true)})
    })
    .collect();
    let manifest = serde_json::json!({
        "format": "abastevo.road-costs-manifest-v1",
        "generated_on": today,
        "inputs": raw.seen.iter().map(|(name, (bytes, sha256))| (name.clone(), serde_json::json!({"bytes": bytes, "sha256": sha256}))).collect::<BTreeMap<_, _>>(),
        "openstreetmap": {"snapshot": run.osm_snapshot, "sha256": run.osm_sha256},
        "files": files.iter().map(|(name, bytes)| (*name, serde_json::json!({"bytes": bytes.len(), "sha256": digest(bytes)}))).collect::<BTreeMap<_, _>>(),
        "counts": {
            "vehicles": economy.vehicles.len(), "vehicle_rows_refused": economy_counts.refused, "vehicle_rows_repeated": economy_counts.duplicates,
            "distributors": home.distributors.len(), "motor_oil_brands": oils.brands.len(), "operators": operators.operators.len(),
            "bases": operators.bases.len(), "tolls": toll_counts, "graph": graph_counts, "cities": graph.cities.len(),
        },
    });
    for (name, bytes) in &files {
        std::fs::write(out.join(name), bytes)?;
    }
    std::fs::write(
        out.join("manifest.json"),
        format!("{}\n", serde_json::to_string_pretty(&manifest)?),
    )?;
    println!(
        "{}",
        serde_json::to_string_pretty(
            &serde_json::json!({"counts": manifest["counts"], "checks": checks})
        )?
    );
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn inspection_reads_the_same_tariff_as_the_snapshot() {
        let head = "<p>Atualizado em 05/11/2026</p><table><tr><td>1</td><td>Automóvel</td><td>2</td><td>Simples</td><td>1,0</td>";
        let page = format!("{head}<td>14,70</td></tr></table>");
        let parsed = inspect_tariff(&page).unwrap();
        assert_eq!(parsed["date"], "2026-11-05");
        assert_eq!(parsed["uniform"]["car"], 1470);
        assert!(inspect_tariff("<table>broken</table>").is_err());
    }
}
