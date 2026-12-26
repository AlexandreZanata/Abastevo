//! Form of the ANP station registry file: encoding, separator and names of the
//! columns. The names are in `contracts/testdata/anp-source`, and the Go
//! supervisor of the daily refresh reads the same table.

use crate::municipality::normalize_name;
use serde::Deserialize;
use std::borrow::Cow;
use std::collections::HashMap;

const LAYOUT: &str = include_str!("../../../contracts/testdata/anp-source/layout-registry-v1.json");

/// Codes of the reasons that hold the file, as in `contracts/testdata/anp-source`.
pub const UNREADABLE: &str = "unreadable-csv";
pub const MISSING_COLUMN: &str = "missing-column";
pub const AMBIGUOUS_COLUMN: &str = "ambiguous-column";

#[derive(Deserialize)]
struct Layout {
    separators: Vec<char>,
    columns: Vec<Column>,
}

#[derive(Deserialize)]
struct Column {
    key: String,
    names: Vec<String>,
}

/// Where each needed column is.
#[derive(Debug)]
pub struct Header {
    pub separator: u8,
    pub index: HashMap<String, usize>,
}

/// A header that holds the file, with the columns that are wrong.
#[derive(Debug)]
pub struct Refused {
    pub code: &'static str,
    pub columns: Vec<String>,
}

/// Text of the file. Without valid UTF-8 it is Windows-1252, unless a part of it
/// is UTF-8: a file that mixes both has no certain reading.
pub fn decode(raw: &[u8]) -> Option<Cow<'_, str>> {
    let raw = raw.strip_prefix(b"\xEF\xBB\xBF").unwrap_or(raw);
    if let Ok(text) = std::str::from_utf8(raw) {
        return Some(Cow::Borrowed(text));
    }
    if raw.utf8_chunks().any(|chunk| !chunk.valid().is_ascii()) {
        return None;
    }
    raw.iter()
        .map(|byte| windows_1252(*byte))
        .collect::<Option<String>>()
        .map(Cow::Owned)
}

fn windows_1252(byte: u8) -> Option<char> {
    const HIGH: [char; 32] = [
        '€', '\0', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '\0', 'Ž', '\0', '\0',
        '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '\0', 'ž', 'Ÿ',
    ];
    match byte {
        0x80..=0x9F => Some(HIGH[usize::from(byte - 0x80)]).filter(|c| *c != '\0'),
        _ => Some(char::from(byte)),
    }
}

/// Finds the columns by name with the separator that gives the most of them.
pub fn header(text: &str) -> Result<Header, Refused> {
    let layout: Layout = serde_json::from_str(LAYOUT).expect("checked registry layout");
    let mut best: (usize, u8, Vec<String>) = (0, b';', Vec::new());
    for separator in &layout.separators {
        let separator = u8::try_from(*separator).expect("checked registry separator");
        let mut reader = csv::ReaderBuilder::new()
            .delimiter(separator)
            .from_reader(text.as_bytes());
        let Ok(names) = reader.headers() else {
            continue;
        };
        let names: Vec<String> = names.iter().map(normalize_name).collect();
        let known = layout
            .columns
            .iter()
            .filter(|column| names.iter().any(|name| column.names.contains(name)))
            .count();
        if known > best.0 {
            best = (known, separator, names);
        }
    }
    let (known, separator, names) = best;
    if known == 0 {
        return Err(Refused {
            code: UNREADABLE,
            columns: Vec::new(),
        });
    }
    let mut index = HashMap::new();
    let (mut missing, mut twice) = (Vec::new(), Vec::new());
    for column in layout.columns {
        let mut at = names
            .iter()
            .enumerate()
            .filter(|(_, name)| column.names.contains(name))
            .map(|(at, _)| at);
        match (at.next(), at.next()) {
            (Some(at), None) => {
                index.insert(column.key, at);
            }
            (None, _) => missing.push(column.key),
            _ => twice.push(column.key),
        }
    }
    if !missing.is_empty() {
        return Err(Refused {
            code: MISSING_COLUMN,
            columns: missing,
        });
    }
    if !twice.is_empty() {
        return Err(Refused {
            code: AMBIGUOUS_COLUMN,
            columns: twice,
        });
    }
    Ok(Header { separator, index })
}
