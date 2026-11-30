use std::fmt;

use mago_syntax::cst::{Trivia, TriviaKind};
use opcov_core::cfg::Line;
use opcov_core::encoding;
use serde::{Serialize, Serializer};

const DIRECTIVE: &[u8] = b"opcov:";
const NON_EMPTY: &[u8] = b"non-empty";

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum MarkerProblem {
    NoReason,
    UnknownDirective(String),
    NoLoop,
    SeveralLoops(usize),
}

impl fmt::Display for MarkerProblem {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::NoReason => formatter.write_str("`opcov: non-empty` needs a reason after it"),
            Self::UnknownDirective(directive) => {
                write!(formatter, "`opcov: {directive}` is not a known marker")
            }
            Self::NoLoop => formatter.write_str("no loop starts on this line"),
            Self::SeveralLoops(count) => write!(
                formatter,
                "{count} loops start on this line, so the marker names none of them"
            ),
        };
    }
}

impl Serialize for MarkerProblem {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        return serializer.collect_str(self);
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct StrayMarker {
    pub line: Line,
    pub problem: MarkerProblem,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct RawMarker {
    pub(super) offset: u32,
    pub(super) parsed: Result<String, MarkerProblem>,
}

fn parse(comment: &[u8]) -> Option<Result<String, MarkerProblem>> {
    let body = comment
        .strip_prefix(b"//")
        .or_else(|| return comment.strip_prefix(b"#"))?;
    let rest = body.trim_ascii().strip_prefix(DIRECTIVE)?.trim_ascii();
    let Some(after) = rest.strip_prefix(NON_EMPTY).filter(|after| {
        return after.first().is_none_or(u8::is_ascii_whitespace);
    }) else {
        return Some(Err(MarkerProblem::UnknownDirective(
            encoding::encode(rest).into_owned(),
        )));
    };
    let reason = after.trim_ascii();
    if reason.is_empty() {
        return Some(Err(MarkerProblem::NoReason));
    }
    return Some(Ok(encoding::encode(reason).into_owned()));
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
