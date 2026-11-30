use std::ops::Range;

use mago_database::file::FileId;
use mago_span::HasSpan;
use mago_syntax::lexer::Lexer;
use mago_syntax::settings::LexerSettings;
use mago_syntax::token::TokenKind;
use mago_syntax_core::input::Input;

use super::text::Text;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum ShortOpenTag {
    Enabled,
    #[default]
    Disabled,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Region {
    Inline,
    Php,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct LexError {
    pub(crate) offset: usize,
}

struct Token {
    kind: TokenKind,
    range: Range<usize>,
}

fn lexer(bytes: &[u8]) -> Lexer<'_> {
    return Lexer::scripting(
        Input::new(FileId::zero(), bytes),
        LexerSettings {
            enable_short_tags: false,
        },
    );
}

fn token_range(token: &mago_syntax::token::Token<'_>) -> Range<usize> {
    let start = usize::try_from(token.start.offset).unwrap_or_default();
    return start..start.saturating_add(token.value.len());
}

fn lex_error(error: &mago_syntax::error::SyntaxError) -> LexError {
    return LexError {
        offset: usize::try_from(error.span().start.offset).unwrap_or_default(),
    };
}

fn lex_script(bytes: &[u8]) -> Result<Vec<Token>, LexError> {
    let mut lexer = lexer(bytes);
    let mut tokens = Vec::new();
    while let Some(token) = lexer.advance() {
        let token = token.map_err(|error| return lex_error(&error))?;
        tokens.push(Token {
            kind: token.kind,
            range: token_range(&token),
        });
    }
    return Ok(tokens);
}

fn first_close_tag(bytes: &[u8]) -> Result<Option<usize>, LexError> {
    let mut lexer = lexer(bytes);
    while let Some(token) = lexer.advance() {
        let token = token.map_err(|error| return lex_error(&error))?;
        if token.kind == TokenKind::CloseTag {
            return Ok(Some(token_range(&token).start));
        }
    }
    return Ok(None);
}

fn open_tag(bytes: &[u8], at: usize, tags: ShortOpenTag) -> Option<usize> {
    let rest = bytes.get(at..)?;
    if !rest.starts_with(b"<?") {
        return None;
    }
    if rest.starts_with(b"<?=") {
        return Some(3);
    }
    if rest
        .get(..5)
        .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(b"<?php"))
    {
        match rest.get(5..) {
            None | Some([]) => return Some(5),
            Some([b'\r', b'\n', ..]) => return Some(7),
            Some([b' ' | b'\t' | b'\n' | b'\r', ..]) => return Some(6),
            Some(_) => {}
        }
    }
    if tags == ShortOpenTag::Enabled {
        return Some(2);
    }
    return None;
}

fn close_tag(bytes: &[u8], at: usize) -> usize {
    let after = at.saturating_add(2);
    return match bytes.get(after..) {
        Some([b'\r', b'\n', ..]) => after.saturating_add(2),
        Some([b'\n' | b'\r', ..]) => after.saturating_add(1),
        _ => after,
    };
}

pub(crate) fn regions(
    bytes: &[u8],
    tags: ShortOpenTag,
) -> Result<Vec<(Region, Range<usize>)>, LexError> {
    let mut regions = Vec::new();
    let mut inline_start = 0;
    let mut at = 0;
    while at < bytes.len() {
        let Some(open) = open_tag(bytes, at, tags) else {
            at = at.saturating_add(1);
            continue;
        };
        if inline_start < at {
            regions.push((Region::Inline, inline_start..at));
        }
        let code = at.saturating_add(open);
        let close = first_close_tag(bytes.get(code..).unwrap_or_default()).map_err(|error| {
            return LexError {
                offset: error.offset.saturating_add(code),
            };
        })?;
        let end = close.map_or(bytes.len(), |close| {
            return close_tag(bytes, close.saturating_add(code));
        });
        regions.push((Region::Php, at..end));
        at = end;
        inline_start = end;
    }
    if inline_start < bytes.len() {
        regions.push((Region::Inline, inline_start..bytes.len()));
    }
    return Ok(regions);
}

pub(crate) fn balanced(expression: &[u8]) -> bool {
    let Ok(tokens) = lex_script(expression) else {
        return false;
    };
    if tokens
        .last()
        .is_none_or(|token| return token.kind != TokenKind::RightParenthesis)
    {
        return false;
    }
    let opening = tokens
        .iter()
        .filter(|token| return token.kind == TokenKind::LeftParenthesis)
        .count();
    let closing = tokens
        .iter()
        .filter(|token| return token.kind == TokenKind::RightParenthesis)
        .count();
    return opening == closing;
}

pub(crate) fn escape_quotes_outside_php(
    value: &Text,
    tags: ShortOpenTag,
) -> Result<Text, LexError> {
    let mut escaped = Text::default();
    for (region, range) in regions(value.bytes(), tags)? {
        let piece = value.slice(range);
        match region {
            Region::Inline => escaped.push(&piece.replace_str("'", "\\'")),
            Region::Php => escaped.push(&piece),
        }
    }
    return Ok(escaped);
}

pub(crate) fn arguments(expression: &Text) -> Vec<Text> {
    let Ok(tokens) = lex_script(expression.bytes()) else {
        return vec![expression.trim()];
    };
    let mut depth = 0_usize;
    let mut pieces = Vec::new();
    let mut start = 0;
    for token in &tokens {
        match token.kind {
            TokenKind::LeftParenthesis
            | TokenKind::LeftBracket
            | TokenKind::LeftBrace
            | TokenKind::DollarLeftBrace
            | TokenKind::HashLeftBracket => depth = depth.saturating_add(1),
            TokenKind::RightParenthesis | TokenKind::RightBracket | TokenKind::RightBrace => {
                depth = depth.saturating_sub(1);
            }
            TokenKind::Comma if depth == 0 => {
                pieces.push(expression.slice(start..token.range.start).trim());
                start = token.range.end;
            }
            _ => {}
        }
    }
    let last = expression.from(start).trim();
    if !(last.is_empty() && pieces.is_empty()) {
        pieces.push(last);
    }
    return pieces;
}

pub(crate) fn string_literal(expression: &Text) -> Option<String> {
    let trimmed = expression.trim();
    let tokens = lex_script(trimmed.bytes()).ok()?;
    let [token] = tokens.as_slice() else {
        return None;
    };
    if token.kind != TokenKind::LiteralString {
        return None;
    }
    let raw = trimmed.bytes();
    let (&quote, body) = raw.split_first()?;
    let body = body.split_last()?.1;
    let mut value = Vec::with_capacity(body.len());
    let mut bytes = body.iter().copied();
    while let Some(byte) = bytes.next() {
        if byte != b'\\' {
            value.push(byte);
            continue;
        }
        let Some(escaped) = bytes.next() else {
            value.push(byte);
            break;
        };
        match (quote, escaped) {
            (b'\'', b'\'' | b'\\') | (b'"', b'"' | b'\\' | b'$') => value.push(escaped),
            (b'"', b'n') => value.push(b'\n'),
            (b'"', b't') => value.push(b'\t'),
            (b'"', b'r') => value.push(b'\r'),
            (b'"', b'v') => value.push(0x0B),
            (b'"', b'e') => value.push(0x1B),
            (b'"', b'f') => value.push(0x0C),
            _ => {
                value.push(byte);
                value.push(escaped);
            }
        }
    }
    if quote == b'"' && body.contains(&b'$') && !body.windows(2).any(|pair| return pair == b"\\$") {
        return None;
    }
    return String::from_utf8(value).ok();
}

pub(crate) fn class_constant(expression: &Text) -> Option<String> {
    let trimmed = expression.trim();
    let tokens = lex_script(trimmed.bytes()).ok()?;
    let [name, separator, class] = tokens.as_slice() else {
        return None;
    };
    let named = matches!(
        name.kind,
        TokenKind::Identifier
            | TokenKind::QualifiedIdentifier
            | TokenKind::FullyQualifiedIdentifier
    );
    let is_class = trimmed
        .bytes()
        .get(class.range.clone())
        .is_some_and(|word| return word.eq_ignore_ascii_case(b"class"));
    if !named || separator.kind != TokenKind::ColonColon || !is_class {
        return None;
    }
    let value = trimmed.bytes().get(name.range.clone())?;
    return String::from_utf8(value.to_vec()).ok();
}

pub(crate) fn use_statements(contents: &[u8]) -> Vec<Range<usize>> {
    let mut found = Vec::new();
    let mut at = 0;
    while at < contents.len() {
        let rest = contents.get(at..).unwrap_or_default();
        if rest.starts_with(b"//") {
            let end = rest
                .iter()
                .position(|byte| return *byte == b'\n')
                .unwrap_or(rest.len());
            at = at.saturating_add(end.max(1));
            continue;
        }
        if rest.starts_with(b"/*")
            && let Some(end) = super::text::find(rest, b"*/", 2)
        {
            at = at.saturating_add(end.saturating_add(2));
            continue;
        }
        if let Some(end) = use_statement(contents, at) {
            found.push(at..end);
            at = end;
            continue;
        }
        at = at.saturating_add(1);
    }
    return found;
}

fn word_byte(byte: Option<&u8>) -> bool {
    return byte.is_some_and(|byte| return byte.is_ascii_alphanumeric() || *byte == b'_');
}

fn use_statement(contents: &[u8], at: usize) -> Option<usize> {
    if !contents.get(at..)?.starts_with(b"use") {
        return None;
    }
    if at > 0 && word_byte(contents.get(at.saturating_sub(1))) {
        return None;
    }
    let after = at.saturating_add(3);
    let spaces = contents
        .get(after..)?
        .iter()
        .take_while(|byte| return b" \t\n\x0B\x0C\r".contains(byte))
        .count();
    if spaces == 0 {
        return None;
    }
    let body = after.saturating_add(spaces);
    let length = contents
        .get(body..)?
        .iter()
        .take_while(|byte| return !b";()".contains(byte))
        .count();
    let semicolon = body.saturating_add(length);
    if contents.get(semicolon) != Some(&b';') || (length == 0 && spaces < 2) {
        return None;
    }
    return Some(semicolon.saturating_add(1));
}
