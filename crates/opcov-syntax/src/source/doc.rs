const PREFIXES: [&[u8]; 2] = [b"phpstan-", b"psalm-"];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) struct Typed<'d> {
    pub(super) kind: &'d [u8],
    pub(super) variable: Option<&'d [u8]>,
}

const fn is_name_byte(byte: u8) -> bool {
    return byte.is_ascii_alphanumeric() || byte == b'_' || byte >= 0x80;
}

fn lines(doc: &[u8]) -> impl Iterator<Item = &[u8]> {
    let body = doc.strip_prefix(b"/**").unwrap_or(doc);
    let body = body.strip_suffix(b"*/").unwrap_or(body);
    return body.split(|&byte| return byte == b'\n').map(|line| {
        let line = line.trim_ascii_start();
        let mut rest = line;
        while let Some(stripped) = rest.strip_prefix(b"*") {
            rest = stripped;
        }
        return rest.trim_ascii();
    });
}

fn type_length(text: &[u8]) -> usize {
    let mut depth = 0_usize;
    for (index, &byte) in text.iter().enumerate() {
        match byte {
            b'<' | b'(' | b'{' | b'[' => depth = depth.saturating_add(1),
            b'>' | b')' | b'}' | b']' => depth = depth.saturating_sub(1),
            _ if byte.is_ascii_whitespace() && depth == 0 => return index,
            _ => {}
        }
    }
    return text.len();
}

fn parse_tag(line: &[u8]) -> Option<(&[u8], Typed<'_>)> {
    let rest = line.strip_prefix(b"@")?;
    let name_end = rest
        .iter()
        .position(u8::is_ascii_whitespace)
        .unwrap_or(rest.len());
    let (name, rest) = rest.split_at(name_end);
    let rest = rest.trim_ascii_start();
    let (kind, rest) = rest.split_at(type_length(rest));
    if kind.is_empty() {
        return None;
    }
    let variable = rest.trim_ascii_start().strip_prefix(b"$").map(|after| {
        let end = after
            .iter()
            .position(|&byte| return !is_name_byte(byte))
            .unwrap_or(after.len());
        return after.split_at(end).0;
    });
    return Some((name, Typed { kind, variable }));
}

pub(super) fn tagged<'d>(doc: &'d [u8], tag: &[u8]) -> Vec<Typed<'d>> {
    let mut plain = Vec::new();
    let mut prefixed = Vec::new();
    for (name, typed) in lines(doc).filter_map(parse_tag) {
        if name == tag {
            plain.push(typed);
        } else if PREFIXES
            .iter()
            .any(|prefix| return name.strip_prefix(*prefix) == Some(tag))
        {
            prefixed.push(typed);
        }
    }
    plain.retain(|typed| {
        return !prefixed
            .iter()
            .any(|other: &Typed<'_>| return other.variable == typed.variable);
    });
    prefixed.extend(plain);
    return prefixed;
}

pub(super) fn non_empty(kind: &[u8]) -> bool {
    let name = kind
        .iter()
        .position(|&byte| return byte == b'<')
        .map_or(kind, |at| return kind.split_at(at).0);
    return name.eq_ignore_ascii_case(b"non-empty-list")
        || name.eq_ignore_ascii_case(b"non-empty-array");
}

pub(super) fn class_type(kind: &[u8]) -> Option<&[u8]> {
    let name = kind.strip_prefix(b"\\").unwrap_or(kind);
    let first = name.first()?;
    if first.is_ascii_digit() {
        return None;
    }
    return name
        .iter()
        .all(|&byte| return is_name_byte(byte) || byte == b'\\')
        .then_some(kind);
}
