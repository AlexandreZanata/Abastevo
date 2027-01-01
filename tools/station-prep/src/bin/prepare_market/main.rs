//! Offline validation and aggregation of Senatran fleet and RENAVAM tables.
//! See docs/product/market-rust.md for the manifest and release boundary.

mod archive;
mod fleet;
mod geography;
mod models;
mod source;
#[cfg(test)]
mod tests;

use geography::Geography;
use serde::{Deserialize, Serialize};
use source::{Inputs, Source};
use std::fs::{self, File};
use std::io::{self, BufWriter, Read, Write};
use std::path::{Path, PathBuf};
use std::process::ExitCode;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
enum Error {
    InvalidInput,
    InvalidSchema,
    InvalidDigest,
    InvalidLocation,
    InvalidCount,
    InvalidArchive,
    Duplicate,
    Mismatch,
    MissingPlace,
    UnexpectedTitle,
    RepeatedMonth,
    SuddenZero,
    OutputExists,
    Io,
}

type Result<T> = std::result::Result<T, Error>;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "kebab-case")]
enum Kind {
    Inputs,
    City,
    State,
    Models,
    ModelsControl,
}

// Only a validated date and a fixed source class may appear on stderr.
#[derive(Debug, Serialize)]
struct Failure {
    error: Error,
    month: String,
    kind: Kind,
}

impl From<Error> for Failure {
    fn from(error: Error) -> Self {
        Failure {
            error,
            month: String::new(),
            kind: Kind::Inputs,
        }
    }
}

fn calendar(end: &str) -> Result<Vec<String>> {
    if end.len() != 7
        || end.as_bytes()[4] != b'-'
        || !end
            .bytes()
            .enumerate()
            .all(|(i, b)| i == 4 || b.is_ascii_digit())
    {
        return Err(Error::InvalidInput);
    }
    let year: usize = end[..4].parse().map_err(|_| Error::InvalidInput)?;
    let month: usize = end[5..].parse().map_err(|_| Error::InvalidInput)?;
    if year < 2 || !(1..=12).contains(&month) {
        return Err(Error::InvalidInput);
    }
    let last = year * 12 + month - 1;
    Ok((last - 12..=last)
        .map(|n| format!("{:04}-{:02}", n / 12, n % 12 + 1))
        .collect())
}

fn count(text: &str) -> Result<u64> {
    if text.is_empty() || text.len() > 12 || !text.as_bytes().iter().all(u8::is_ascii_digit) {
        return Err(Error::InvalidCount);
    }
    text.parse().map_err(|_| Error::InvalidCount)
}

fn arguments() -> Result<(PathBuf, PathBuf)> {
    let mut inputs = None;
    let mut output = None;
    let mut args = std::env::args_os().skip(1);
    while let Some(flag) = args.next() {
        let value = args.next().ok_or(Error::InvalidInput)?;
        match flag.to_str() {
            Some("--inputs") if inputs.is_none() => inputs = Some(PathBuf::from(value)),
            Some("--output") if output.is_none() => output = Some(PathBuf::from(value)),
            _ => return Err(Error::InvalidInput),
        }
    }
    Ok((
        inputs.ok_or(Error::InvalidInput)?,
        output.ok_or(Error::InvalidInput)?,
    ))
}

fn create(path: &Path) -> Result<File> {
    File::create_new(path).map_err(|e| match e.kind() {
        io::ErrorKind::AlreadyExists => Error::OutputExists,
        _ => Error::Io,
    })
}

fn write(file: File, data: &impl Serialize) -> Result<()> {
    let mut writer = BufWriter::new(file);
    serde_json::to_writer(&mut writer, data).map_err(|_| Error::Io)?;
    writer.flush().map_err(|_| Error::Io)
}

fn run(path: &Path, output: &Path) -> std::result::Result<(), Failure> {
    let mut bytes = vec![];
    let max = 256 << 10;
    File::open(path)
        .and_then(|f| f.take(max + 1).read_to_end(&mut bytes))
        .map_err(|_| Error::Io)?;
    if bytes.len() > max as usize {
        return Err(Error::InvalidInput.into());
    }
    let inputs: Inputs = serde_json::from_slice(&bytes).map_err(|_| Error::InvalidInput)?;
    inputs.validate()?;
    let fleet_path = output.join("fleet.json");
    let models_path = output.join("models.json");
    if fleet_path.exists() || models_path.exists() {
        return Err(Error::OutputExists.into());
    }
    let geo = Geography::new()?;
    let fleet = fleet::prepare(&inputs, &geo)?;
    let models = models::prepare(&inputs, &geo, &fleet)?;

    // These files belong to a fresh, private candidate directory. Never
    // reopen or replace an existing file, even on a concurrent invocation.
    fs::create_dir_all(output).map_err(|_| Error::Io)?;
    let first = create(&fleet_path)?;
    let second = create(&models_path).inspect_err(|_| {
        let _ = fs::remove_file(&fleet_path);
    })?;
    write(first, &fleet)
        .and_then(|_| write(second, &models))
        .inspect_err(|_| {
            let _ = fs::remove_file(&fleet_path);
            let _ = fs::remove_file(&models_path);
        })?;
    Ok(())
}

fn main() -> ExitCode {
    match arguments()
        .map_err(Failure::from)
        .and_then(|(inputs, output)| run(&inputs, &output))
    {
        Ok(()) => ExitCode::SUCCESS,
        Err(problem) => {
            eprintln!("{}", serde_json::json!(problem));
            ExitCode::FAILURE
        }
    }
}
