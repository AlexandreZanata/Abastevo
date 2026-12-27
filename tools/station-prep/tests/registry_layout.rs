//! The station registry in every form that `contracts/testdata/anp-source`
//! accepts gives the same stations, and a file in another form gives none.

use serde_json::Value;
use station_prep::{parse_registry, AliasTable, Limits, RegistryRow, RunState};
use std::collections::BTreeMap;
use std::path::PathBuf;

fn cases() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../contracts/testdata/anp-source/cases")
}

fn index() -> Value {
    serde_json::from_slice(&std::fs::read(cases().join("registry-cases-v1.json")).unwrap()).unwrap()
}

fn aliases(index: &Value) -> AliasTable {
    AliasTable::from_json(&serde_json::json!({ "entries": index["cities"] }).to_string()).unwrap()
}

fn lines(rows: &[RegistryRow]) -> Vec<String> {
    rows.iter().map(RegistryRow::to_jsonl).collect()
}

#[test]
fn every_known_form_gives_the_same_stations() {
    let index = index();
    let read = |name: &str| {
        let raw = std::fs::read(cases().join(name)).unwrap();
        parse_registry(name, raw, &Limits::default(), &aliases(&index))
    };
    let original = read("registry-original.csv").unwrap();
    assert_eq!(original.counts.quarantined, 0);
    let stations = index["stations"].as_array().unwrap();
    assert_eq!(original.accepted.len(), stations.len());
    let by_cnpj: BTreeMap<_, _> = original
        .accepted
        .iter()
        .map(|r| (r.source_key.as_str(), r))
        .collect();
    for station in stations {
        let row = by_cnpj[station["CNPJ"].as_str().unwrap()];
        assert_eq!(station["RAZAOSOCIAL"], row.business_name_raw.as_str());
        assert_eq!(station["ENDERECO"], row.address_raw.as_str());
        assert_eq!(station["MUNICIPIO"], row.municipality_name_raw.as_str());
        assert_eq!(station["BANDEIRA"], row.brand_raw.as_str());
    }
    for file in index["files"].as_array().unwrap() {
        let name = file["file"].as_str().unwrap();
        let batch = read(name);
        match file["hold"].as_str() {
            None => {
                let batch = batch.unwrap_or_else(|e| panic!("{name}: {e:?}"));
                assert_eq!(batch.state, RunState::Complete, "{name}");
                assert_eq!(lines(&batch.accepted), lines(&original.accepted), "{name}");
            }
            Some("empty") => assert!(batch.unwrap().accepted.is_empty(), "{name}"),
            Some(code) => {
                let refused = match &batch {
                    Ok(batch) => batch.refused,
                    Err(error) => Some(error.refused()),
                };
                assert_eq!(refused, Some(code), "{name}");
            }
        }
    }
}

const HEADER: &str = "CODIGOISIMP;AUTORIZACAO;DATAPUBLICACAO;RAZAOSOCIAL;CNPJ;ENDERECO;COMPLEMENTO;BAIRRO;CEP;UF;MUNICIPIO;BANDEIRA;DATAVINCULACAO\r\n";

fn row(cnpj: &str, published: &str, street: &str, city: &str) -> String {
    format!(
        "1;A;{published};POSTO;{cnpj};{street};;CENTRO;01000000;SP;{city};BRANCA;01/01/2020\r\n"
    )
}

fn parse(rows: &[String]) -> station_prep::RegistryBatch {
    let table = AliasTable::from_json(
        r#"{"entries":[{"uf":"SP","ibge":"3549904","aliases":["São José dos Campos"]},
            {"uf":"SP","ibge":"3515103","aliases":["Embu-Guaçu","Embu Guaçu"]},
            {"uf":"SP","ibge":"3545803","aliases":["Santa Bárbara d'Oeste","Santa Bárbara d Oeste"]}]}"#,
    )
    .unwrap();
    let raw = (HEADER.to_string() + &rows.concat()).into_bytes();
    parse_registry("rows.csv", raw, &Limits::default(), &table).unwrap()
}

// The cells after a quote that is never closed are of another station, and a
// database takes no zero byte. A literal quote in a cell is no reason.
#[test]
fn a_cell_that_joins_two_stations_is_set_aside() {
    let city = "SÃO JOSÉ DOS CAMPOS";
    let (a, b) = ("04218406000104", "11222333000181");
    let joined = parse(&[
        row(a, "01/03/2024", "\"RUA UM 1", "EMBU-GUAÇU"),
        row(b, "01/03/2024", "RUA DOIS 2\"", city),
    ]);
    assert_eq!((joined.counts.accepted, joined.counts.quarantined), (0, 1));
    let long = parse(&[row(a, "01/03/2024", "\"RUA UM; 1\r\nSALA 2\"", city)]);
    assert_eq!(long.accepted[0].address_raw, "RUA UM; 1\r\nSALA 2");
    let zero = parse(&[
        row(a, "01/03/2024", "RUA\0UM 1", city),
        row(b, "01/03/2024", "\"VILA\" DOIS \"B\" 2", city),
    ]);
    assert_eq!((zero.counts.accepted, zero.counts.quarantined), (1, 1));
    assert_eq!(zero.accepted[0].address_raw, "VILA DOIS \"B\" 2");
}

// Two different lines of one station with the same day do not say which one is right.
#[test]
fn two_lines_of_one_station_and_day_are_both_set_aside() {
    let city = "SÃO JOSÉ DOS CAMPOS";
    let (a, b) = ("04218406000104", "11222333000181");
    let batch = parse(&[
        row(a, "01/03/2024", "RUA UM 1", city),
        row(b, "01/03/2024", "RUA TRES 3", city),
        row(a, "01/03/2024", "RUA DOIS 2", city),
        row(a, "01/02/2024", "RUA ZERO 0", city),
    ]);
    assert_eq!((batch.counts.accepted, batch.counts.quarantined), (1, 3));
    assert_eq!(batch.accepted[0].source_key, b);
    let set_aside: Vec<_> = batch
        .quarantine
        .iter()
        .map(|q| (q.row_locator.as_str(), q.reason))
        .collect();
    let reason = "older_conflicting_evidence";
    assert_eq!(
        set_aside,
        [
            ("rows.csv:2", reason),
            ("rows.csv:4", reason),
            ("rows.csv:5", reason)
        ]
    );
    // The same line twice is one station, and a newer day still wins.
    let batch = parse(&[
        row(a, "01/03/2024", "RUA UM 1", city),
        row(a, "01/03/2024", "RUA UM 1", city),
        row(a, "01/02/2024", "RUA ZERO 0", city),
    ]);
    assert_eq!((batch.counts.accepted, batch.counts.duplicates), (2, 1));
    assert_eq!(batch.counts.quarantined, 0);
}

#[test]
fn a_hyphen_or_an_apostrophe_does_not_hide_a_city() {
    for (city, code) in [
        ("EMBU GUACU", "3515103"),
        ("EMBU-GUACU", "3515103"),
        ("SAO-JOSE DOS CAMPOS", "3549904"),
        ("SANTA BARBARA D OESTE", "3545803"),
        ("SANTA BARBARA D’OESTE", "3545803"),
    ] {
        let batch = parse(&[row("04218406000104", "01/03/2024", "RUA UM 1", city)]);
        assert_eq!(batch.accepted.len(), 1, "{city}");
        assert_eq!(batch.accepted[0].municipality_ibge, code, "{city}");
    }
    let batch = parse(&[row("04218406000104", "01/03/2024", "RUA UM 1", "EMBU")]);
    assert_eq!(batch.quarantine[0].reason, "unknown_city");
}

// The supervisor of the refresh reads the code from the output of the program.
#[test]
fn the_program_says_which_reason_holds_the_file() {
    let work = std::env::temp_dir().join(format!("registry-layout-{}", std::process::id()));
    std::fs::create_dir_all(&work).unwrap();
    let cities = serde_json::json!({ "entries": index()["cities"] }).to_string();
    std::fs::write(work.join("aliases.json"), cities).unwrap();
    for (name, said) in [
        ("registry-column-missing.csv", "refused=missing-column\n"),
        ("registry-mixed-encoding.csv", "refused=unreadable-csv\n"),
    ] {
        let run = std::process::Command::new(env!("CARGO_BIN_EXE_prepare_registry"))
            .arg(cases().join(name))
            .arg(work.join("aliases.json"))
            .arg(work.join("prepared"))
            .args(["synthetic", "synthetic"])
            .args([
                "00000000-0000-4000-8000-000000000001",
                "2026-01-02T00:00:00Z",
            ])
            .output()
            .unwrap();
        assert_eq!(run.status.code(), Some(1), "{name}");
        assert_eq!(String::from_utf8(run.stdout).unwrap(), said, "{name}");
        assert!(!work.join("prepared").exists(), "{name}");
    }
    std::fs::remove_dir_all(&work).unwrap();
}
