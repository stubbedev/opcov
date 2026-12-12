#![forbid(unsafe_code)]
#![expect(
    clippy::redundant_pub_crate,
    reason = "rustc's unreachable_pub, which the workspace denies, requires pub(crate) in private modules"
)]
#![expect(
    clippy::missing_errors_doc,
    reason = "error conditions are carried by the precise error types, and the source has no comments"
)]

mod analysis;
mod binding;
pub mod blade;
mod cache;
mod canonical;
mod chains;
mod closure_parameters;
mod consumers;
mod declaration;
mod declared;
mod eloquent;
mod facts;
mod graph;
mod hierarchy;
mod index;
mod inferred;
mod iteration;
mod kept;
mod laravel;
mod live;
mod lookups;
mod matching;
mod members;
mod narrowing;
mod outcomes;
mod parallel;
mod project;
mod references;
mod routes;
mod schema;
mod sites;
mod stubs;
mod syntax;
mod target;
mod trait_scope;
mod tree;
mod triggers;
mod types;
mod unaffected;
mod views;

pub use cache::{CacheError, ScanCache};
pub use consumers::{Search, Untyped, Use};
pub use graph::{CoverageTarget, Graph, GraphError, Links, NodeCoverage, Ratio, Revision};
pub use index::{Build, Index, IndexError, IndexStats, ReturnTypes};
pub use iteration::{Check, Comparison, Iteration, IterationError, Iterations, TypedLoop};
pub use live::Refresh;
pub use members::Member;
pub use outcomes::{Always, Branch, Decided, Impossible, OutcomeError, Outcomes, Sites, Test};
pub use project::{Overlaid, Project, ProjectError};
pub use routes::{Route, RouteEntry, RouteTable, Routes, RoutesError, Runs};
pub use target::{Kind, Request, Resolution, Target, TargetError, Unknown};
pub use tree::{Answer, Changed, Consumer, FileChange, Query, Tree, UnresolvedUse};
