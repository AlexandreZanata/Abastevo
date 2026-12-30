use super::{calendar, Error, Failure, Kind, Result};
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use sha2::{Digest, Sha256};
use station_prep::{
    xlsx::{read_shared_strings, SheetRows},
    zip::{ZipArchive, ZipLimits},
};
use std::{
    collections::HashSet,
    fs::File,
    io::{Read, Seek},
    path::PathBuf,
};

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Inputs {
    version: u8,
    pub month: String,
    pub months: Vec<String>,
    pub sources: Vec<Source>,
}

#[derive(Deserialize, Serialize)]
#[serde(deny_unknown_fields, rename_all = "camelCase")]
pub struct Source {
    pub kind: Kind,
    pub month: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub id: Option<String>,
    pub url: String,
    pub sha256: String,
    #[serde(skip_serializing)]
    pub path: PathBuf,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub obtained_at: Option<String>,
}

impl Inputs {
    pub fn validate(&self) -> std::result::Result<(), Failure> {
        if self.version != 1 || self.months != calendar(&self.month)? {
            return Err(Error::InvalidInput.into());
        }
        let mut seen = HashSet::new();
        for source in &self.sources {
            if !self.months.contains(&source.month) || source.kind == Kind::Inputs {
                return Err(Error::InvalidInput.into());
            }
            if !seen.insert((&source.month, source.kind)) {
                return Err(source.failure(Error::Duplicate));
            }
            if matches!(source.kind, Kind::Models | Kind::ModelsControl)
                && source.month != self.month
            {
                return Err(source.failure(Error::InvalidInput));
            }
            source.validate().map_err(|e| source.failure(e))?;
        }
        for month in &self.months {
            let city = seen.contains(&(month, Kind::City));
            let state = seen.contains(&(month, Kind::State));
            if city != state || (month == &self.month && !city) {
                return Err(Error::InvalidInput.into());
            }
        }
        self.get(&self.month, Kind::Models)?;
        self.get(&self.month, Kind::ModelsControl)?;
        Ok(())
    }

    pub fn get(&self, month: &str, kind: Kind) -> Result<&Source> {
        self.sources
            .iter()
            .find(|s| s.month == month && s.kind == kind)
            .ok_or(Error::InvalidInput)
    }
}

impl Source {
    pub fn failure(&self, error: Error) -> Failure {
        Failure {
            error,
            kind: self.kind,
            month: self.month.clone(),
        }
    }

    fn validate(&self) -> Result<()> {
        if !self.path.is_absolute()
            || self.url.contains("..")
            || self.url.contains(['?', '#', '\\'])
            || self.url.chars().any(char::is_control)
            || self
                .id
                .as_ref()
                .is_some_and(|s| s.is_empty() || s.len() > 200 || s.chars().any(char::is_control))
            || (self.kind == Kind::ModelsControl) != self.id.is_none()
        {
            return Err(Error::InvalidInput);
        }
        let prefix = if self.kind == Kind::Models {
            "https://dados.transportes.gov.br/dataset/12686da0-3d71-4499-b432-d270f785c907/resource/"
        } else {
            "https://www.gov.br/transportes/"
        };
        if !self.url.starts_with(prefix) {
            return Err(Error::InvalidInput);
        }
        if self.sha256.len() != 64
            || !self
                .sha256
                .bytes()
                .all(|b| b.is_ascii_hexdigit() && !b.is_ascii_uppercase())
        {
            return Err(Error::InvalidDigest);
        }
        Ok(())
    }

    pub fn metadata(&self, rows: usize, total: u64) -> Value {
        let mut entry = json!(self);
        entry["rows"] = json!(rows);
        entry["total"] = json!(total);
        entry["rejected"] = json!(0);
        entry
    }

    // Hash and parse through the same file descriptor. Each cache object
    // is immutable and addressed by its SHA-256.
    pub fn verified(&self, limit: u64) -> Result<File> {
        let mut file = File::open(&self.path).map_err(|_| Error::Io)?;
        let stat = file.metadata().map_err(|_| Error::Io)?;
        if !stat.is_file() || stat.len() > limit {
            return Err(Error::InvalidInput);
        }
        let mut hash = Sha256::new();
        let size =
            std::io::copy(&mut (&mut file).take(limit + 1), &mut hash).map_err(|_| Error::Io)?;
        if stat.len() != size || format!("{:x}", hash.finalize()) != self.sha256 {
            return Err(Error::InvalidDigest);
        }
        file.rewind().map_err(|_| Error::Io)?;
        Ok(file)
    }

    pub fn worksheet(&self, mut visit: impl FnMut(Vec<String>) -> Result<()>) -> Result<()> {
        let max = 4 << 20;
        let mut raw = Vec::new();
        self.verified(max)?
            .take(max + 1)
            .read_to_end(&mut raw)
            .map_err(|_| Error::Io)?;
        let zip = ZipArchive::open(
            raw,
            ZipLimits {
                max_members: 128,
                max_expanded_bytes: 16 << 20,
                max_member_bytes: 16 << 20,
                ..Default::default()
            },
        )
        .map_err(|_| Error::InvalidArchive)?;
        let mut sheets = zip.entries().iter().filter(|entry| {
            entry
                .name
                .strip_prefix("xl/worksheets/")
                .is_some_and(|n| !n.contains('/') && n.ends_with(".xml"))
        });
        let sheet = sheets.next().ok_or(Error::InvalidSchema)?;
        if sheets.next().is_some() {
            return Err(Error::InvalidSchema);
        }
        let strings = read_shared_strings(&zip).map_err(|_| Error::InvalidArchive)?;
        let rows = SheetRows::new(&zip, &sheet.name, &strings, 26)
            .map_err(|_| Error::InvalidSchema)?
            .strict_cells();
        let mut previous = 0;
        for row in rows {
            let row = row.map_err(|_| Error::InvalidSchema)?;
            if row.number <= previous {
                return Err(Error::Duplicate);
            }
            previous = row.number;
            let mut cells = row.cells;
            for cell in &mut cells {
                if cell.len() != cell.trim().len() {
                    *cell = cell.trim().to_owned();
                }
            }
            if cells.iter().any(|v| !v.is_empty()) {
                visit(cells)?;
            }
        }
        Ok(())
    }
}
