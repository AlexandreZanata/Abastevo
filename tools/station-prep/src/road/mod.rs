//! Road costs: tolls, freight floor, fuel economy, home energy, motor oils
//! and roadside help, prepared from public sources into one reviewed
//! snapshot (`docs/product/road-costs.md`).
//!
//! Everything here is offline and deterministic: the same input bytes give
//! the same output bytes. Money is integer centavos; a value that a source
//! does not publish stays `None` and is never replaced by a guess.

pub mod energy;
pub mod freight;
pub mod fuel_economy;
pub mod geo;
pub mod graph;
pub mod motor_oil;
pub mod network;
pub mod operators;
pub mod tariffs;
pub mod text;
pub mod tolls;

/// Refusal of a road-costs source: the profile changed or a bound failed.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RoadError(pub String);

impl std::fmt::Display for RoadError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(formatter, "road costs: {}", self.0)
    }
}

impl std::error::Error for RoadError {}

pub(crate) fn refuse<T>(detail: impl Into<String>) -> Result<T, RoadError> {
    Err(RoadError(detail.into()))
}
