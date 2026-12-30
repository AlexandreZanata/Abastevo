use super::*;

#[test]
fn resolves_only_exact_places_and_reviewed_aliases() {
    let geo = Geography::new().unwrap();
    assert_eq!(geo.city("Mato Grosso", "Sorriso").unwrap(), "5107925");
    assert_eq!(
        geo.city("SP", "Município não informado").unwrap(),
        "unknown-SP"
    );
    assert_eq!(
        geo.city("MT", "Santo Antônio do Leverger").unwrap(),
        "5107800"
    );
    assert!(geo.city("SP", "Sorriso").is_err());
    assert!(geo.city("MT", "Sorris").is_err());
}

#[test]
fn calendar_must_cover_exactly_one_year() {
    let months = calendar("2026-01").unwrap();
    assert_eq!(months[0], "2025-01");
    assert_eq!(months[12], "2026-01");
    for value in ["2026-00", "2026-13", "2025-1", "x", "2026-٠"] {
        assert!(calendar(value).is_err());
    }
}

#[test]
fn strict_counts() {
    for value in ["-1", "+4", "1e9", "1234567890123", "1.2", "1.", " 2 ", ""] {
        assert!(models::quantity(value).is_err());
    }
    assert_eq!(models::quantity(" 1.00").unwrap(), 1);
    assert!(count("1.0").is_err());
}

fn manifest() -> serde_json::Value {
    use serde_json::json;
    let make = |kind: Kind| {
        json!({
            "month":"2026-01",
            "kind":kind,
            "id":if kind==Kind::ModelsControl {None} else {Some("file")},
            "url":if kind==Kind::Models {
                "https://dados.transportes.gov.br/dataset/12686da0-3d71-4499-b432-d270f785c907/resource/file/download/i_frota_por_uf_municipio_marca_e_modelo_ano_janeiro_2026.zip"
            } else {"https://www.gov.br/transportes/file.xlsx/@@download/file"},
            "sha256":"0".repeat(64),
            "path":"/cache/file"
        })
    };
    json!({"month":"2026-01","version":1,"months":calendar("2026-01").unwrap(),
           "sources":[make(Kind::City),make(Kind::State),make(Kind::Models),make(Kind::ModelsControl)]})
}

#[test]
fn validates_manifest_and_never_logs_input_or_raw_paths() {
    use serde_json::json;
    let validate = |data| serde_json::from_value::<Inputs>(data).unwrap().validate();
    validate(manifest()).unwrap();
    let mut missing = manifest();
    missing["sources"].as_array_mut().unwrap().pop();
    assert!(validate(missing).is_err());
    let mut duplicate = manifest();
    duplicate["sources"][1]["kind"] = json!("city");
    assert_eq!(validate(duplicate).unwrap_err().error, Error::Duplicate);
    for (key, value) in [
        ("sha256", "unknown"),
        ("month", "invalid"),
        ("url", "https://test.invalid/"),
        ("path", "relative"),
    ] {
        let mut data = manifest();
        data["sources"][0][key] = json!(value);
        let msg = serde_json::to_string(&validate(data).unwrap_err()).unwrap();
        assert!(!msg.contains("/cache/"));
        assert!(!msg.contains("invalid/"));
    }
}

#[test]
fn bad_digest_fails_before_parsing_and_never_overwrites_a_candidate() {
    let dir = std::env::temp_dir().join(format!("market-input-test-{}", std::process::id()));
    fs::create_dir(&dir).unwrap();
    let file = dir.join("manifest.json");
    let mut data = manifest();
    data["sources"][0]["path"] = serde_json::json!(file);
    fs::write(&file, serde_json::to_vec(&data).unwrap()).unwrap();
    let problem = run(&file, &dir).unwrap_err();
    assert_eq!(problem.error, Error::InvalidDigest);
    assert_eq!(problem.kind, Kind::City);
    assert!(!dir.join("fleet.json").exists());
    assert!(!dir.join("models.json").exists());
    let previous = dir.join("models.json");
    fs::write(&previous, b"prior").unwrap();
    assert_eq!(run(&file, &dir).unwrap_err().error, Error::OutputExists);
    assert_eq!(fs::read(&previous).unwrap(), b"prior");
    fs::remove_file(previous).unwrap();
    fs::remove_file(file).unwrap();
    fs::remove_dir(dir).unwrap();
}
