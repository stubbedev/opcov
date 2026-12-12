use std::fmt;

use mago_syntax::cst::{Trivia, TriviaKind};
use opcov_core::cfg::Line;
use opcov_core::encoding;
use opcov_core::kind::EdgeKind;
use serde::Serialize;

const DIRECTIVE: &[u8] = b"opcov:";

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Directive {
    NonEmpty,
    Impossible,
}

impl Directive {
    const ALL: [Self; 2] = [Self::NonEmpty, Self::Impossible];

    const fn word(self) -> &'static str {
        return match self {
            Self::NonEmpty => "non-empty",
            Self::Impossible => "impossible",
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Claim {
    NonEmpty,
    Impossible(EdgeKind),
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Marker {
    pub claim: Claim,
    pub reason: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum MarkerProblem {
    NoReason(Directive),
    UnknownDirective(String),
    NoLoop,
    SeveralLoops(usize),
    LoopOutcome(EdgeKind),
    NoOutcome(EdgeKind),
    SeveralOutcomes { kind: EdgeKind, constructs: usize },
    Unnamed,
}

impl fmt::Display for MarkerProblem {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::NoReason(directive) => write!(
                formatter,
                "`opcov: {}` needs a reason after it",
                directive.word()
            ),
            Self::UnknownDirective(directive) => {
                write!(formatter, "`opcov: {directive}` is not a known marker")
            }
            Self::NoLoop => formatter.write_str("no loop starts on this line"),
            Self::SeveralLoops(count) => write!(
                formatter,
                "{count} loops start on this line, so the marker names none of them"
            ),
            Self::LoopOutcome(kind) => write!(
                formatter,
                "{kind:?} is a loop outcome: a loop that cannot run zero times takes `opcov: non-empty`"
            ),
            Self::NoOutcome(kind) => write!(
                formatter,
                "no construct starting on this line has a {kind:?} outcome"
            ),
            Self::SeveralOutcomes { kind, constructs } => write!(
                formatter,
                "{constructs} constructs starting on this line have a {kind:?} outcome, so the marker names none of them"
            ),
            Self::Unnamed => formatter.write_str(
                "`opcov: impossible` names the outcome it rules out, such as `opcov: impossible IfFalse <reason>`, except on a function's closing line",
            ),
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StrayMarker {
    pub line: Line,
    pub problem: MarkerProblem,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Request {
    NonEmpty,
    Outcome(EdgeKind),
    ClosingLine,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct RawMarker {
    pub(super) offset: u32,
    pub(super) parsed: Result<(Request, String), MarkerProblem>,
}

fn split_word(text: &[u8]) -> (&[u8], &[u8]) {
    let end = text
        .iter()
        .position(u8::is_ascii_whitespace)
        .unwrap_or(text.len());
    return text.split_at(end);
}

fn outcome(word: &[u8]) -> Option<EdgeKind> {
    return std::str::from_utf8(word).ok().and_then(EdgeKind::named);
}

fn parse(comment: &[u8]) -> Option<Result<(Request, String), MarkerProblem>> {
    let body = comment
        .strip_prefix(b"//")
        .or_else(|| return comment.strip_prefix(b"#"))?;
    let rest = body.trim_ascii().strip_prefix(DIRECTIVE)?.trim_ascii();
    let Some((directive, after)) = Directive::ALL.into_iter().find_map(|directive| {
        return rest
            .strip_prefix(directive.word().as_bytes())
            .filter(|after| return after.first().is_none_or(u8::is_ascii_whitespace))
            .map(|after| return (directive, after.trim_ascii()));
    }) else {
        return Some(Err(MarkerProblem::UnknownDirective(
            encoding::encode(rest).into_owned(),
        )));
    };
    let (request, reason) = match directive {
        Directive::NonEmpty => (Request::NonEmpty, after),
        Directive::Impossible => {
            let (word, remainder) = split_word(after);
            match outcome(word) {
                Some(kind) if kind.is_loop() => {
                    return Some(Err(MarkerProblem::LoopOutcome(kind)));
                }
                Some(kind) => (Request::Outcome(kind), remainder.trim_ascii()),
                None => (Request::ClosingLine, after),
            }
        }
    };
    if reason.is_empty() {
        return Some(Err(MarkerProblem::NoReason(directive)));
    }
    return Some(Ok((request, encoding::encode(reason).into_owned())));
}

pub(super) fn markers(trivia: &[Trivia<'_>]) -> Vec<RawMarker> {
    return trivia
        .iter()
        .filter(|trivia| {
            return matches!(
                trivia.kind,
                TriviaKind::SingleLineComment | TriviaKind::HashComment
            );
        })
        .filter_map(|trivia| {
            return parse(trivia.value).map(|parsed| {
                return RawMarker {
                    offset: trivia.span.start.offset,
                    parsed,
                };
            });
        })
        .collect();
}
