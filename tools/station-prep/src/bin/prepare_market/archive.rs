//! A bounded reader for RENAVAM's single ordinary DEFLATE member. The
//! general XLSX reader keeps the compressed workbook in memory. Here the
//! archive can be hundreds of MiB, so only the directory/header are sought.
use super::{Error, Result};
use crc32fast::Hasher;
use flate2::bufread::DeflateDecoder;
use std::{
    fs::File,
    io::{self, BufReader, Read, Seek, SeekFrom, Take},
};

fn u16_at(bytes: &[u8], offset: usize) -> u16 {
    u16::from_le_bytes([bytes[offset], bytes[offset + 1]])
}

fn u32_at(bytes: &[u8], offset: usize) -> u32 {
    u32::from_le_bytes(
        bytes[offset..offset + 4]
            .try_into()
            .expect("fixed header field"),
    )
}

fn header<const N: usize>(file: &mut File, offset: u64) -> Result<[u8; N]> {
    let mut bytes = [0; N];
    file.seek(SeekFrom::Start(offset))
        .and_then(|_| file.read_exact(&mut bytes))
        .map_err(|_| Error::InvalidArchive)?;
    Ok(bytes)
}

fn check_name(file: &mut File, len: u16, expected: &str) -> Result<()> {
    if usize::from(len) != expected.len() {
        return Err(Error::InvalidArchive);
    }
    let mut name = vec![0; len.into()];
    file.read_exact(&mut name)
        .map_err(|_| Error::InvalidArchive)?;
    if !name.eq_ignore_ascii_case(expected.as_bytes()) {
        return Err(Error::InvalidArchive);
    }
    Ok(())
}

pub struct Member {
    stream: DeflateDecoder<BufReader<Take<File>>>,
    packed: u64,
    expanded: u64,
    expected_crc: u32,
    crc: Hasher,
}

impl Member {
    pub fn open(mut file: File, expected: &str) -> Result<Self> {
        let len = file.metadata().map_err(|_| Error::Io)?.len();
        if !(98..=256 << 20).contains(&len) {
            return Err(Error::InvalidArchive);
        }
        let end = header::<22>(&mut file, len - 22)?;
        // One entry, one disk, no ZIP64 and no archive comment.
        if &end[..12] != b"PK\x05\x06\0\0\0\0\x01\0\x01\0" || u16_at(&end, 20) != 0 {
            return Err(Error::InvalidArchive);
        }
        let offset = u64::from(u32_at(&end, 16));
        let size = u64::from(u32_at(&end, 12));
        let central = header::<46>(&mut file, offset)?;
        let name = u16_at(&central, 28);
        let flags = u16_at(&central, 8);
        let packed = u64::from(u32_at(&central, 20));
        let expanded = u64::from(u32_at(&central, 24));
        if &central[..4] != b"PK\x01\x02"
            || offset + size != len - 22
            || size
                != 46
                    + u64::from(name)
                    + u64::from(u16_at(&central, 30))
                    + u64::from(u16_at(&central, 32))
            || u16_at(&central, 34) != 0
            || u32_at(&central, 42) != 0
            || u16_at(&central, 10) != 8
            || flags & !0x080e != 0
            || expanded == 0
            || expanded > 2 << 30
            || expanded > packed * 200
        {
            return Err(Error::InvalidArchive);
        }
        check_name(&mut file, name, expected)?;
        let local = header::<30>(&mut file, 0)?;
        if &local[..4] != b"PK\x03\x04"
            || local[4..14] != central[6..16]
            || u16_at(&local, 26) != name
        {
            return Err(Error::InvalidArchive);
        }
        check_name(&mut file, name, expected)?;
        let start = 30 + u64::from(name) + u64::from(u16_at(&local, 28));
        let payload_end = start + packed;
        let descriptor_len = offset
            .checked_sub(payload_end)
            .ok_or(Error::InvalidArchive)?;
        let triplet = &central[16..28];
        if flags & 8 != 0 {
            let descriptor = header::<16>(&mut file, payload_end)?;
            let valid = match descriptor_len {
                12 => &descriptor[..12] == triplet,
                16 => &descriptor[..4] == b"PK\x07\x08" && &descriptor[4..] == triplet,
                _ => false,
            };
            if !valid || (local[14..26] != [0; 12] && &local[14..26] != triplet) {
                return Err(Error::InvalidArchive);
            }
        } else if descriptor_len != 0 || &local[14..26] != triplet {
            return Err(Error::InvalidArchive);
        }
        file.seek(SeekFrom::Start(start)).map_err(|_| Error::Io)?;
        Ok(Self {
            stream: DeflateDecoder::new(BufReader::with_capacity(128 << 10, file.take(packed))),
            packed,
            expanded,
            expected_crc: u32_at(&central, 16),
            crc: Hasher::new(),
        })
    }
}

impl Read for Member {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if buf.is_empty() {
            return Ok(0);
        }
        let n = self.stream.read(buf)?;
        self.crc.update(&buf[..n]);
        if self.stream.total_out() > self.expanded
            || n == 0
                && (self.stream.total_out() != self.expanded
                    || self.stream.total_in() != self.packed
                    || self.crc.clone().finalize() != self.expected_crc)
        {
            return Err(io::ErrorKind::InvalidData.into());
        }
        Ok(n)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use flate2::{write::DeflateEncoder, Compression};
    use std::io::Write;

    fn archive(name: &str, raw: &[u8], descriptor: bool) -> Vec<u8> {
        let mut encoder = DeflateEncoder::new(Vec::new(), Compression::fast());
        encoder.write_all(raw).unwrap();
        let packed = encoder.finish().unwrap();
        let mut local = [0u8; 30];
        let mut central = [0u8; 46];
        let mut end = [0u8; 22];
        local[..4].copy_from_slice(b"PK\x03\x04");
        local[4] = 20;
        local[6] = if descriptor { 8 } else { 0 };
        local[8] = 8;
        local[26] = name.len() as u8;
        central[..4].copy_from_slice(b"PK\x01\x02");
        central[6..16].copy_from_slice(&local[4..14]);
        central[16..20].copy_from_slice(&crc32fast::hash(raw).to_le_bytes());
        central[20..24].copy_from_slice(&(packed.len() as u32).to_le_bytes());
        central[24..28].copy_from_slice(&(raw.len() as u32).to_le_bytes());
        central[28] = local[26];
        if !descriptor {
            local[14..26].copy_from_slice(&central[16..28]);
        }
        let mut bytes = local.to_vec();
        bytes.extend(name.as_bytes());
        bytes.extend(packed);
        if descriptor {
            bytes.extend(b"PK\x07\x08");
            bytes.extend(&central[16..28]);
        }
        end[..4].copy_from_slice(b"PK\x05\x06");
        end[8] = 1;
        end[10] = 1;
        end[12] = (46 + name.len()) as u8;
        end[16..20].copy_from_slice(&(bytes.len() as u32).to_le_bytes());
        bytes.extend(central);
        bytes.extend(name.as_bytes());
        bytes.extend(end);
        bytes
    }

    fn decode(bytes: &[u8]) -> Result<Vec<u8>> {
        let path = std::env::temp_dir().join(format!("market-zip-test-{}", std::process::id()));
        let mut file = File::create_new(&path).unwrap();
        file.write_all(bytes).unwrap();
        let mut output = Vec::new();
        let decoded = Member::open(file, "october.txt").and_then(|mut stream| {
            stream
                .read_to_end(&mut output)
                .map_err(|_| Error::InvalidArchive)
        });
        std::fs::remove_file(path).unwrap();
        decoded.map(|_| output)
    }

    #[test]
    fn verifies_member_date_flags_sizes_descriptor_crc_and_truncation() {
        let raw = b"UTF-8 aggregate file";
        for descriptor in [false, true] {
            let good = archive("October.txt", raw, descriptor);
            assert_eq!(decode(&good).unwrap(), raw);
            assert!(decode(&good[..good.len() - 1]).is_err());
            let mut corrupt = good.clone();
            corrupt[42] ^= 255;
            assert!(decode(&corrupt).is_err());
            let mut encrypted = good;
            encrypted[6] |= 1;
            assert!(decode(&encrypted).is_err());
        }
        for name in ["../October.txt", "another.txt", "October.csv"] {
            assert!(decode(&archive(name, raw, true)).is_err());
        }
    }
}
