//! Shared text helpers: decoding, folding, Brazilian numbers and HTML tables.
use crate::municipality::normalize_name;

/// Decode UTF-8 (with or without BOM), falling back to ISO-8859-1.
pub fn decode(raw: &[u8]) -> String {
    let body = raw.strip_prefix(b"\xEF\xBB\xBF").unwrap_or(raw);
    match std::str::from_utf8(body) {
        Ok(text) => text.to_string(),
        Err(_) => body.iter().map(|byte| *byte as char).collect(),
    }
}

/// Uppercase, accent-free, single-spaced form used for matching only.
pub fn fold(raw: &str) -> String {
    normalize_name(raw)
        .chars()
        .map(|c| if c.is_alphanumeric() { c } else { ' ' })
        .collect::<String>()
        .split_whitespace()
        .collect::<Vec<_>>()
        .join(" ")
}

/// Stable lowercase identifier of a name.
pub fn slug(raw: &str) -> String {
    fold(raw).to_lowercase().replace(' ', "-")
}

pub fn squeeze(raw: &str) -> String {
    raw.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// Parse `1.067,06` (or `,00`) into an integer scaled by `10^digits`. Extra
/// fraction digits must be zero, so no value is silently rounded.
pub fn br_decimal(raw: &str, digits: usize) -> Option<i64> {
    let clean = raw.trim().trim_start_matches("R$").trim().replace('.', "");
    let (whole, fraction) = clean.split_once(',').unwrap_or((clean.as_str(), ""));
    scaled(whole, fraction, digits)
}

/// Parse `18.40` into an integer scaled by `10^digits`.
pub fn dot_decimal(raw: &str, digits: usize) -> Option<i64> {
    let clean = raw.trim();
    let (whole, fraction) = clean.split_once('.').unwrap_or((clean, ""));
    scaled(whole, fraction, digits)
}

fn scaled(whole: &str, fraction: &str, digits: usize) -> Option<i64> {
    if whole.is_empty() && fraction.is_empty() {
        return None;
    }
    if !whole
        .chars()
        .chain(fraction.chars())
        .all(|c| c.is_ascii_digit())
        || whole.len() > 9
    {
        return None;
    }
    let (kept, extra) = fraction.split_at(fraction.len().min(digits));
    if extra.chars().any(|c| c != '0') {
        return None;
    }
    let mut text = String::from(if whole.is_empty() { "0" } else { whole });
    text.push_str(kept);
    text.extend(std::iter::repeat_n('0', digits - kept.len()));
    text.parse().ok()
}

/// `DD/MM/YYYY` to `YYYY-MM-DD`.
pub fn iso_date(raw: &str) -> Option<String> {
    let parts: Vec<&str> = raw.trim().split('/').collect();
    let [day, month, year] = parts[..] else {
        return None;
    };
    if day.len() > 2 || month.len() > 2 || year.len() != 4 {
        return None;
    }
    let (d, m, y): (u32, u32, u32) = (day.parse().ok()?, month.parse().ok()?, year.parse().ok()?);
    if !(1..=31).contains(&d) || !(1..=12).contains(&m) || !(1990..=2100).contains(&y) {
        return None;
    }
    Some(format!("{y:04}-{m:02}-{d:02}"))
}

/// Whole months from `from` to `to` (`YYYY-MM-DD`), negative when reversed.
pub fn months_between(from: &str, to: &str) -> Option<i32> {
    let read = |date: &str| -> Option<(i32, i32, i32)> {
        let mut parts = date.split('-').map(|part| part.parse::<i32>().ok());
        Some((parts.next()??, parts.next()??, parts.next()??))
    };
    let ((fy, fm, fd), (ty, tm, td)) = (read(from)?, read(to)?);
    let months = (ty - fy) * 12 + tm - fm;
    Some(if td < fd { months - 1 } else { months })
}

/// Rows of cells for every table in an HTML page, tags stripped.
pub fn html_tables(page: &str) -> Vec<Vec<Vec<String>>> {
    let lower = page.to_ascii_lowercase();
    let mut tables = Vec::new();
    let mut cursor = 0;
    while let Some(start) = find_tag(&lower, "table", cursor) {
        let end = lower[start..]
            .find("</table")
            .map_or(page.len(), |at| start + at);
        tables.push(table_rows(&page[start..end], &lower[start..end]));
        cursor = end;
        if cursor >= page.len() {
            break;
        }
    }
    tables
}

fn find_tag(lower: &str, name: &str, from: usize) -> Option<usize> {
    let open = format!("<{name}");
    let mut cursor = from;
    while let Some(at) = lower.get(cursor..)?.find(&open) {
        let start = cursor + at;
        match lower.as_bytes().get(start + open.len()) {
            Some(b'>' | b' ' | b'\n' | b'\r' | b'\t') => return Some(start),
            _ => cursor = start + open.len(),
        }
    }
    None
}

fn table_rows(table: &str, lower: &str) -> Vec<Vec<String>> {
    let mut rows = Vec::new();
    let mut cursor = 0;
    while let Some(start) = find_tag(lower, "tr", cursor) {
        let next = find_tag(lower, "tr", start + 3).unwrap_or(table.len());
        let end = lower[start..next]
            .find("</tr")
            .map_or(next, |at| start + at);
        let mut cells = Vec::new();
        let mut at = start;
        loop {
            let cell = [find_tag(lower, "td", at), find_tag(lower, "th", at)]
                .into_iter()
                .flatten()
                .min();
            let Some(open) = cell.filter(|open| *open < end) else {
                break;
            };
            let body = lower[open..end].find('>').map_or(end, |gt| open + gt + 1);
            let close = [lower[body..end].find("</td"), lower[body..end].find("</th")]
                .into_iter()
                .flatten()
                .min()
                .map_or(end, |gt| body + gt);
            cells.push(strip_tags(&table[body..close]));
            at = close.max(open + 3);
        }
        if !cells.is_empty() {
            rows.push(cells);
        }
        cursor = end.max(start + 3);
    }
    rows
}

/// Visible text of an HTML fragment, scripts and styles removed.
pub fn strip_tags(fragment: &str) -> String {
    let lower = fragment.to_ascii_lowercase();
    let mut out = String::with_capacity(fragment.len() / 2);
    let mut cursor = 0;
    while cursor < fragment.len() {
        let Some(at) = fragment[cursor..].find('<') else {
            out.push_str(&fragment[cursor..]);
            break;
        };
        out.push_str(&fragment[cursor..cursor + at]);
        let tag = cursor + at;
        if !inline_tag(&lower[tag..]) {
            out.push(' ');
        }
        let skip = ["script", "style"].iter().find_map(|name| {
            lower[tag..].starts_with(&format!("<{name}")).then(|| {
                lower[tag..]
                    .find(&format!("</{name}"))
                    .map_or(fragment.len(), |end| tag + end + 1)
            })
        });
        cursor = match skip {
            Some(position) => position,
            None => lower[tag..]
                .find('>')
                .map_or(fragment.len(), |gt| tag + gt + 1),
        };
    }
    squeeze(&unescape(&out))
}

/// Inline markup may split a number (`1<b>0,80</b>`): it is not a separator.
fn inline_tag(tag: &str) -> bool {
    let name: String = tag
        .trim_start_matches(['<', '/'])
        .chars()
        .take_while(|c| c.is_ascii_alphanumeric())
        .collect();
    matches!(
        name.as_str(),
        "b" | "i" | "u" | "a" | "em" | "strong" | "span" | "font" | "sup" | "sub"
    )
}

fn unescape(raw: &str) -> String {
    const NAMED: [(&str, &str); 33] = [
        ("nbsp", " "),
        ("amp", "&"),
        ("lt", "<"),
        ("gt", ">"),
        ("quot", "\""),
        ("apos", "'"),
        ("aacute", "á"),
        ("eacute", "é"),
        ("iacute", "í"),
        ("oacute", "ó"),
        ("uacute", "ú"),
        ("atilde", "ã"),
        ("otilde", "õ"),
        ("acirc", "â"),
        ("ecirc", "ê"),
        ("ocirc", "ô"),
        ("ccedil", "ç"),
        ("agrave", "à"),
        ("Aacute", "Á"),
        ("Eacute", "É"),
        ("Iacute", "Í"),
        ("Oacute", "Ó"),
        ("Uacute", "Ú"),
        ("Atilde", "Ã"),
        ("Otilde", "Õ"),
        ("Acirc", "Â"),
        ("Ecirc", "Ê"),
        ("Ocirc", "Ô"),
        ("Ccedil", "Ç"),
        ("ordm", "º"),
        ("ordf", "ª"),
        ("ndash", "–"),
        ("sect", "§"),
    ];
    let mut out = String::with_capacity(raw.len());
    let mut rest = raw;
    while let Some(at) = rest.find('&') {
        out.push_str(&rest[..at]);
        rest = &rest[at..];
        let entity = rest
            .find(';')
            .filter(|end| *end <= 10)
            .and_then(|end| Some((end, resolve(&rest[1..end], &NAMED)?)));
        match entity {
            Some((end, text)) => {
                out.push_str(&text);
                rest = &rest[end + 1..];
            }
            None => {
                out.push('&');
                rest = &rest[1..];
            }
        }
    }
    out.push_str(rest);
    out
}

fn resolve(name: &str, named: &[(&str, &str)]) -> Option<String> {
    if let Some(code) = name.strip_prefix('#') {
        let value = match code.strip_prefix(['x', 'X']) {
            Some(hex) => u32::from_str_radix(hex, 16).ok()?,
            None => code.parse().ok()?,
        };
        return char::from_u32(value).map(|c| if c == '\u{a0}' { ' ' } else { c }.to_string());
    }
    named
        .iter()
        .find(|(key, _)| *key == name)
        .map(|(_, text)| (*text).to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn brazilian_numbers_are_exact_or_refused() {
        assert_eq!(br_decimal("1.067,06", 2), Some(106_706));
        assert_eq!(br_decimal("9,4318", 4), Some(94_318));
        assert_eq!(br_decimal(",00", 2), Some(0));
        assert_eq!(br_decimal("R$ 13,70", 2), Some(1370));
        assert_eq!(br_decimal("13,705", 2), None);
        assert_eq!(br_decimal("-", 2), None);
        assert_eq!(br_decimal("", 2), None);
        assert_eq!(dot_decimal("18.40", 2), Some(1840));
        assert_eq!(dot_decimal("18.405", 2), None);
    }

    #[test]
    fn dates_and_month_distance() {
        assert_eq!(iso_date("06/11/2026").as_deref(), Some("2026-11-06"));
        assert_eq!(iso_date("31/13/2026"), None);
        assert_eq!(months_between("2025-07-01", "2026-12-21"), Some(17));
        assert_eq!(months_between("2025-12-22", "2026-12-21"), Some(11));
    }

    #[test]
    fn tables_survive_nested_markup_and_entities() {
        let page = "<TABLE class='x'><tr><th>Pra&ccedil;a&nbsp;1</th><td><b>10,<i>80</i></b></td></tr>\
                    <thead><tr><td>a &amp; b</td></tr></table><p>x</p><table><tr><td>2</td></tr></table>";
        let tables = html_tables(page);
        assert_eq!(tables.len(), 2);
        assert_eq!(tables[0][0], vec!["Praça 1", "10,80"]);
        assert_eq!(tables[0][1], vec!["a & b"]);
    }

    #[test]
    fn latin1_and_bom_are_decoded() {
        assert_eq!(decode(b"\xEF\xBB\xBFa"), "a");
        assert_eq!(decode(b"edifica\xE7\xE3o"), "edificação");
        assert_eq!(slug("EPR Iguaçu"), "epr-iguacu");
    }
}
