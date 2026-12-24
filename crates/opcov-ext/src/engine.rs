use core::{
    cell::{OnceCell, UnsafeCell},
    ffi::c_void,
    fmt,
    marker::PhantomData,
    ptr,
};
use std::{
    collections::{BTreeMap, BTreeSet, HashMap},
    hash::BuildHasher,
    ops::Range,
    panic::{self, AssertUnwindSafe},
    rc::Rc,
    sync::{
        Arc,
        atomic::{AtomicBool, Ordering},
    },
};

use foldhash::fast::FixedState;

use opcov_core::{
    cfg::{FilePath, FunctionInput, FunctionKey, Line, LoopShape, OpIndex, PathPlan},
    filter::{Selection, SkipReason, eval_source},
    kind::EdgeKind,
    report::{Bucket, PathGap, Settings, Sha256, Subject},
};
use opcov_sys::{ZTS, zend_op, zend_op_array, zend_string};

use crate::{
    branches::{
        Activations, LoopRole, LoopState, OutcomeState, Pending, Producer, SourceProbe, Successor,
    },
    code::{Code, Explained},
    conflicts::{Conflicts, Environment},
    deferred::{Deferrals, DeferredId},
    guard::{COLLECTION, Disabled},
    hits::Hits,
    paths::{PathProbes, PathRecorder},
    php::Key,
    select::{Directories, Pattern},
    threads,
};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum OffReason {
    Panic(Disabled),
    SecondThread,
    IniRegistrationFailed,
    NotEnabledAtStartup,
    NoReservedSlot,
    NotEnabled,
    CompileHooksMissing,
    Selection(String),
    CollectPathsEmpty,
    InvalidPattern(String),
    NothingSelected { compiled: usize },
    Conflicts(Conflicts),
}

impl OffReason {
    pub(crate) const fn code(&self) -> Code {
        return match self {
            Self::Panic(_) => Code::Panic,
            Self::SecondThread => Code::SecondThread,
            Self::IniRegistrationFailed => Code::IniRegistrationFailed,
            Self::NotEnabledAtStartup => Code::NotEnabledAtStartup,
            Self::NoReservedSlot => Code::NoReservedSlot,
            Self::NotEnabled => Code::NotEnabled,
            Self::CompileHooksMissing => Code::CompileHooksMissing,
            Self::Selection(_) => Code::InvalidSelection,
            Self::CollectPathsEmpty => Code::CollectPathsEmpty,
            Self::InvalidPattern(_) => Code::InvalidExcludePattern,
            Self::NothingSelected { .. } => Code::NothingSelected,
            Self::Conflicts(conflicts) => conflicts.first().code(),
        };
    }

    fn describe(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::Panic(disabled) => write!(f, "{disabled}"),
            Self::SecondThread => write!(
                f,
                "a second PHP thread started in this process (FrankenPHP, ext-parallel); opcov collects on one PHP thread only"
            ),
            Self::IniRegistrationFailed => {
                write!(f, "the engine refused to register opcov's INI settings")
            }
            Self::NotEnabledAtStartup => write!(
                f,
                "opcov.enabled was 0 when PHP started; set opcov.enabled=1 in php.ini or with -d"
            ),
            Self::NoReservedSlot => write!(
                f,
                "PHP has no free op_array.reserved slot left for opcov (other extensions use all of them)"
            ),
            Self::NotEnabled => write!(f, "opcov.enabled is 0; set opcov.enabled=1"),
            Self::CompileHooksMissing => {
                write!(f, "zend_compile_file or zend_compile_string is not set")
            }
            Self::Selection(message) => write!(f, "{message}"),
            Self::CollectPathsEmpty => write!(
                f,
                "opcov.collect_paths is not set; set it to the files and directories to measure"
            ),
            Self::InvalidPattern(pattern) => write!(
                f,
                "opcov.exclude_pattern is not a valid PCRE pattern with delimiters: {pattern}"
            ),
            Self::NothingSelected { compiled } => write!(
                f,
                "opcov.collect_paths selected none of the {compiled} files compiled during this run"
            ),
            Self::Conflicts(_) => Ok(()),
        };
    }
}

impl fmt::Display for OffReason {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if let Self::Conflicts(conflicts) = self {
            for (position, conflict) in conflicts.iter().enumerate() {
                if position > 0 {
                    f.write_str("; ")?;
                }
                write!(
                    f,
                    "{}",
                    Explained {
                        code: conflict.code(),
                        text: conflict
                    }
                )?;
            }
            return Ok(());
        }
        return write!(
            f,
            "{}",
            Explained {
                code: self.code(),
                text: &Described(self)
            }
        );
    }
}

struct Described<'a>(&'a OffReason);

impl fmt::Display for Described<'_> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        return self.0.describe(f);
    }
}

pub(crate) type Map<K, V> = HashMap<K, V, FixedState>;

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub(crate) struct FileId(pub(crate) u32);

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub(crate) struct UnitId(u32);

const ID_BITS: u32 = 30;
const ID_LIMIT: u32 = 1 << ID_BITS;

pub(crate) fn next_id(count: usize) -> Option<u32> {
    return u32::try_from(count).ok().filter(|&id| return id < ID_LIMIT);
}

pub(crate) fn slot_of(id: u32) -> usize {
    return usize::try_from(id).unwrap_or(usize::MAX);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub(crate) struct Settled(u32);

impl Settled {
    const SHIFT: u32 = 30;
    const MASK: u32 = 0b11 << Self::SHIFT;

    pub(crate) const fn new(clear: bool, set: bool) -> Self {
        let clear = if clear { 1 << Self::SHIFT } else { 0 };
        let set = if set { 1 << (Self::SHIFT + 1) } else { 0 };
        return Self(clear | set);
    }

    const fn has(self, value: bool) -> bool {
        let bit = if value { Self::SHIFT + 1 } else { Self::SHIFT };
        return self.0 & (1 << bit) != 0;
    }
}

#[derive(Debug)]
pub(crate) struct ProbedOps(Box<[u32]>);

impl ProbedOps {
    pub(crate) fn new(last: usize, ops: &[u32]) -> Self {
        let mut probes = vec![0; last].into_boxed_slice();
        for (number, &op) in (1_u32..).zip(ops) {
            if let Some(slot) = probes.get_mut(slot_of(op)) {
                *slot = number;
            }
        }
        return Self(probes);
    }

    pub(crate) fn probe_at(&self, op: usize) -> Option<usize> {
        return slot_of(self.0.get(op)? & !Settled::MASK).checked_sub(1);
    }

    pub(crate) fn settle(&mut self, op: u32, settled: Settled) {
        if let Some(slot) = self.0.get_mut(slot_of(op)) {
            *slot = *slot & !Settled::MASK | settled.0;
        }
    }

    pub(crate) fn any_settled(&self, op: usize) -> bool {
        return self
            .0
            .get(op)
            .is_some_and(|&slot| return slot & Settled::MASK != 0);
    }

    pub(crate) fn settled(&self, op: usize, value: bool) -> bool {
        return self
            .0
            .get(op)
            .is_some_and(|&slot| return Settled(slot).has(value));
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Handler(*const c_void);

impl Handler {
    pub(crate) const unsafe fn of(op: *const zend_op) -> Self {
        // SAFETY: the caller passes a live opcode.
        return Self(unsafe { (*op).handler });
    }

    pub(crate) unsafe fn install(self, op: *mut zend_op) {
        // SAFETY: the caller passes a live, writable opcode of the owner thread.
        unsafe { (*op).handler = self.0 };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Role {
    Line,
    Source,
    Watch,
    LoopEntry,
    FinallyEntry,
    PathEntry,
    PathExit,
    Landing,
}

impl Role {
    const fn bit(self) -> u8 {
        return match self {
            Self::Line => 1,
            Self::Source => 2,
            Self::Watch => 4,
            Self::LoopEntry => 8,
            Self::FinallyEntry => 16,
            Self::PathEntry => 32,
            Self::PathExit => 64,
            Self::Landing => 128,
        };
    }

    pub(crate) const fn name(self) -> &'static str {
        return match self {
            Self::Line => "Line",
            Self::Source => "Source",
            Self::Watch => "Watch",
            Self::LoopEntry => "LoopEntry",
            Self::FinallyEntry => "FinallyEntry",
            Self::PathEntry => "PathEntry",
            Self::PathExit => "PathExit",
            Self::Landing => "Landing",
        };
    }

    const ALL: [Self; 8] = [
        Self::Line,
        Self::Source,
        Self::Watch,
        Self::LoopEntry,
        Self::FinallyEntry,
        Self::PathEntry,
        Self::PathExit,
        Self::Landing,
    ];
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub(crate) struct Roles(u8);

impl Roles {
    pub(crate) const SIMPLE: Self =
        Self(Role::Line.bit() | Role::Landing.bit() | Role::LoopEntry.bit() | Role::Source.bit());

    pub(crate) const fn of(role: Role) -> Self {
        return Self(role.bit());
    }

    pub(crate) const fn contains(self, role: Role) -> bool {
        return self.0 & role.bit() != 0;
    }

    pub(crate) const fn insert(&mut self, role: Role) {
        self.0 |= role.bit();
    }

    pub(crate) const fn remove(&mut self, role: Role) {
        self.0 &= !role.bit();
    }

    pub(crate) const fn is_empty(self) -> bool {
        return self.0 == 0;
    }

    pub(crate) const fn within(self, others: Self) -> bool {
        return self.0 & !others.0 == 0;
    }

    pub(crate) fn iter(self) -> impl Iterator<Item = Role> {
        return Role::ALL
            .into_iter()
            .filter(move |&role| return self.contains(role));
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct FinallyEntry {
    pub(crate) outcome: u32,
    pub(crate) fast_call: u32,
}

#[derive(Debug, Clone)]
pub(crate) struct Probe {
    pub(crate) handler: Handler,
    pub(crate) line: Option<Line>,
    pub(crate) source: Option<u32>,
    pub(crate) watchers: u16,
    pub(crate) armed: Roles,
}

impl Probe {
    pub(crate) fn new(handler: Handler) -> Self {
        return Self {
            handler,
            line: None,
            source: None,
            watchers: 0,
            armed: Roles::default(),
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct LoopEntry {
    pub(crate) probe: u32,
    pub(crate) looped: u32,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct FinallyProbe {
    pub(crate) probe: u32,
    pub(crate) entry: FinallyEntry,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Landing {
    pub(crate) probe: u32,
    pub(crate) source: u32,
    pub(crate) outcome: u32,
}

#[derive(Debug)]
pub(crate) struct Unit {
    pub(crate) opcodes: Option<*mut zend_op>,
    pub(crate) file: FileId,
    pub(crate) function: FunctionId,
    pub(crate) ops: Box<[u32]>,
    pub(crate) probed: ProbedOps,
    pub(crate) probes: Box<[Probe]>,
    pub(crate) sources: Box<[SourceProbe]>,
    pub(crate) successors: Box<[Successor]>,
    pub(crate) producers: Box<[Producer]>,
    pub(crate) loop_roles: Box<[LoopRole]>,
    pub(crate) outcomes: Box<[OutcomeState]>,
    pub(crate) twins: Box<[(u32, u32)]>,
    pub(crate) entries: Box<[LoopEntry]>,
    pub(crate) landings: Box<[Landing]>,
    pub(crate) finals: Box<[FinallyProbe]>,
    pub(crate) paths: PathProbes,
    pub(crate) loops: Box<[LoopState]>,
    pub(crate) pending: usize,
}

impl Unit {
    pub(crate) fn covered(&self, hit: Hit) -> Option<Covered> {
        return match hit {
            Hit::Line(probe) => usize::try_from(probe)
                .ok()
                .and_then(|probe| return self.probes.get(probe))
                .and_then(|probe| return probe.line)
                .map(|line| return Covered::Line(self.file, line)),
            Hit::Outcome(number) => Some(Covered::Outcome(self.function, number)),
            Hit::Zero(number) => Some(Covered::Zero(self.function, number)),
            Hit::Second(number) => Some(Covered::Second(self.function, number)),
        };
    }

    pub(crate) fn op(&self, probe: u32) -> Option<u32> {
        return self.ops.get(slot_of(probe)).copied();
    }

    pub(crate) fn loop_entries(&self, probe: u32) -> impl Iterator<Item = u32> {
        let first = self
            .entries
            .partition_point(|entry| return entry.probe < probe);
        return self
            .entries
            .get(first..)
            .unwrap_or_default()
            .iter()
            .take_while(move |entry| return entry.probe == probe)
            .map(|entry| return entry.looped);
    }

    pub(crate) fn landing(&self, probe: u32) -> Option<Landing> {
        return self
            .landings
            .binary_search_by_key(&probe, |landing| return landing.probe)
            .ok()
            .and_then(|position| return self.landings.get(position))
            .copied();
    }

    pub(crate) fn finally_entry(&self, probe: u32) -> Option<FinallyEntry> {
        return self
            .finals
            .binary_search_by_key(&probe, |found| return found.probe)
            .ok()
            .and_then(|position| return self.finals.get(position))
            .map(|found| return found.entry);
    }

    pub(crate) unsafe fn arm(&mut self, probe: usize, role: Role, label: Handler) {
        let (Some(slot), Some(&op)) = (self.probes.get_mut(probe), self.ops.get(probe)) else {
            return;
        };
        if slot.armed.contains(role) {
            return;
        }
        slot.armed.insert(role);
        self.probed.settle(op, Settled::default());
        if let Some(opcodes) = self.opcodes {
            // SAFETY: the unit's op array is alive (`opcodes` is cleared by its destructor) and the
            // probe's opcode index is below `last`.
            unsafe { label.install(opcodes.wrapping_add(slot_of(op))) };
        }
    }

    pub(crate) unsafe fn disarm(&mut self, probe: usize, role: Role) {
        let (Some(slot), Some(&op)) = (self.probes.get_mut(probe), self.ops.get(probe)) else {
            return;
        };
        if !slot.armed.contains(role) {
            return;
        }
        slot.armed.remove(role);
        self.probed.settle(op, Settled::default());
        if slot.armed.is_empty()
            && let Some(opcodes) = self.opcodes
        {
            // SAFETY: as in `arm`.
            unsafe { slot.handler.install(opcodes.wrapping_add(slot_of(op))) };
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Reserved {
    Unknown,
    NoProbes,
    Unit(UnitId),
    Deferred(DeferredId),
}

impl Reserved {
    const TAG_BITS: u32 = 2;
    const TAG_MASK: usize = 0b11;
    const NO_PROBES: usize = 1;
    const UNIT: usize = 2;
    const DEFERRED: usize = 3;

    pub(crate) fn decode(raw: *mut c_void) -> Self {
        let raw = raw.addr();
        let Ok(id) = u32::try_from(raw.wrapping_shr(Self::TAG_BITS)) else {
            return Self::NoProbes;
        };
        return match raw & Self::TAG_MASK {
            Self::NO_PROBES => Self::NoProbes,
            Self::UNIT => Self::Unit(UnitId(id)),
            Self::DEFERRED => Self::Deferred(DeferredId(id)),
            _ => Self::Unknown,
        };
    }

    fn encode(self) -> *mut c_void {
        let tagged = |id: u32, tag: usize| return slot_of(id).wrapping_shl(Self::TAG_BITS) | tag;
        return ptr::without_provenance_mut(match self {
            Self::Unknown => 0,
            Self::NoProbes => Self::NO_PROBES,
            Self::Unit(UnitId(id)) => tagged(id, Self::UNIT),
            Self::Deferred(DeferredId(id)) => tagged(id, Self::DEFERRED),
        });
    }

    pub(crate) unsafe fn read(op_array: *const zend_op_array, slot: usize) -> Self {
        // SAFETY: the caller passes a live op array; reserved slots are plain pointer values.
        let reserved = unsafe { (*op_array).reserved };
        return reserved
            .get(slot)
            .map_or(Self::Unknown, |&raw| return Self::decode(raw));
    }

    pub(crate) unsafe fn write(self, op_array: *mut zend_op_array, slot: usize) {
        // SAFETY: the caller passes a live op array of the owner thread.
        let reserved = unsafe { &mut (*op_array).reserved };
        if let Some(entry) = reserved.get_mut(slot) {
            *entry = self.encode();
        }
    }
}

#[derive(Debug, Default)]
pub(crate) struct Units {
    slots: Vec<Option<Unit>>,
    free: Vec<UnitId>,
    by_opcodes: Map<usize, UnitId>,
}

impl Units {
    pub(crate) fn get(&self, id: UnitId) -> Option<&Unit> {
        return self.slots.get(slot_of(id.0)).and_then(Option::as_ref);
    }

    pub(crate) fn get_mut(&mut self, id: UnitId) -> Option<&mut Unit> {
        return self.slots.get_mut(slot_of(id.0)).and_then(Option::as_mut);
    }

    pub(crate) fn find(&self, opcodes: *const zend_op) -> Option<UnitId> {
        return self.by_opcodes.get(&opcodes.addr()).copied();
    }

    pub(crate) fn insert(&mut self, unit: Unit) -> Option<UnitId> {
        let key = unit.opcodes.map(<*mut zend_op>::addr);
        let id = if let Some(free) = self.free.pop() {
            *self.slots.get_mut(slot_of(free.0))? = Some(unit);
            free
        } else {
            let id = UnitId(next_id(self.slots.len())?);
            self.slots.push(Some(unit));
            id
        };
        if let Some(key) = key {
            self.by_opcodes.insert(key, id);
        }
        return Some(id);
    }

    pub(crate) fn live(&self) -> impl Iterator<Item = &Unit> {
        return self
            .slots
            .iter()
            .flatten()
            .filter(|unit| return unit.opcodes.is_some());
    }

    pub(crate) fn live_mut(&mut self) -> impl Iterator<Item = &mut Unit> {
        return self
            .slots
            .iter_mut()
            .flatten()
            .filter(|unit| return unit.opcodes.is_some());
    }

    pub(crate) fn count_live(&self) -> usize {
        return self.live().count();
    }

    fn release(&mut self, id: UnitId) {
        if let Some(slot) = self.slots.get_mut(slot_of(id.0)) {
            *slot = None;
            self.free.push(id);
        }
    }

    pub(crate) fn destroyed(&mut self, id: UnitId) {
        let Some(unit) = self.get_mut(id) else {
            return;
        };
        let key = unit.opcodes.take().map(<*mut zend_op>::addr);
        let orphan_without_hits = unit.pending == 0;
        if let Some(key) = key {
            self.by_opcodes.remove(&key);
        }
        if orphan_without_hits {
            self.release(id);
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Hit {
    Line(u32),
    Outcome(u32),
    Zero(u32),
    Second(u32),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct FiredRef {
    pub(crate) unit: UnitId,
    pub(crate) hit: Hit,
}

#[derive(Debug, Default)]
pub(crate) struct Fired {
    pub(crate) hits: Vec<FiredRef>,
    pub(crate) strays: Vec<FiredRef>,
    pub(crate) stopped: Vec<FiredRef>,
    pub(crate) collecting: bool,
    pub(crate) count: u64,
}

impl Fired {
    pub(crate) fn record(&mut self, id: UnitId, unit: &mut Unit, hit: Hit) {
        self.count = self.count.saturating_add(1);
        unit.pending = unit.pending.saturating_add(1);
        let list = if self.collecting {
            &mut self.hits
        } else {
            &mut self.strays
        };
        list.push(FiredRef { unit: id, hit });
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum FiredList {
    Hits,
    Strays,
    Stopped,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Fingerprint(u64);

impl Fingerprint {
    pub(crate) fn of(content: &[u8]) -> Self {
        return Self(FixedState::default().hash_one(content));
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Content {
    File(Fingerprint),
    Text(Sha256),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Source {
    Compiled(Content),
    Changed,
    Unreadable(String),
}

impl Source {
    fn next(current: Option<Self>, compiled: Result<Content, String>) -> Self {
        return match (current, compiled) {
            (None, Ok(content)) => Self::Compiled(content),
            (None | Some(Self::Compiled(_)), Err(error)) => Self::Unreadable(error),
            (Some(Self::Compiled(first)), Ok(then)) if first != then => Self::Changed,
            (Some(kept), _) => kept,
        };
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Unmodelled {
    pub(crate) message: String,
}

impl fmt::Display for Unmodelled {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(
            f,
            "{}",
            Explained {
                code: Code::SnapshotFailed,
                text: &self.message
            }
        );
    }
}

#[derive(Debug)]
pub(crate) struct FileRecord {
    pub(crate) path: FilePath,
    pub(crate) unmodelled: Option<Unmodelled>,
    pub(crate) source: Option<Source>,
    pub(crate) lines: BTreeSet<Line>,
    pub(crate) functions: BTreeMap<FunctionKey, FunctionId>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub(crate) struct FunctionId(pub(crate) u32);

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct PlannedOutcome {
    pub(crate) site: OpIndex,
    pub(crate) line: Line,
    pub(crate) kind: EdgeKind,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct PlannedLoop {
    pub(crate) site: Option<OpIndex>,
    pub(crate) line: Line,
    pub(crate) shape: LoopShape,
    pub(crate) zero_possible: bool,
}

#[derive(Debug)]
pub(crate) enum Origin {
    Deferred(DeferredId),
    Kept(Box<FunctionInput>),
}

#[derive(Debug)]
pub(crate) struct FunctionRecord {
    pub(crate) file: FileId,
    pub(crate) key: FunctionKey,
    pub(crate) outcomes: Box<[PlannedOutcome]>,
    pub(crate) loops: Box<[PlannedLoop]>,
    pub(crate) paths: Option<Result<PathPlan, PathGap>>,
    pub(crate) origin: Origin,
}

impl FileRecord {
    pub(crate) fn compiled_from(&mut self, compiled: Result<Content, String>) {
        self.source = Some(Source::next(self.source.take(), compiled));
    }

    pub(crate) fn give_up(&mut self, message: String) {
        self.unmodelled.get_or_insert(Unmodelled { message });
    }

    pub(crate) const fn modelled(&self) -> bool {
        return self.unmodelled.is_none();
    }
}

#[derive(Debug, Default)]
pub(crate) struct Files {
    records: Vec<FileRecord>,
    names: Vec<OnceCell<Key>>,
    by_path: Map<FilePath, FileId>,
    functions: Vec<FunctionRecord>,
    function_names: Vec<OnceCell<Key>>,
}

#[derive(Debug, Clone, Copy)]
pub(crate) struct Records<'e> {
    pub(crate) files: &'e [FileRecord],
    pub(crate) functions: &'e [FunctionRecord],
}

impl<'e> Records<'e> {
    pub(crate) fn function(self, id: FunctionId) -> Option<&'e FunctionRecord> {
        return self.functions.get(slot_of(id.0));
    }
}

impl Files {
    pub(crate) fn intern(&mut self, path: FilePath) -> Option<FileId> {
        if let Some(&id) = self.by_path.get(&path) {
            return Some(id);
        }
        let id = FileId(next_id(self.records.len())?);
        self.records.push(FileRecord {
            path: path.clone(),
            unmodelled: None,
            source: None,
            lines: BTreeSet::new(),
            functions: BTreeMap::new(),
        });
        self.names.push(OnceCell::new());
        self.by_path.insert(path, id);
        return Some(id);
    }

    pub(crate) fn get(&self, id: FileId) -> Option<&FileRecord> {
        return self.records.get(slot_of(id.0));
    }

    pub(crate) fn get_mut(&mut self, id: FileId) -> Option<&mut FileRecord> {
        return self.records.get_mut(slot_of(id.0));
    }

    pub(crate) fn find(&self, path: &str) -> Option<FileId> {
        return self.by_path.get(path).copied();
    }

    pub(crate) fn records(&self) -> Records<'_> {
        return Records {
            files: &self.records,
            functions: &self.functions,
        };
    }

    pub(crate) fn function(&self, id: FunctionId) -> Option<&FunctionRecord> {
        return self.functions.get(slot_of(id.0));
    }

    pub(crate) fn function_key(&self, function: FunctionId) -> Option<*mut zend_string> {
        let cell = self.function_names.get(slot_of(function.0))?;
        if let Some(name) = cell.get() {
            return Some(name.get());
        }
        let record = self.function(function)?;
        let file = &self.get(record.file)?.path;
        let name = Key::new(record.key.in_file(file).to_string().as_bytes())?;
        return Some(cell.get_or_init(|| return name).get());
    }

    pub(crate) fn path_key(&self, file: FileId) -> Option<*mut zend_string> {
        let cell = self.names.get(slot_of(file.0))?;
        if let Some(name) = cell.get() {
            return Some(name.get());
        }
        let name = Key::new(&self.get(file)?.path.to_bytes())?;
        return Some(cell.get_or_init(|| return name).get());
    }

    pub(crate) fn plan_paths(&mut self, id: FunctionId, paths: Result<PathPlan, PathGap>) {
        if let Some(record) = self.functions.get_mut(slot_of(id.0)) {
            record.paths = Some(paths);
        }
    }

    pub(crate) fn find_function(&self, file: FileId, key: &FunctionKey) -> Option<FunctionId> {
        return self.get(file)?.functions.get(key).copied();
    }

    pub(crate) fn add_function(&mut self, record: FunctionRecord) -> Option<FunctionId> {
        let id = FunctionId(next_id(self.functions.len())?);
        let file = self.records.get_mut(slot_of(record.file.0))?;
        file.functions.insert(record.key.clone(), id);
        self.functions.push(record);
        self.function_names.push(OnceCell::new());
        return Some(id);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub(crate) enum Covered {
    Line(FileId, Line),
    Outcome(FunctionId, u32),
    Zero(FunctionId, u32),
    Second(FunctionId, u32),
}

impl Covered {
    const fn variant(self) -> u8 {
        return match self {
            Self::Line(..) => 0,
            Self::Outcome(..) => 1,
            Self::Zero(..) => 2,
            Self::Second(..) => 3,
        };
    }
}

impl Ordered for Covered {
    fn order(self) -> u64 {
        let (owner, number) = match self {
            Self::Line(FileId(file), line) => (file, line.get()),
            Self::Outcome(FunctionId(function), number)
            | Self::Zero(FunctionId(function), number)
            | Self::Second(FunctionId(function), number) => (function, number),
        };
        return u64::from(self.variant()).wrapping_shl(ID_BITS.wrapping_add(32))
            | u64::from(owner).wrapping_shl(32)
            | u64::from(number);
    }

    fn from_order(order: u64) -> Option<Self> {
        let part = |shift: u32, mask: u64| {
            return u32::try_from(order.wrapping_shr(shift) & mask).ok();
        };
        let (variant, owner, number) = (
            part(ID_BITS.wrapping_add(32), 0b11)?,
            part(32, ID_LIMIT.wrapping_sub(1).into())?,
            part(0, 0xffff_ffff)?,
        );
        return match variant {
            0 => Line::new(number).map(|line| return Self::Line(FileId(owner), line)),
            1 => Some(Self::Outcome(FunctionId(owner), number)),
            2 => Some(Self::Zero(FunctionId(owner), number)),
            3 => Some(Self::Second(FunctionId(owner), number)),
            _ => None,
        };
    }
}

pub(crate) trait Ordered: Sized {
    fn order(self) -> u64;
    fn from_order(order: u64) -> Option<Self>;
}

#[derive(Debug, Default)]
struct Ascending(Vec<u8>);

impl Ascending {
    const MORE: u8 = 0x80;
    const BITS: u32 = 7;

    fn append(&mut self, orders: &[u64]) -> Range<usize> {
        let start = self.0.len();
        let mut previous = 0_u64;
        for &order in orders {
            let mut rest = order.wrapping_sub(previous);
            previous = order;
            loop {
                let [low, ..] = rest.to_le_bytes();
                rest = rest.wrapping_shr(Self::BITS);
                if rest == 0 {
                    self.0.push(low & !Self::MORE);
                    break;
                }
                self.0.push(low | Self::MORE);
            }
        }
        return start..self.0.len();
    }

    fn read(&self, range: Range<usize>) -> impl Iterator<Item = u64> {
        let mut bytes = self.0.get(range).unwrap_or_default().iter();
        let mut previous = 0_u64;
        return core::iter::from_fn(move || {
            let mut delta = 0_u64;
            let mut shift = 0_u32;
            loop {
                let &byte = bytes.next()?;
                delta |= u64::from(byte & !Self::MORE).wrapping_shl(shift);
                if byte & Self::MORE == 0 {
                    previous = previous.wrapping_add(delta);
                    return Some(previous);
                }
                shift = shift.wrapping_add(Self::BITS);
            }
        });
    }
}

#[derive(Debug)]
struct Attributed {
    subject: Arc<Subject>,
    first: Range<usize>,
    later: Vec<Range<usize>>,
}

impl Attributed {
    fn runs(&self) -> impl Iterator<Item = Range<usize>> {
        return core::iter::once(&self.first).chain(&self.later).cloned();
    }
}

#[derive(Debug)]
pub(crate) struct Attribution<T> {
    subjects: Vec<Attributed>,
    by_subject: Map<Arc<Subject>, usize>,
    items: Ascending,
    kind: PhantomData<fn() -> T>,
}

impl<T> Default for Attribution<T> {
    fn default() -> Self {
        return Self {
            subjects: Vec::new(),
            by_subject: Map::default(),
            items: Ascending::default(),
            kind: PhantomData,
        };
    }
}

impl<T: Ordered> Attribution<T> {
    pub(crate) fn attribute(&mut self, subject: Subject, orders: &[u64]) {
        let Some(&position) = self.by_subject.get(&subject) else {
            let subject = Arc::new(subject);
            self.by_subject
                .insert(Arc::clone(&subject), self.subjects.len());
            self.subjects.push(Attributed {
                subject,
                first: self.items.append(orders),
                later: Vec::new(),
            });
            return;
        };
        let Some(attributed) = self.subjects.get_mut(position) else {
            return;
        };
        let mut known: Vec<u64> = attributed
            .runs()
            .flat_map(|run| return self.items.read(run))
            .collect();
        known.sort_unstable();
        let new: Vec<u64> = orders
            .iter()
            .copied()
            .filter(|order| return known.binary_search(order).is_err())
            .collect();
        if !new.is_empty() {
            attributed.later.push(self.items.append(&new));
        }
    }

    pub(crate) fn subjects(&self) -> impl ExactSizeIterator<Item = &Subject> {
        return self
            .subjects
            .iter()
            .map(|attributed| return &*attributed.subject);
    }

    pub(crate) fn items(&self, subject: usize) -> impl Iterator<Item = T> {
        return self
            .subjects
            .get(subject)
            .into_iter()
            .flat_map(Attributed::runs)
            .flat_map(|run| return self.items.read(run))
            .filter_map(T::from_order);
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Verdict {
    Measure(FileId),
    MeasureEval { compiled: FilePath },
    Skip(Rc<SkipReason>),
    Off,
}

#[derive(Debug)]
pub(crate) struct Request {
    pub(crate) environment: Environment,
    pub(crate) selection: Option<Selection>,
    pub(crate) settings: Option<Settings>,
    pub(crate) pattern: Option<Pattern>,
    pub(crate) path_coverage: bool,
    pub(crate) decisions: Map<Box<[u8]>, Verdict>,
    pub(crate) directories: Directories,
    pub(crate) problem: Option<OffReason>,
}

#[derive(Debug, Default)]
pub(crate) struct Counters {
    pub(crate) probes_installed: u64,
    pub(crate) probes_rearmed: u64,
    pub(crate) watches_installed: u64,
    pub(crate) pending_discards: u64,
    pub(crate) jump_table_files: u64,
}

impl Counters {
    pub(crate) fn discarded(&mut self, count: usize) {
        self.pending_discards = self
            .pending_discards
            .saturating_add(u64::try_from(count).unwrap_or(u64::MAX));
    }
}

#[derive(Debug, Default)]
pub(crate) struct Scratch {
    pub(crate) op_arrays: Vec<*mut zend_op_array>,
    pub(crate) orders: Vec<u64>,
    pub(crate) covered: Vec<Covered>,
    pub(crate) files: Vec<FileId>,
}

#[derive(Debug)]
pub(crate) struct Engine {
    pub(crate) slot: usize,
    pub(crate) label: Option<Handler>,
    pub(crate) request: Option<Request>,
    pub(crate) units: Units,
    pub(crate) files: Files,
    pub(crate) deferrals: Deferrals,
    pub(crate) attribution: Attribution<Covered>,
    pub(crate) paths: PathRecorder,
    pub(crate) fired: Fired,
    pub(crate) pending: Vec<Pending>,
    pub(crate) activations: Activations,
    pub(crate) completed_cycles: u64,
    pub(crate) counters: Counters,
    pub(crate) scratch: Scratch,
    pub(crate) hits: Hits,
}

impl Engine {
    pub(crate) fn new(slot: usize) -> Self {
        return Self {
            slot,
            label: None,
            request: None,
            units: Units::default(),
            files: Files::default(),
            deferrals: Deferrals::default(),
            attribution: Attribution::default(),
            paths: PathRecorder::default(),
            fired: Fired::default(),
            pending: Vec::new(),
            activations: Activations::default(),
            completed_cycles: 0,
            counters: Counters::default(),
            scratch: Scratch::default(),
            hits: Hits::default(),
        };
    }

    pub(crate) const fn list(&mut self, list: FiredList) -> &mut Vec<FiredRef> {
        return match list {
            FiredList::Hits => &mut self.fired.hits,
            FiredList::Strays => &mut self.fired.strays,
            FiredList::Stopped => &mut self.fired.stopped,
        };
    }

    pub(crate) fn order_fired(&mut self, list: FiredList) {
        let mut orders = core::mem::take(&mut self.scratch.orders);
        orders.clear();
        let refs = core::mem::take(self.list(list));
        orders.extend(refs.iter().filter_map(|fired| {
            return self
                .units
                .get(fired.unit)?
                .covered(fired.hit)
                .map(Covered::order);
        }));
        *self.list(list) = refs;
        orders.sort_unstable();
        orders.dedup();
        self.scratch.orders = orders;
    }

    pub(crate) fn attribute_strays(&mut self, bucket: Bucket) {
        self.attribute_paths(bucket.clone());
        self.order_fired(FiredList::Strays);
        let Self {
            scratch,
            attribution,
            ..
        } = self;
        if !scratch.orders.is_empty() {
            attribution.attribute(Subject::Bucket(bucket), &scratch.orders);
        }
        self.rearm(FiredList::Strays);
    }

    pub(crate) fn rearm(&mut self, list: FiredList) {
        let refs = core::mem::take(self.list(list));
        let label = self
            .label
            .filter(|_| return COLLECTION.disabled().is_none());
        for fired in &refs {
            let Some(unit) = self.units.get_mut(fired.unit) else {
                continue;
            };
            unit.pending = unit.pending.saturating_sub(1);
            if unit.opcodes.is_none() {
                if unit.pending == 0 {
                    self.units.release(fired.unit);
                }
                continue;
            }
            if let Some(label) = label {
                // SAFETY: the unit is alive, so its opcodes are; the hit names the unit's own probes.
                unsafe { unit.rearm(fired.hit, label) };
            }
        }
        self.counters.probes_rearmed = self
            .counters
            .probes_rearmed
            .saturating_add(u64::try_from(refs.len()).unwrap_or(u64::MAX));
        let mut emptied = refs;
        emptied.clear();
        *self.list(list) = emptied;
    }

    pub(crate) fn rearm_all(&mut self) {
        self.drop_pending();
        self.forget_activations();
        self.paths.cut_all();
        self.rearm(FiredList::Hits);
        self.rearm(FiredList::Strays);
        self.rearm(FiredList::Stopped);
    }

    pub(crate) fn problem(&self) -> Option<&OffReason> {
        return self
            .request
            .as_ref()
            .and_then(|request| return request.problem.as_ref());
    }

    pub(crate) fn set_problem(&mut self, reason: OffReason) {
        if let Some(request) = self.request.as_mut()
            && request.problem.is_none()
        {
            request.problem = Some(reason);
        }
    }

    pub(crate) fn eval_file(&mut self, compiled: &FilePath, sha256: Sha256) -> Option<FileId> {
        let path: FilePath = eval_source(compiled.as_str(), &sha256).parse().ok()?;
        let name = path.to_bytes().into();
        let file = self.files.intern(path)?;
        self.files
            .get_mut(file)?
            .compiled_from(Ok(Content::Text(sha256)));
        self.request
            .as_mut()?
            .decisions
            .insert(name, Verdict::Measure(file));
        return Some(file);
    }

    pub(crate) fn measuring(&self) -> bool {
        return self.label.is_some()
            && self
                .request
                .as_ref()
                .is_some_and(|request| return request.selection.is_some());
    }

    pub(crate) fn restore_every_probe(&mut self) {
        self.pending.clear();
        self.forget_activations();
        self.paths.clear();
        for unit in self.units.live_mut() {
            let Some(opcodes) = unit.opcodes else {
                continue;
            };
            unit.restore_producers();
            for (probe, &op) in unit.probes.iter_mut().zip(&unit.ops) {
                probe.watchers = 0;
                if probe.armed.is_empty() {
                    continue;
                }
                probe.armed = Roles::default();
                // SAFETY: the unit is alive, so its opcodes are; `op` is below `last`.
                unsafe { probe.handler.install(opcodes.wrapping_add(slot_of(op))) };
            }
        }
    }
}

struct EngineCell {
    engine: UnsafeCell<Option<Engine>>,
    busy: AtomicBool,
}

// SAFETY: the engine is only touched on the owner thread (the first thread that ran a request; on
// NTS builds the only thread): `with_engine` refuses other threads once a second thread exists, and
// before that no other thread runs PHP code. `busy` rejects re-entrant access, so at most one
// mutable reference exists at a time.
unsafe impl Sync for EngineCell {}

static ENGINE: EngineCell = EngineCell {
    engine: UnsafeCell::new(None),
    busy: AtomicBool::new(false),
};

fn enter() {
    assert!(
        !threads::foreign(),
        "opcov state touched from a thread that does not own the probes"
    );
    let entered = if ZTS {
        !ENGINE.busy.swap(true, Ordering::Acquire)
    } else {
        let free = !ENGINE.busy.load(Ordering::Relaxed);
        ENGINE.busy.store(true, Ordering::Relaxed);
        free
    };
    assert!(entered, "opcov state entered re-entrantly");
}

pub(crate) fn with_engine<R>(body: impl FnOnce(&mut Engine) -> R) -> Option<R> {
    enter();
    let result = panic::catch_unwind(AssertUnwindSafe(|| {
        // SAFETY: `enter` established that this is the owner thread and that no other reference
        // to the engine is live; the reference does not escape `body`.
        let engine = unsafe { &mut *ENGINE.engine.get() };
        return engine.as_mut().map(body);
    }));
    ENGINE.busy.store(false, Ordering::Release);
    return result.unwrap_or_else(|payload| panic::resume_unwind(payload));
}

pub(crate) fn with_idle_engine<R>(body: impl FnOnce(&mut Engine) -> Option<R>) -> Option<R> {
    if threads::foreign() || ENGINE.busy.load(Ordering::Relaxed) {
        return None;
    }
    // SAFETY: this is the owner thread and `busy` is clear, so no other reference is live; `body`
    // calls neither PHP nor `with_engine`, so none is made while it runs.
    let engine = unsafe { &mut *ENGINE.engine.get() };
    return engine.as_mut().and_then(body);
}

pub(crate) fn install(engine: Engine) {
    enter();
    // SAFETY: as in `with_engine`; called once from module startup before any request.
    unsafe { *ENGINE.engine.get() = Some(engine) };
    ENGINE.busy.store(false, Ordering::Release);
}

pub(crate) fn uninstall() {
    enter();
    // SAFETY: as in `with_engine`; called once from module shutdown, after the probes are unregistered.
    let engine = unsafe { (*ENGINE.engine.get()).take() };
    ENGINE.busy.store(false, Ordering::Release);
    drop(engine);
}

pub(crate) fn after_panic() {
    if threads::foreign() || ENGINE.busy.load(Ordering::Acquire) {
        return;
    }
    with_engine(|engine| {
        engine.fired.collecting = false;
        engine.restore_every_probe();
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    fn file(content: &[u8]) -> Content {
        return Content::File(Fingerprint::of(content));
    }

    #[test]
    fn a_file_compiled_again_from_the_same_bytes_keeps_its_content() {
        let first = Source::next(None, Ok(file(b"<?php echo 1;")));
        assert_eq!(
            Source::next(Some(first.clone()), Ok(file(b"<?php echo 1;"))),
            first
        );
    }

    #[test]
    fn a_file_compiled_again_from_other_bytes_is_changed_for_good() {
        let first = Source::next(None, Ok(file(b"<?php echo 1;")));
        let changed = Source::next(Some(first), Ok(file(b"<?php echo 2;")));
        assert_eq!(changed, Source::Changed);
        assert_eq!(
            Source::next(Some(changed), Ok(file(b"<?php echo 1;"))),
            Source::Changed
        );
    }

    #[test]
    fn an_unreadable_compilation_is_kept_as_the_reason() {
        let unreadable = Source::next(None, Err(String::from("gone")));
        assert_eq!(unreadable, Source::Unreadable(String::from("gone")));
        assert_eq!(
            Source::next(Some(unreadable.clone()), Ok(file(b"<?php"))),
            unreadable
        );
    }

    #[test]
    fn fingerprints_tell_apart_contents_that_differ_in_one_byte_or_in_length() {
        let base = vec![b'a'; 4096];
        let mut flipped = base.clone();
        if let Some(byte) = flipped.get_mut(2048) {
            *byte = b'b';
        }
        assert_ne!(Fingerprint::of(&base), Fingerprint::of(&flipped));
        assert_ne!(Fingerprint::of(&base), Fingerprint::of(&base[..4095]));
        assert_eq!(Fingerprint::of(&base), Fingerprint::of(&base.clone()));
    }

    #[test]
    fn covered_items_sort_by_their_order_as_they_compare_and_round_trip() {
        let line = |number| return Line::new(number).unwrap();
        let mut items = vec![
            Covered::Second(FunctionId(0), 0),
            Covered::Line(FileId(ID_LIMIT - 1), line(u32::MAX)),
            Covered::Outcome(FunctionId(2), 1),
            Covered::Line(FileId(1), line(9)),
            Covered::Zero(FunctionId(ID_LIMIT - 1), u32::MAX),
            Covered::Outcome(FunctionId(2), 0),
            Covered::Line(FileId(1), line(1)),
        ];
        let mut by_order = items.clone();
        by_order.sort_unstable_by_key(|item| return item.order());
        items.sort_unstable();
        assert_eq!(by_order, items);
        for item in items {
            assert_eq!(Covered::from_order(item.order()), Some(item));
        }
    }

    #[test]
    fn ascending_orders_read_back_as_they_were_appended() {
        let lists: [&[u64]; 4] = [
            &[0, 1, 127, 128, 16_383, 16_384],
            &[],
            &[u64::MAX],
            &[5, u64::from(u32::MAX), 1 << 62, u64::MAX - 1, u64::MAX],
        ];
        let mut ascending = Ascending::default();
        let ranges = lists.map(|orders| return ascending.append(orders));
        for (orders, range) in lists.iter().zip(ranges) {
            assert_eq!(ascending.read(range).collect::<Vec<_>>(), *orders);
        }
    }

    #[test]
    fn a_subject_attributed_twice_keeps_the_union_of_its_items() {
        let line = |number| return Covered::Line(FileId(1), Line::new(number).unwrap());
        let mut attribution = Attribution::<Covered>::default();
        let test = |name: &str| return Subject::Test(name.to_owned());
        attribution.attribute(test("a"), &[line(1).order(), line(4).order()]);
        attribution.attribute(test("b"), &[line(9).order()]);
        attribution.attribute(test("a"), &[line(2).order(), line(4).order()]);
        let stored = attribution.items.0.len();
        attribution.attribute(test("a"), &[line(1).order(), line(2).order()]);
        assert_eq!(
            attribution.items.0.len(),
            stored,
            "hits a subject already has are not stored again"
        );
        let found: Vec<(Subject, Vec<Covered>)> = attribution
            .subjects()
            .zip(0..)
            .map(|(subject, at)| return (subject.clone(), attribution.items(at).collect()))
            .collect();
        assert_eq!(
            found,
            [
                (test("a"), vec![line(1), line(4), line(2)]),
                (test("b"), vec![line(9)])
            ]
        );
    }

    #[test]
    fn the_parts_of_a_unit_are_packed() {
        assert_eq!(size_of::<Probe>(), 24);
        assert_eq!(size_of::<SourceProbe>(), 24);
        assert_eq!(size_of::<Successor>(), 8);
        assert_eq!(size_of::<OutcomeState>(), 4);
    }
}
