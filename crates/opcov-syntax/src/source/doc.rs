const PREFIXES: [&[u8]; 2] = [b"phpstan-", b"psalm-"];

const BUILTIN: [&[u8]; 17] = [
    b"array",
    b"bool",
    b"callable",
    b"false",
    b"float",
    b"int",
    b"iterable",
    b"mixed",
    b"never",
    b"null",
    b"object",
    b"parent",
    b"self",
    b"static",
    b"string",
    b"true",
    b"void",
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) struct Typed<'d> {
    pub(super) kind: &'d [u8],
    pub(super) variable: Option<&'d [u8]>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) struct Method<'d> {
    pub(super) name: &'d [u8],
    pub(super) returns: &'d [u8],
}

const fn is_name_byte(byte: u8) -> bool {
    return byte.is_ascii_alphanumeric() || byte == b'_' || byte >= 0x80;
}

fn is_builtin(name: &[u8]) -> bool {
    return BUILTIN
        .iter()
        .any(|word| return word.eq_ignore_ascii_case(name));
}

pub(super) const fn is_relative(name: &[u8]) -> bool {
    return name.eq_ignore_ascii_case(b"self") || name.eq_ignore_ascii_case(b"static");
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

fn parse_tag(line: &[u8]) -> Option<(&[u8], &[u8])> {
    let rest = line.strip_prefix(b"@")?;
    let name_end = rest
        .iter()
        .position(u8::is_ascii_whitespace)
        .unwrap_or(rest.len());
    let (name, rest) = rest.split_at(name_end);
    return Some((name, rest.trim_ascii_start()));
}

fn tagged_lines<'d>(doc: &'d [u8], tag_name: &[u8]) -> (Vec<&'d [u8]>, Vec<&'d [u8]>) {
    let mut plain = Vec::new();
    let mut prefixed = Vec::new();
    for line in lines(doc) {
        let Some((name, rest)) = parse_tag(line) else {
            continue;
        };
        if name == tag_name {
            plain.push(rest);
        } else if PREFIXES
            .iter()
            .any(|prefix| return name.strip_prefix(*prefix) == Some(tag_name))
        {
            prefixed.push(rest);
        }
    }
    return (plain, prefixed);
}

fn parse_typed(rest: &[u8]) -> Option<Typed<'_>> {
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
    return Some(Typed { kind, variable });
}

fn parse_method(rest: &[u8]) -> Option<Method<'_>> {
    let rest = rest
        .strip_prefix(b"static")
        .filter(|after| return after.first().is_some_and(u8::is_ascii_whitespace))
        .map_or(rest, |after| return after.trim_ascii_start());
    let (returns, rest) = rest.split_at(type_length(rest));
    let returns = class_type(returns)?;
    let rest = rest.trim_ascii_start();
    let end = rest
        .iter()
        .position(|&byte| return !is_name_byte(byte))
        .unwrap_or(rest.len());
    let (name, _) = rest.split_at(end);
    if name.is_empty() {
        return None;
    }
    return Some(Method { name, returns });
}

pub(super) fn tagged<'d>(doc: &'d [u8], tag_name: &[u8]) -> Vec<Typed<'d>> {
    let (plain, prefixed) = tagged_lines(doc, tag_name);
    let mut prefixed: Vec<Typed<'d>> = prefixed.into_iter().filter_map(parse_typed).collect();
    let plain: Vec<Typed<'d>> = plain
        .into_iter()
        .filter_map(parse_typed)
        .filter(|typed| {
            return !prefixed
                .iter()
                .any(|other: &Typed<'_>| return other.variable == typed.variable);
        })
        .collect();
    prefixed.extend(plain);
    return prefixed;
}

pub(super) fn methods(doc: &[u8]) -> Vec<Method<'_>> {
    let (plain, prefixed) = tagged_lines(doc, b"method");
    let mut prefixed: Vec<Method<'_>> = prefixed.into_iter().filter_map(parse_method).collect();
    let plain: Vec<Method<'_>> = plain
        .into_iter()
        .filter_map(parse_method)
        .filter(|method| {
            return !prefixed
                .iter()
                .any(|other| return other.name.eq_ignore_ascii_case(method.name));
        })
        .collect();
    prefixed.extend(plain);
    return prefixed;
}

pub(super) fn class_type(kind: &[u8]) -> Option<&[u8]> {
    let name = kind.strip_prefix(b"\\").unwrap_or(kind);
    let first = name.first()?;
    if first.is_ascii_digit() || is_builtin(name) {
        return None;
    }
    return name
        .iter()
        .all(|&byte| return is_name_byte(byte) || byte == b'\\')
        .then_some(kind);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_builtin_type_word_names_no_class() {
        for word in BUILTIN {
            let upper = word.to_ascii_uppercase();
            assert_eq!(class_type(word), None, "{}", String::from_utf8_lossy(word));
            assert_eq!(
                class_type(&upper),
                None,
                "{}",
                String::from_utf8_lossy(&upper)
            );
        }
        assert_eq!(
            class_type(b"MiXeD"),
            None,
            "PHP type keywords are case-insensitive"
        );
        assert_eq!(
            class_type(b"Suit"),
            Some(b"Suit".as_slice()),
            "a real class name"
        );
        assert_eq!(
            class_type(b"\\App\\Kinds\\Suit"),
            Some(b"\\App\\Kinds\\Suit".as_slice()),
            "a rooted class name"
        );
        assert_eq!(
            class_type(b"Shapes\\Circle"),
            Some(b"Shapes\\Circle".as_slice()),
            "a namespace-prefixed class name"
        );
    }
}
