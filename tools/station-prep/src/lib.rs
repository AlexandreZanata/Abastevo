//! `station-prep`: offline preparation of official fuel-station records
//! into validated, deterministic batches for the Go-owned staging loader.
//!
//! RST-02 implements the pure local-file parser only: delimited
//! streaming CSV to typed rows with bounded memory, UTF-8/BOM handling,
//! header matching by known names, full CNPJ text validation (numeric and
//! alphanumeric vectors, leading zeroes preserved) and municipality
//! resolution through a versioned alias table. Every input row is
//! accepted, counted as a within-run duplicate, or quarantined with a
//! typed reason and a stable row locator; the counts always reconcile.
//! Transport failures (oversize, row cap, truncation, bad encoding)
//! return `Err` with no partial output. There is no network, no database
//! and no automatic promotion of coordinate candidates.

pub mod anp_prices;
pub mod anp_registry;
pub mod anp_validation;
pub mod cnpj;
pub mod datasets;
pub mod deflate;
pub mod enforcement;
pub mod enforcement_xlsx;
pub mod ev_contract;
pub mod ev_geography;
pub mod ev_ocm;
pub mod ev_output;
pub mod ev_pbe;
pub mod ev_tariff;
pub mod join;
pub mod location_review;
pub mod map_contract;
pub mod municipality;
pub mod national_coverage;
pub mod national_match;
pub mod open_geocode;
pub mod osm_reference;
pub mod output;
pub mod pmqc;
pub mod quality;
pub mod registry;
pub mod registry_addresses;
pub mod registry_layout;
pub mod registry_names;
pub mod replay;
pub mod road;
pub mod sanction;
pub mod sanction_anp;
pub mod sanction_history;
pub mod station_addresses;
pub mod types;
pub mod xlsx;
pub mod xml;
pub mod zip;

pub use cnpj::{normalize_cnpj, InvalidCnpj};
pub use datasets::{
    alias_table_json, delta_edition, generate, ibge_for, representative_profile, request_trace,
    stratum, stress_100k_profile, stress_1m_profile, tiny_profile, CityWeight, DatasetOracle,
    DatasetProfile, DeltaEdition, GeneratedDataset, RequestTrace, StrataSummary, SyntheticLocation,
    TraceDistribution, DATASETS_VERSION, EMPTY_CITIES, UNIVERSE_CITIES,
};
pub use enforcement::{
    parse_enforcement, EnforcementAction, EnforcementBatch, EnforcementError, ENFORCEMENT_SOURCE,
};
pub use enforcement_xlsx::{
    parse_enforcement_xlsx, EnforcementCensus, EnforcementSourceRecord, EnforcementXlsxError,
    EnforcementXlsxRun, ENFORCEMENT_XLSX_HEADERS, ENFORCEMENT_XLSX_PROFILE,
    ENFORCEMENT_XLSX_SOURCE, ENFORCEMENT_XLSX_WIDTH,
};
pub use join::{join_candidates, JoinedBatch, JoinedCandidate, MatchState};
pub use municipality::{AliasError, AliasTable, MunicipalityError};
pub use output::{
    emit_run, emit_to_directory, write_outputs, EmitOptions, EmittedRun, Manifest, ManifestCounts,
    SourceMeta, ASSERTIONS_FILE, CANDIDATES_FILE, MANIFEST_FILE, PARSER_VERSION, POLICY_VERSION,
    QUARANTINE_FILE,
};
pub use pmqc::{parse_pmqc, PmqcBatch, PmqcCandidate, PmqcError};
pub use quality::{parse_quality_assays, QualityAssay, QualityBatch, QualityError, QUALITY_SOURCE};
pub use registry::{parse_registry, RegistryBatch, RegistryError, RegistryRow};
pub use replay::{replay_decision, ReplayDecision};
pub use sanction::{
    parse_sanctions, SanctionBatch, SanctionError, SanctionSnapshot, SANCTION_SOURCE,
};
pub use types::{Counts, Limits, QuarantineRow, RunState};

pub mod osm_national;

pub mod ev_sockets;

pub mod ev_sites;

pub mod ev_osm_sites;

pub mod ev_site_preparation;

pub mod ev_hierarchy;

pub mod ev_conflation;

pub mod ev_conflation_preparation;

/// Per-generation attribution and source rights.
pub mod ev_rights;

/// Local rights and derived database offer bundle.
pub mod ev_rights_bundle;
