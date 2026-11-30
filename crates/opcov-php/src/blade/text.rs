use std::ops::Range;

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Text {
    bytes: Vec<u8>,
    origins: Vec<u32>,
}

impl Text {
    pub(crate) fn source(template: &[u8]) -> Option<Self> {
        let origins = (0..u32::try_from(template.len()).ok()?).collect();
        return Some(Self {
            bytes: template.to_vec(),
            origins,
        });
    }

    pub(crate) fn literal(value: &str, origin: u32) -> Self {
        return Self {
            bytes: value.as_bytes().to_vec(),
            origins: vec![origin; value.len()],
        };
    }

    pub(crate) fn bytes(&self) -> &[u8] {
        return &self.bytes;
    }

    pub(crate) const fn len(&self) -> usize {
        return self.bytes.len();
    }

    pub(crate) const fn is_empty(&self) -> bool {
        return self.bytes.is_empty();
    }

    pub(crate) fn origins(&self) -> &[u32] {
        return &self.origins;
    }

    pub(crate) fn origin(&self, at: usize) -> u32 {
        return self
            .origins
            .get(at)
            .or_else(|| return self.origins.last())
            .copied()
            .unwrap_or_default();
    }

    pub(crate) fn slice(&self, range: Range<usize>) -> Self {
        let end = range.end.min(self.len());
        let start = range.start.min(end);
        return Self {
            bytes: self.bytes.get(start..end).unwrap_or_default().to_vec(),
            origins: self.origins.get(start..end).unwrap_or_default().to_vec(),
        };
    }

    pub(crate) fn from(&self, start: usize) -> Self {
        return self.slice(start..self.len());
    }

    pub(crate) fn to(&self, end: usize) -> Self {
        return self.slice(0..end);
    }

    pub(crate) fn push(&mut self, other: &Self) {
        self.bytes.extend_from_slice(&other.bytes);
        self.origins.extend_from_slice(&other.origins);
    }

    pub(crate) fn push_str(&mut self, value: &str, origin: u32) {
        self.bytes.extend_from_slice(value.as_bytes());
        self.origins
            .extend(std::iter::repeat_n(origin, value.len()));
    }

    pub(crate) fn concat(parts: &[&Self]) -> Self {
        let mut joined = Self::default();
        for part in parts {
            joined.push(part);
        }
        return joined;
    }

    pub(crate) fn string(&self) -> String {
        return String::from_utf8_lossy(&self.bytes).into_owned();
    }

    pub(crate) fn find(&self, needle: &[u8], from: usize) -> Option<usize> {
        return find(&self.bytes, needle, from);
    }

    pub(crate) fn rfind(&self, needle: &[u8]) -> Option<usize> {
        if needle.is_empty() || needle.len() > self.len() {
            return None;
        }
        return self
            .bytes
            .windows(needle.len())
            .rposition(|window| return window == needle);
    }

    pub(crate) fn contains(&self, needle: &[u8]) -> bool {
        return self.find(needle, 0).is_some();
    }

    pub(crate) fn starts_with(&self, prefix: &[u8]) -> bool {
        return self.bytes.starts_with(prefix);
    }

    pub(crate) fn ends_with(&self, suffix: &[u8]) -> bool {
        return self.bytes.ends_with(suffix);
    }

    pub(crate) fn is(&self, value: &[u8]) -> bool {
        return self.bytes == value;
    }

    pub(crate) fn truthy(&self) -> bool {
        return !self.bytes.is_empty() && self.bytes != b"0";
    }

    pub(crate) fn trim_with(&self, characters: &[u8]) -> Self {
        return self.rtrim_with(characters).ltrim_with(characters);
    }

    pub(crate) fn ltrim_with(&self, characters: &[u8]) -> Self {
        let start = self
            .bytes
            .iter()
            .position(|byte| return !characters.contains(byte))
            .unwrap_or(self.len());
        return self.from(start);
    }

    pub(crate) fn rtrim_with(&self, characters: &[u8]) -> Self {
        let end = self
            .bytes
            .iter()
            .rposition(|byte| return !characters.contains(byte))
            .map_or(0, |last| return last.saturating_add(1));
        return self.to(end);
    }

    pub(crate) fn trim(&self) -> Self {
        return self.trim_with(WHITESPACE);
    }

    pub(crate) fn rtrim(&self) -> Self {
        return self.rtrim_with(WHITESPACE);
    }

    pub(crate) fn explode(&self, separator: &[u8], limit: Option<usize>) -> Vec<Self> {
        let mut pieces = Vec::new();
        let mut start = 0;
        while let Some(found) = self.find(separator, start) {
            if limit.is_some_and(|limit| return pieces.len().saturating_add(1) >= limit) {
                break;
            }
            pieces.push(self.slice(start..found));
            start = found.saturating_add(separator.len());
        }
        pieces.push(self.from(start));
        return pieces;
    }

    pub(crate) fn implode(pieces: &[Self], separator: &str, origin: u32) -> Self {
        let mut joined = Self::default();
        for (index, piece) in pieces.iter().enumerate() {
            if index > 0 {
                joined.push_str(separator, origin);
            }
            joined.push(piece);
        }
        return joined;
    }

    pub(crate) fn replace_str(&self, search: &str, replacement: &str) -> Self {
        if search.is_empty() {
            return self.clone();
        }
        let mut replaced = Self::default();
        let mut start = 0;
        while let Some(found) = self.find(search.as_bytes(), start) {
            replaced.push(&self.slice(start..found));
            replaced.push_str(replacement, self.origin(found));
            start = found.saturating_add(search.len());
        }
        replaced.push(&self.from(start));
        return replaced;
    }

    pub(crate) fn remove_bytes(&self, removed: &[u8]) -> Self {
        let mut kept = Self::default();
        for (byte, origin) in self.bytes.iter().zip(&self.origins) {
            if !removed.contains(byte) {
                kept.bytes.push(*byte);
                kept.origins.push(*origin);
            }
        }
        return kept;
    }

    pub(crate) fn strip_parentheses(&self) -> Self {
        if self.starts_with(b"(") {
            return self.slice(1..self.len().saturating_sub(1).max(1));
        }
        return self.clone();
    }

    pub(crate) fn before_last(&self, search: &[u8]) -> Self {
        return self
            .rfind(search)
            .map_or_else(|| return self.clone(), |found| return self.to(found));
    }
}

pub(crate) const WHITESPACE: &[u8] = b" \t\n\r\0\x0B";

pub(crate) fn find(haystack: &[u8], needle: &[u8], from: usize) -> Option<usize> {
    let rest = haystack.get(from..)?;
    if needle.is_empty() {
        return Some(from);
    }
    return rest
        .windows(needle.len())
        .position(|window| return window == needle)
        .map(|found| return found.saturating_add(from));
}

#[derive(Debug, Clone)]
pub(crate) struct Build {
    text: Text,
    origin: u32,
}

impl Build {
    pub(crate) fn at(origin: u32) -> Self {
        return Self {
            text: Text::default(),
            origin,
        };
    }

    pub(crate) fn lit(mut self, value: &str) -> Self {
        self.text.push_str(value, self.origin);
        return self;
    }

    pub(crate) fn add(mut self, value: &Text) -> Self {
        self.text.push(value);
        return self;
    }

    pub(crate) fn maybe(self, value: Option<&Text>) -> Self {
        return match value {
            Some(value) => self.add(value),
            None => self,
        };
    }

    pub(crate) fn done(self) -> Text {
        return self.text;
    }
}
