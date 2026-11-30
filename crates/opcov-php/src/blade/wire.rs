use std::sync::LazyLock;

use super::compiler::Compiler;
use super::pattern::{
    Pattern, Set, alt, behind, class, group, lit, none_of, opt, plus, seq, space, star,
};
use super::text::Text;
use super::{CompileError, Invocation, WireDirective, WireKind, WireReference};

static WIRE: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        behind(space(), 1),
        lit("wire:"),
        group(1, plus(class(Set::word().union(Set::of(b".:-"))))),
        opt(seq([
            star(space()),
            lit("="),
            star(space()),
            alt([
                seq([lit("\""), group(2, star(none_of("\""))), lit("\"")]),
                seq([lit("'"), group(3, star(none_of("'"))), lit("'")]),
            ]),
        ])),
    ]));
});

const SKIPPED: [&str; 8] = [
    "JSON",
    "true",
    "false",
    "null",
    "undefined",
    "this",
    "$wire",
    "$event",
];

const PASSIVE: [&str; 23] = [
    "snapshot",
    "effects",
    "loading",
    "ignore",
    "id",
    "data",
    "key",
    "dirty",
    "offline",
    "confirm",
    "replace",
    "navigate",
    "transition",
    "cloak",
    "current",
    "ref",
    "stream",
    "island",
    "sort:item",
    "sort:group",
    "sort:group-id",
    "sort:handle",
    "sort:ignore",
];

fn kind(name: &str) -> WireKind {
    if name == "model" {
        return WireKind::Model;
    }
    if name == "target" {
        return WireKind::Target;
    }
    if name == "show" || name == "text" || name.starts_with("bind") {
        return WireKind::Reactive;
    }
    if PASSIVE.contains(&name) {
        return WireKind::Other;
    }
    return WireKind::Action;
}

fn mask(expression: &str) -> String {
    let bytes = expression.as_bytes();
    let mut masked = String::with_capacity(expression.len());
    let mut protected = 0_usize;
    let mut at = 0;
    while let Some(byte) = bytes.get(at) {
        let end = match byte {
            b'"' | b'\'' | b'`' => quoted_end(bytes, at),
            b'/' if bytes.get(at.saturating_add(1)) == Some(&b'*') => {
                super::text::find(bytes, b"*/", at.saturating_add(2))
                    .map(|end| return end.saturating_add(2))
            }
            b'/' if bytes.get(at.saturating_add(1)) == Some(&b'/') => Some(
                bytes
                    .get(at..)
                    .unwrap_or_default()
                    .iter()
                    .position(|byte| return *byte == b'\n')
                    .map_or(bytes.len(), |offset| return at.saturating_add(offset)),
            ),
            _ => None,
        };
        if let Some(end) = end {
            masked.push_str("___");
            masked.push_str(&protected.to_string());
            masked.push_str("___");
            protected = protected.saturating_add(1);
            at = end;
            continue;
        }
        let width = expression
            .get(at..)
            .and_then(|rest| return rest.chars().next())
            .map_or(1, char::len_utf8);
        masked.push_str(
            expression
                .get(at..at.saturating_add(width))
                .unwrap_or_default(),
        );
        at = at.saturating_add(width);
    }
    return masked;
}

fn quoted_end(bytes: &[u8], start: usize) -> Option<usize> {
    let quote = *bytes.get(start)?;
    let mut at = start.saturating_add(1);
    while let Some(byte) = bytes.get(at) {
        if *byte == b'\\' {
            at = at.saturating_add(2);
            continue;
        }
        if *byte == quote {
            return Some(at.saturating_add(1));
        }
        at = at.saturating_add(1);
    }
    return None;
}

const fn identifier_byte(byte: u8) -> bool {
    return byte.is_ascii_alphanumeric() || byte == b'_';
}

fn read_identifier(bytes: &[u8], at: usize) -> usize {
    return bytes
        .get(at..)
        .unwrap_or_default()
        .iter()
        .take_while(|byte| return identifier_byte(**byte))
        .count();
}

fn placeholder(identifier: &str) -> bool {
    return identifier
        .strip_prefix("___")
        .and_then(|rest| return rest.strip_suffix("___"))
        .is_some_and(|digits| {
            return !digits.is_empty() && digits.bytes().all(|byte| return byte.is_ascii_digit());
        });
}

pub(crate) fn contextualize(expression: &str) -> Vec<WireReference> {
    let masked = mask(expression);
    let bytes = masked.as_bytes();
    let mut references = Vec::new();
    let mut at = 0;
    while at < bytes.len() {
        let previous = at
            .checked_sub(1)
            .and_then(|before| return bytes.get(before))
            .copied();
        let preceded = previous
            .is_some_and(|byte| return byte == b'.' || byte == b'$' || identifier_byte(byte));
        let start = at;
        let dollar = bytes.get(at) == Some(&b'$');
        let head = if dollar { at.saturating_add(1) } else { at };
        let first = bytes.get(head).copied();
        let starts = first.is_some_and(|byte| return byte.is_ascii_alphabetic() || byte == b'_');
        if preceded || !starts {
            at = at.saturating_add(1);
            continue;
        }
        let end = head.saturating_add(read_identifier(bytes, head));
        let identifier = masked.get(start..end).unwrap_or_default().to_owned();
        at = end;
        if SKIPPED.contains(&identifier.as_str())
            || placeholder(&identifier)
            || bytes.get(end) == Some(&b':')
        {
            continue;
        }
        let mut path = vec![identifier];
        let mut cursor = end;
        while bytes.get(cursor) == Some(&b'.') {
            let segment_start = cursor.saturating_add(1);
            let length = read_identifier(bytes, segment_start);
            if length == 0 {
                break;
            }
            let segment_end = segment_start.saturating_add(length);
            path.push(
                masked
                    .get(segment_start..segment_end)
                    .unwrap_or_default()
                    .to_owned(),
            );
            cursor = segment_end;
        }
        let rest = bytes.get(cursor..).unwrap_or_default();
        let call = rest
            .iter()
            .find(|byte| return !byte.is_ascii_whitespace())
            .is_some_and(|byte| return *byte == b'(');
        references.push(WireReference {
            path,
            invocation: if call {
                Invocation::Call
            } else {
                Invocation::Read
            },
        });
        at = cursor;
    }
    return references;
}

fn references(kind: WireKind, value: Option<&str>) -> Vec<WireReference> {
    let Some(value) = value else {
        return Vec::new();
    };
    return match kind {
        WireKind::Action | WireKind::Reactive => contextualize(value),
        WireKind::Model => {
            let path: Vec<String> = value.trim().split('.').map(str::to_owned).collect();
            if path.iter().any(String::is_empty) {
                Vec::new()
            } else {
                vec![WireReference {
                    path,
                    invocation: Invocation::Read,
                }]
            }
        }
        WireKind::Target => value
            .split(',')
            .map(str::trim)
            .filter(|name| return !name.is_empty())
            .map(|name| {
                return WireReference {
                    path: vec![name.to_owned()],
                    invocation: Invocation::Read,
                };
            })
            .collect(),
        WireKind::Other => Vec::new(),
    };
}

pub(crate) fn scan(compiler: &mut Compiler<'_>, value: &Text) -> Result<(), CompileError> {
    for captures in WIRE.all(value.bytes())? {
        let whole = captures.whole();
        let attribute = captures.or_empty(value, 1).string();
        let mut segments = attribute.split('.');
        let name = segments.next().unwrap_or_default().to_owned();
        let modifiers: Vec<String> = segments.map(str::to_owned).collect();
        let raw = captures
            .text(value, 2)
            .or_else(|| return captures.text(value, 3))
            .map(|value| return value.string());
        let kind = kind(&name);
        let references = references(kind, raw.as_deref());
        let location = compiler.location(value.origin(whole.start));
        compiler.references.wire.push(WireDirective {
            name,
            modifiers,
            value: raw,
            kind,
            references,
            location,
        });
    }
    return Ok(());
}
