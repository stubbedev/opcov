#![forbid(unsafe_code)]
#![expect(
    clippy::missing_errors_doc,
    reason = "error conditions are carried by the precise error types, and the source has no comments"
)]

mod source;

pub use source::{
    BranchKind, ClassName, Column, Construct, ConstructKind, ConstructOutcome, Divergence,
    EnumCases, FunctionSource, Location, LookupError, MarkerProblem, MatchedOutcome, Matching,
    OutcomeRef, Outline, Position, Returned, SourceFile, Span, StrayMarker, SyntaxError,
    SyntaxErrorKind, Unmatched, outcome_refs,
};
