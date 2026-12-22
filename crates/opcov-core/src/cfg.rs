mod classify;
mod key;
mod loops;
mod model;
mod opcode;
mod paths;
mod plan;

pub use classify::{Diagnostic, Successor, opcode_edge_kind};
pub use key::{
    ClassRef, FilePath, FunctionKey, HookKind, Identifier, KeyError, KeyErrorReason, LineSpan,
    QualifiedName,
};
pub use model::{
    Analysis, Block, BlockFlag, BlockFlags, BlockId, BlockInput, CfgError, Edge, Flag, FlagSet,
    Function, FunctionFlag, FunctionFlags, FunctionInput, HandlerInput, Line, Loop, LoopShape, Op,
    OpIndex, SnapshotError,
};
pub use opcode::{Opcode, PhpVersion};
pub use paths::{PathPlan, PathStart, StartKind, Step};
pub use plan::{Branch, LoopSite, LoopTest, OpSpan, Origin, OutcomeSite, Plan};
