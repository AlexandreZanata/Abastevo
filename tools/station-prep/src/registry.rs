//! Raw 13-column ANP registry reader: local-file streaming CSV to typed
//! rows. Columns are found by their known names, never by position; a header
//! without one of them quarantines the whole run. Membership in the snapshot
//! is recorded as evidence (`auth_state: unknown`, `eligibility: pending`); it
//! never mints an authorization grant.

use crate::cnpj::normalize_cnpj;
use crate::municipality::{AliasTable, MunicipalityError};
use crate::types::{reason, sha256_hex, Counts, Limits, QuarantineRow, RunState};
use serde::Serialize;
use std::collections::{HashMap, HashSet};

/// Row source label for `station-assertion-v1` output.
pub const REGISTRY_SOURCE: &str = "registry-13col";

/// Columns of the registry, in observed order. Their known names are in the
/// shared layout.
const RAW_HEADER: [&str; 13] = [
    "CODIGOISIMP",
    "AUTORIZACAO",
    "DATAPUBLICACAO",
    "RAZAOSOCIAL",
    "CNPJ",
    "ENDERECO",
    "COMPLEMENTO",
    "BAIRRO",
    "CEP",
    "UF",
    "MUNICIPIO",
    "BANDEIRA",
    "DATAVINCULACAO",
];

/// Transport-level failures. `Err` carries no partial output; quarantined
/// runs are `Ok` with state [`RunState::Quarantined`].
#[derive(Debug)]
pub enum RegistryError {
    /// Input exceeds `Limits::max_bytes`.
    Oversize,
    /// More data rows than `Limits::max_rows`.
    RowCap,
    /// CSV decoding broke mid-file (truncation included).
    Truncated(String),
    /// Input is neither UTF-8 nor Windows-1252, or mixes them.
    Encoding,
}

impl RegistryError {
    /// Code of the reason that holds the file.
    pub fn refused(&self) -> &'static str {
        crate::registry_layout::UNREADABLE
    }
}

/// Best-effort street/number split of the preserved combined address.
/// The raw string is always kept; a trailing numeric token becomes the
/// number, otherwise the number stays empty (road/km forms included).
fn split_street_number(raw: &str) -> (String, String) {
    let trimmed = raw.trim();
    match trimmed.rsplit_once(' ') {
        Some((street, number))
            if !number.is_empty() && number.bytes().all(|b| b.is_ascii_digit()) =>
        {
            (street.to_string(), number.to_string())
        }
        _ => (trimmed.to_string(), String::new()),
    }
}

fn collapse_whitespace(raw: &str) -> String {
    raw.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// Canonical row checksum: SHA256 over typed values joined with `\x1f`.
/// Whitespace-only differences outside typed values cannot churn it;
/// byte-identical rows always collide. The form is frozen: changing it
/// changes every checksum, so the golden test in `tests/deltas.rs` pins
/// one production-shaped vector.
fn row_checksum(fields: &[&str]) -> String {
    sha256_hex(format!("station-assertion-v2\x1f{}", fields.join("\x1f")).as_bytes())
}

// Strict calendar parsing without locale guesses. The official CSV uses
// DD/MM/YYYY; older synthetic fixtures use ISO. Brand linkage is independent.
pub(crate) fn normalize_calendar_date(raw: &str) -> Result<String, &'static str> {
    if raw.is_empty() {
        return Ok(String::new());
    }
    let bytes = raw.as_bytes();
    if bytes.len() != 10 || !raw.is_ascii() {
        return Err("expected DD/MM/YYYY or YYYY-MM-DD");
    }
    let parts = if bytes[2] == b'/' && bytes[5] == b'/' {
        [&raw[6..10], &raw[3..5], &raw[0..2]]
    } else if bytes[4] == b'-' && bytes[7] == b'-' {
        [&raw[0..4], &raw[5..7], &raw[8..10]]
    } else {
        return Err("expected DD/MM/YYYY or YYYY-MM-DD");
    };
    if !parts.iter().all(|p| p.bytes().all(|b| b.is_ascii_digit())) {
        return Err("non-digit calendar component");
    }
    let year: u32 = parts[0].parse().map_err(|_| "invalid year")?;
    let month: u32 = parts[1].parse().map_err(|_| "invalid month")?;
    let day: u32 = parts[2].parse().map_err(|_| "invalid day")?;
    let leap = year.is_multiple_of(4) && (!year.is_multiple_of(100) || year.is_multiple_of(400));
    let days = match month {
        1 | 3 | 5 | 7 | 8 | 10 | 12 => 31,
        4 | 6 | 9 | 11 => 30,
        2 if leap => 29,
        2 => 28,
        _ => 0,
    };
    if year == 0 || day == 0 || day > days {
        return Err("invalid Gregorian date");
    }
    Ok(format!("{year:04}-{month:02}-{day:02}"))
}

/// Normalized address projection of one accepted row.
#[derive(Debug, Clone, Serialize)]
pub struct NormalizedAddress {
    pub street: String,
    pub number: String,
    pub complement: String,
    pub district: String,
    pub postal_code: String,
}

/// One accepted registry row, serializable as `station-assertion-v2`.
#[derive(Debug, Clone, Serialize)]
pub struct RegistryRow {
    pub schema_version: &'static str,
    pub source: &'static str,
    pub source_key: String,
    pub checksum: String,
    pub simp_ref: String,
    pub authorization_ref: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub legal_name: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub trade_name: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub trade_name_provenance: Option<crate::registry_names::NameProvenance>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub address_facts: Option<crate::registry_addresses::AddressFacts>,
    pub business_name_raw: String,
    pub business_name_normalized: String,
    pub address_raw: String,
    pub address_normalized: NormalizedAddress,
    pub uf: String,
    pub municipality_name_raw: String,
    pub municipality_ibge: String,
    pub brand_raw: String,
    pub published_at: String,
    pub effective_at: String,
    pub brand_linked_at: String,
    pub auth_state: String,
    pub eligibility: String,
    pub auth_evidence: String,
    pub location_quality: String,
    pub latitude: Option<f64>,
    pub longitude: Option<f64>,
    pub crs: String,
    pub supersedes: Option<String>,
}

impl RegistryRow {
    pub fn to_jsonl(&self) -> String {
        serde_json::to_string(self).expect("registry row must serialize")
    }

    /// Checksum of what the row says about the station. The input files that
    /// said it (their hash, edition, reference and rights policy) stay in the
    /// row but not in the checksum: they change whenever any other station
    /// does, and each new checksum is a new copy of the row in the database.
    /// A row without sourced facts keeps the checksum it always had.
    pub fn content_checksum(&self) -> String {
        let mut row = self.clone();
        row.checksum.clear();
        row.supersedes = None;
        if let Some(p) = &mut row.trade_name_provenance {
            p.reference.clear();
            p.edition.clear();
            p.sha256.clear();
        }
        if let Some(p) = row
            .address_facts
            .as_mut()
            .and_then(|f| f.provenance.as_mut())
        {
            p.reference.clear();
            p.edition.clear();
            p.input_sha256.clear();
            p.rights_policy_sha256.clear();
        }
        sha256_hex(row.to_jsonl().as_bytes())
    }
}

/// Parsed registry batch with reconciled counts.
#[derive(Debug)]
/// Parsed registry batch. `accepted` holds unique rows; `duplicates`
/// retains one byte-identical repeat per within-run exact repeat (in
/// repeat order) so emission carries the full accepted+duplicate
/// multiset the manifest accounts for and the Go loader
/// independently re-verifies. Quarantined rows never enter either.
pub struct RegistryBatch {
    pub name_profile: bool,
    pub name_inputs: Vec<crate::registry_names::NameInputPin>,
    pub address_metadata: Option<crate::registry_addresses::AddressMetadata>,
    pub state: RunState,
    pub error_code: String,
    /// Code of the reason that holds the whole file.
    pub refused: Option<&'static str>,
    pub counts: Counts,
    pub accepted: Vec<RegistryRow>,
    pub duplicates: Vec<RegistryRow>,
    pub quarantine: Vec<QuarantineRow>,
}

fn quarantine_row(
    file: &str,
    logical_row: usize,
    reason: &'static str,
    detail: String,
    source_key: Option<String>,
) -> QuarantineRow {
    QuarantineRow {
        schema_version: "station-quarantine-v1",
        source: REGISTRY_SOURCE,
        row_locator: format!("{file}:{logical_row}"),
        reason,
        detail,
        source_key,
    }
}

fn held_by_header(
    file: &str,
    named: bool,
    refused: crate::registry_layout::Refused,
) -> RegistryBatch {
    RegistryBatch {
        name_profile: named,
        name_inputs: Vec::new(),
        address_metadata: None,
        state: RunState::Quarantined,
        error_code: "header_mismatch".to_string(),
        refused: Some(refused.code),
        counts: Counts::default(),
        accepted: Vec::new(),
        duplicates: Vec::new(),
        quarantine: vec![QuarantineRow {
            schema_version: "station-quarantine-v1",
            source: REGISTRY_SOURCE,
            row_locator: format!("{file}:header"),
            reason: reason::HEADER_MISMATCH,
            detail: format!("{} {:?}; run quarantined", refused.code, refused.columns),
            source_key: None,
        }],
    }
}

/// Parse one raw registry snapshot. `file` names the input for row
/// locators only; bytes are never read from disk here.
pub fn parse_registry(
    file: &str,
    raw: Vec<u8>,
    limits: &Limits,
    aliases: &AliasTable,
) -> Result<RegistryBatch, RegistryError> {
    parse_registry_profile(file, raw, limits, aliases, false)
}

/// Opt-in v3 parsing preserves the untrimmed legal name without changing v2.
pub fn parse_registry_named(
    file: &str,
    raw: Vec<u8>,
    limits: &Limits,
    aliases: &AliasTable,
) -> Result<RegistryBatch, RegistryError> {
    parse_registry_profile(file, raw, limits, aliases, true)
}

fn parse_registry_profile(
    file: &str,
    raw: Vec<u8>,
    limits: &Limits,
    aliases: &AliasTable,
    named: bool,
) -> Result<RegistryBatch, RegistryError> {
    if raw.len() as u64 > limits.max_bytes {
        return Err(RegistryError::Oversize);
    }
    let text = crate::registry_layout::decode(&raw).ok_or(RegistryError::Encoding)?;
    // Framing rule: a complete snapshot ends with a record terminator.
    // A cut mid-row or mid-quote is otherwise indistinguishable from a
    // shorter valid file here; residual boundary cuts are caught later by
    // manifest row counts in the Go-owned loader (RST-05).
    if !text.ends_with('\n') {
        return Err(RegistryError::Truncated(
            "missing final record terminator; truncated snapshot".to_string(),
        ));
    }

    let layout = match crate::registry_layout::header(&text) {
        Ok(layout) => layout,
        Err(refused) => return Ok(held_by_header(file, named, refused)),
    };
    let index = layout.index;
    let mut reader = csv::ReaderBuilder::new()
        .delimiter(layout.separator)
        .flexible(true)
        .from_reader(text.as_bytes());
    let width = reader
        .headers()
        .map_err(|err| RegistryError::Truncated(err.to_string()))?
        .len();
    let at = |record: &csv::StringRecord, wanted: &str| -> String {
        record.get(index[wanted]).unwrap_or("").trim().to_string()
    };

    let mut counts = Counts::default();
    let mut accepted: Vec<RegistryRow> = Vec::new();
    let mut lines: Vec<usize> = Vec::new(); // logical row of each accepted one
    let mut quarantine = Vec::new();
    let mut seen: HashSet<String> = HashSet::new();
    // Checksum and logical row of exact repeats, in repeat order; resolved to
    // byte-identical accepted twins after succession linking so the
    // emitted multiset stays order-independent.
    let mut repeats: Vec<(String, usize)> = Vec::new();

    for (offset, next) in reader.records().enumerate() {
        // Logical record number: the header is record 1.
        let logical_row = offset + 2;
        if counts.input >= limits.max_rows {
            return Err(RegistryError::RowCap);
        }
        counts.input += 1;
        let record = next.map_err(|err| RegistryError::Truncated(err.to_string()))?;
        if record.len() != width {
            counts.quarantined += 1;
            quarantine.push(quarantine_row(
                file,
                logical_row,
                reason::INVALID_FIELD,
                format!("expected {width} fields, received {}", record.len()),
                None,
            ));
            continue;
        }
        // A quote that is never closed takes the next lines into its cell, and the
        // cells after it are of another station. A name or an address may go over
        // the end of its line, but it has not the separators of a whole one. A
        // database takes no zero byte.
        let separator = char::from(layout.separator);
        if record.iter().any(|cell| {
            cell.contains('\0')
                || cell.contains(['\n', '\r']) && cell.matches(separator).count() + 1 >= width
        }) {
            counts.quarantined += 1;
            quarantine.push(quarantine_row(
                file,
                logical_row,
                reason::INVALID_FIELD,
                "a cell with the line of another station or a zero byte".to_string(),
                None,
            ));
            continue;
        }
        let fields: Vec<String> = RAW_HEADER
            .iter()
            .map(|wanted| at(&record, wanted))
            .collect();
        if let Some(oversize) = RAW_HEADER
            .iter()
            .zip(&fields)
            .find(|(_, value)| value.len() > limits.max_field_bytes)
        {
            counts.quarantined += 1;
            quarantine.push(quarantine_row(
                file,
                logical_row,
                reason::RECORD_TOO_LARGE,
                format!(
                    "field {} exceeds {} bytes",
                    oversize.0, limits.max_field_bytes
                ),
                None,
            ));
            continue;
        }
        // Positions follow RAW_HEADER order.
        let simp = fields[0].clone();
        let authorization_ref = fields[1].clone();
        let published = fields[2].clone();
        let business = fields[3].clone();
        let legal_raw = record.get(index["RAZAOSOCIAL"]).unwrap_or("").to_string();
        let cnpj_raw = fields[4].clone();
        let address_raw = fields[5].clone();
        let complement = fields[6].clone();
        let district = fields[7].clone();
        let postal = fields[8].clone();
        let uf_raw = fields[9].clone();
        let municipality_raw = fields[10].clone();
        let brand = fields[11].clone();
        let effective = fields[12].clone();

        let cnpj = match normalize_cnpj(&cnpj_raw) {
            Ok(cnpj) => cnpj,
            Err(_) => {
                counts.quarantined += 1;
                quarantine.push(quarantine_row(
                    file,
                    logical_row,
                    reason::INVALID_CNPJ,
                    "identifier fails checksum vector".to_string(),
                    None,
                ));
                continue;
            }
        };
        if business.is_empty() {
            counts.quarantined += 1;
            quarantine.push(quarantine_row(
                file,
                logical_row,
                reason::INVALID_FIELD,
                "empty business name".to_string(),
                Some(cnpj),
            ));
            continue;
        }
        let uf = uf_raw.to_uppercase();
        if uf.len() != 2 {
            counts.quarantined += 1;
            quarantine.push(quarantine_row(
                file,
                logical_row,
                reason::INVALID_FIELD,
                format!("malformed UF {uf_raw:?}"),
                Some(cnpj),
            ));
            continue;
        }
        // The reference has the names with a hyphen or an apostrophe also with a
        // space there, so a file that writes the other way finds them.
        let city = aliases
            .resolve(&municipality_raw, &uf)
            .or_else(|error| match error {
                MunicipalityError::Unknown => {
                    aliases.resolve(&municipality_raw.replace(['-', '\'', '’', '`'], " "), &uf)
                }
                MunicipalityError::Ambiguous => Err(error),
            });
        let ibge = match city {
            Ok(ibge) => ibge,
            Err(MunicipalityError::Unknown) => {
                counts.quarantined += 1;
                quarantine.push(quarantine_row(
                    file,
                    logical_row,
                    reason::UNKNOWN_CITY,
                    format!("municipality {municipality_raw:?} has no reference entry"),
                    Some(cnpj),
                ));
                continue;
            }
            Err(MunicipalityError::Ambiguous) => {
                counts.quarantined += 1;
                quarantine.push(quarantine_row(
                    file,
                    logical_row,
                    reason::AMBIGUOUS_MUNICIPALITY,
                    format!("municipality {municipality_raw:?} matches several codes"),
                    Some(cnpj),
                ));
                continue;
            }
        };
        let published = match normalize_calendar_date(&published) {
            Ok(value) => value,
            Err(detail) => {
                counts.quarantined += 1;
                quarantine.push(quarantine_row(
                    file,
                    logical_row,
                    reason::INVALID_FIELD,
                    format!("DATAPUBLICACAO: {detail}"),
                    Some(cnpj),
                ));
                continue;
            }
        };
        let effective = match normalize_calendar_date(&effective) {
            Ok(value) => value,
            Err(detail) => {
                counts.quarantined += 1;
                quarantine.push(quarantine_row(
                    file,
                    logical_row,
                    reason::INVALID_FIELD,
                    format!("DATAVINCULACAO: {detail}"),
                    Some(cnpj),
                ));
                continue;
            }
        };
        let checksum = row_checksum(&[
            &cnpj,
            &simp,
            &authorization_ref,
            &business,
            &address_raw,
            &complement,
            &district,
            &postal,
            &uf,
            &municipality_raw,
            &brand,
            &published,
            &effective,
        ]);
        let checksum = if named {
            sha256_hex(
                serde_json::to_string(&("station-assertion-v3-base", &checksum, &legal_raw))
                    .expect("name checksum")
                    .as_bytes(),
            )
        } else {
            checksum
        };
        if !seen.insert(checksum.clone()) {
            counts.duplicates += 1;
            repeats.push((checksum, logical_row));
            continue;
        }
        let (street, number) = split_street_number(&address_raw);
        counts.accepted += 1;
        lines.push(logical_row);
        accepted.push(RegistryRow {
            schema_version: if named {
                "station-assertion-v3"
            } else {
                "station-assertion-v2"
            },
            legal_name: named.then_some(legal_raw),
            trade_name: named.then(String::new),
            trade_name_provenance: None,
            address_facts: None,
            source: REGISTRY_SOURCE,
            source_key: cnpj,
            checksum,
            simp_ref: simp,
            authorization_ref,
            business_name_raw: business.clone(),
            business_name_normalized: collapse_whitespace(&business),
            address_raw,
            address_normalized: NormalizedAddress {
                street,
                number,
                complement,
                district,
                postal_code: postal,
            },
            uf,
            municipality_name_raw: municipality_raw,
            municipality_ibge: ibge,
            brand_raw: brand,
            published_at: published.clone(),
            effective_at: published.clone(),
            brand_linked_at: effective,
            auth_state: "unknown".to_string(),
            eligibility: "pending".to_string(),
            auth_evidence: format!(
                "operating-membership {} snapshot; not an authorization grant",
                if published.is_empty() {
                    "unknown"
                } else {
                    &published
                }
            ),
            location_quality: "unknown".to_string(),
            latitude: None,
            longitude: None,
            crs: String::new(),
            supersedes: None,
        });
    }

    // Succession: same establishment, several snapshots. The newest
    // publication wins the projection; older evidence stays accepted as
    // history linked to its superseding checksum, never overwritten. Two
    // different rows of the newest day do not say which one is right, so every
    // row of that establishment is set aside.
    let mut by_cnpj: HashMap<String, Vec<usize>> = HashMap::new();
    for (position, row) in accepted.iter().enumerate() {
        by_cnpj
            .entry(row.source_key.clone())
            .or_default()
            .push(position);
    }
    let mut uncertain: HashSet<usize> = HashSet::new();
    for positions in by_cnpj.values_mut().filter(|rows| rows.len() > 1) {
        positions.sort_by(|a, b| accepted[*a].published_at.cmp(&accepted[*b].published_at));
        let newest = positions[positions.len() - 1];
        if accepted[positions[positions.len() - 2]].published_at == accepted[newest].published_at {
            uncertain.extend(positions.iter());
            continue;
        }
        let newest = accepted[newest].checksum.clone();
        for position in &positions[..positions.len() - 1] {
            accepted[*position].supersedes = Some(newest.clone());
        }
    }
    if !uncertain.is_empty() {
        let mut kept = Vec::with_capacity(accepted.len());
        let mut aside: HashMap<String, String> = HashMap::new(); // checksum to CNPJ
        let mut rows = Vec::new();
        for (position, row) in accepted.into_iter().enumerate() {
            if uncertain.contains(&position) {
                rows.push((lines[position], row.source_key.clone()));
                aside.insert(row.checksum, row.source_key);
            } else {
                kept.push(row);
            }
        }
        accepted = kept;
        repeats.retain(|(checksum, logical_row)| match aside.get(checksum) {
            Some(cnpj) => {
                rows.push((*logical_row, cnpj.clone()));
                false
            }
            None => true,
        });
        counts.accepted = accepted.len();
        counts.duplicates = repeats.len();
        counts.quarantined += rows.len();
        for (logical_row, cnpj) in rows {
            quarantine.push(quarantine_row(
                file,
                logical_row,
                reason::OLDER_CONFLICTING_EVIDENCE,
                "the establishment has different rows of its newest day".to_string(),
                Some(cnpj),
            ));
        }
    }

    // Deterministic output order, independent of input order.
    accepted.sort_by(|a, b| {
        a.source_key
            .cmp(&b.source_key)
            .then_with(|| a.checksum.cmp(&b.checksum))
    });

    // Resolve repeats to their accepted twins (post-link, so twins
    // carry identical succession links and the multiset is
    // order-independent).
    let mut by_checksum: HashMap<&str, &RegistryRow> = HashMap::new();
    for row in &accepted {
        by_checksum.entry(row.checksum.as_str()).or_insert(row);
    }
    let mut duplicates = Vec::with_capacity(repeats.len());
    for (checksum, _) in &repeats {
        duplicates.push(
            (*by_checksum
                .get(checksum.as_str())
                .expect("duplicate checksum was accepted"))
            .clone(),
        );
    }

    Ok(RegistryBatch {
        name_profile: named,
        name_inputs: Vec::new(),
        address_metadata: None,
        state: RunState::Complete,
        error_code: String::new(),
        refused: None,
        counts,
        accepted,
        duplicates,
        quarantine,
    })
}
