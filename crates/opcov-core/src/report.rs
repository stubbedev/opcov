#![expect(
    clippy::missing_errors_doc,
    reason = "error conditions are carried by the precise error types, and the source has no comments"
)]

mod decode;
mod encode;
mod error;
mod model;
mod paths;
mod scan;

pub use decode::{RawEntry, ReportReader};
pub use encode::{EncodedEntry, EntryEncoder, ReportWriter, WriteError};
pub use error::{Collection, EntryError, HitSite, ModelError, ReadError, SchemaError};
pub use model::{
    Bucket, Column, FileCoverage, Function, Generator, Header, HitSet, Id, IdSorted, Identified,
    Loop, LoopId, MeasuredShape, Outcome, OutcomeId, OutcomeKind, PathBase, PathMode, Report, Root,
    Settings, Sha256, SourcePath, Span, Subject, TestIndex, TestTable, VmKind, line_hits,
    schema_id,
};
pub use paths::{NodeId, PathError, PathGap, PathGraph, PathKey, PathNode, Paths, TakenPath};
pub use scan::Found;
