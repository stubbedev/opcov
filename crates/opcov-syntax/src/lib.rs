#![forbid(unsafe_code)]
#![expect(
    clippy::missing_errors_doc,
    reason = "error conditions are carried by the precise error types, and the source has no comments"
)]

mod source;

pub use source::{
    BranchKind, Claim, Column, Construct, ConstructKind, ConstructOutcome, Directive, Divergence,
    FunctionSource, Location, LookupError, Marker, MarkerProblem, MatchedOutcome, Matching,
    OutcomeRef, Outline, Position, SourceFile, Span, StrayMarker, SyntaxError, SyntaxErrorKind,
    Unmatched, outcome_refs,
};
