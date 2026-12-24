use core::{num::NonZeroU32, ops::Range};

use opcov_core::{
    cfg::{
        BlockFlag, BlockId, Branch, Function, LoopShape, LoopTest, OpIndex, Opcode, Origin,
        OutcomeSite, PathPlan, Plan,
    },
    report::OutcomeId,
};
use opcov_sys::{
    IS_SMART_BRANCH_JMPNZ, IS_SMART_BRANCH_JMPZ, IS_TMP_VAR, OPCOV_CATCH_MATCHES, OPCOV_CATCH_NEXT,
    opcov_branch_null, opcov_branch_set, opcov_branch_truth, opcov_catch, opcov_constant_truth,
    opcov_fast_call_threw, opcov_fast_call_var, opcov_foreach_assigns_quietly, opcov_foreach_fills,
    opcov_foreach_next, opcov_foreach_started, opcov_match_target, zend_execute_data, zend_op,
    zend_op_array,
};

use crate::{
    engine::{
        Engine, FileId, FinallyEntry, FinallyProbe, Fired, FunctionId, Handler, Hit, Landing,
        LoopEntry, Map, Probe, ProbedOps, Role, Roles, Settled, Unit, UnitId,
    },
    guard::COLLECTION,
    lines::{Instr, ProbeSite},
    paths::{PathEntry, PathExit, PathProbes},
    snapshot::PHP,
};

#[cfg(feature = "engine-selftest")]
pub(crate) static FORCE_WATCH: std::sync::atomic::AtomicBool =
    std::sync::atomic::AtomicBool::new(false);

#[cfg(feature = "engine-selftest")]
fn forced_watch() -> bool {
    return FORCE_WATCH.load(std::sync::atomic::Ordering::Relaxed);
}

#[cfg(not(feature = "engine-selftest"))]
const fn forced_watch() -> bool {
    return false;
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Decision {
    Truth { jump_when: bool },
    Set,
    Null,
    Always,
    Table,
    Enter,
    Fetch,
    Catch,
    Watch,
}

impl Decision {
    const fn of(opcode: Opcode) -> Self {
        return match opcode {
            Opcode::Jmpz | Opcode::JmpzEx => Self::Truth { jump_when: false },
            Opcode::Jmpnz | Opcode::JmpnzEx | Opcode::JmpSet => Self::Truth { jump_when: true },
            Opcode::Coalesce => Self::Set,
            Opcode::JmpNull => Self::Null,
            Opcode::Jmp | Opcode::FastCall => Self::Always,
            Opcode::Match => Self::Table,
            Opcode::FeResetR | Opcode::FeResetRw => Self::Enter,
            Opcode::FeFetchR => Self::Fetch,
            Opcode::Catch => Self::Catch,
            _ => Self::Watch,
        };
    }

    const fn branch(self, value: bool) -> Option<Branch> {
        let jumps = match self {
            Self::Truth { jump_when } => value == jump_when,
            Self::Set | Self::Null => value,
            Self::Enter | Self::Fetch => !value,
            Self::Always | Self::Table | Self::Catch | Self::Watch => return None,
        };
        return Some(if jumps {
            Branch::Target
        } else {
            Branch::Fallthrough
        });
    }

    unsafe fn evaluate(self, frame: Frame) -> Option<bool> {
        // SAFETY: the caller passes the frame and opline the VM is executing; the evaluators only
        // read the opcode's operands and never run user code.
        let raw = unsafe {
            match self {
                Self::Truth { .. } => opcov_branch_truth(frame.execute_data, frame.opline),
                Self::Set => opcov_branch_set(frame.execute_data, frame.opline),
                Self::Null => opcov_branch_null(frame.execute_data, frame.opline),
                Self::Fetch => opcov_foreach_next(frame.execute_data, frame.opline),
                Self::Enter => {
                    return opcov_foreach_fills(frame.execute_data, frame.opline).then_some(true);
                }
                Self::Always | Self::Table | Self::Catch | Self::Watch => {
                    return None;
                }
            }
        };
        return match raw {
            0 => Some(false),
            1 => Some(true),
            _ => None,
        };
    }

    unsafe fn runs_no_code(self, value: bool, frame: Frame) -> bool {
        // SAFETY: the caller passes the frame and opline the VM is executing; only the type of the
        // loop variable is read.
        return self != Self::Fetch
            || !value
            || unsafe { opcov_foreach_assigns_quietly(frame.execute_data, frame.opline) };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Successor {
    pub(crate) probe: u32,
    tagged_outcome: u32,
}

impl Successor {
    const LANDS: u32 = 1 << 31;
    const TARGET: u32 = 1 << 29;
    const FALLTHROUGH: u32 = 2 << 29;
    const BRANCH: u32 = Self::TARGET | Self::FALLTHROUGH;
    const OUTCOME: u32 = Self::TARGET - 1;

    fn new(probe: u32, outcome: u32, branch: Branch) -> Option<Self> {
        return (outcome <= Self::OUTCOME).then(|| {
            return Self {
                probe,
                tagged_outcome: outcome | Self::tag(branch),
            };
        });
    }

    const fn tag(branch: Branch) -> u32 {
        return match branch {
            Branch::Target => Self::TARGET,
            Branch::Fallthrough => Self::FALLTHROUGH,
            Branch::Table => 0,
        };
    }

    pub(crate) const fn outcome(self) -> u32 {
        return self.tagged_outcome & Self::OUTCOME;
    }

    const fn takes(self, branch: Branch) -> bool {
        return self.tagged_outcome & Self::BRANCH == Self::tag(branch);
    }

    const fn lands(self) -> bool {
        return self.tagged_outcome & Self::LANDS != 0;
    }

    const fn landing(self) -> Self {
        return Self {
            tagged_outcome: self.tagged_outcome | Self::LANDS,
            ..self
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Producer {
    op: u32,
    smart_type: u8,
    smart: Handler,
    plain: Handler,
}

impl Producer {
    const fn plain_type(&self) -> u8 {
        return self.smart_type & !(IS_SMART_BRANCH_JMPZ | IS_SMART_BRANCH_JMPNZ);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Place(NonZeroU32);

impl Place {
    fn next<T>(items: &[T]) -> Option<Self> {
        return u32::try_from(items.len().checked_add(1)?)
            .ok()
            .and_then(NonZeroU32::new)
            .map(Self);
    }

    fn of<T>(self, items: &[T]) -> Option<&T> {
        return get(items, self.0.get().checked_sub(1)?);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum LoopRole {
    Skip { looped: u32, skip: u32 },
    Fetch { looped: u32, back: u32, exit: u32 },
    PreTest { looped: u32, back: u32, exit: u32 },
    PostTest { looped: u32, back: u32 },
}

impl LoopRole {
    const fn looped(self) -> u32 {
        return match self {
            Self::Skip { looped, .. }
            | Self::Fetch { looped, .. }
            | Self::PreTest { looped, .. }
            | Self::PostTest { looped, .. } => looped,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Placement {
    Source,
    Landings,
    Nowhere,
}

#[derive(Debug, Clone, Copy)]
pub(crate) struct SourceProbe {
    pub(crate) probe: u32,
    first_successor: u32,
    successors: u32,
    producer: Option<Place>,
    loop_role: Option<Place>,
    decision: Decision,
}

impl SourceProbe {
    fn successor_range(self) -> Range<usize> {
        let first = position(self.first_successor);
        return first..first.saturating_add(position(self.successors));
    }

    fn successors(self, all: &[Successor]) -> &[Successor] {
        return all.get(self.successor_range()).unwrap_or_default();
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Owner {
    Source(u32),
    Finally(u32),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct OutcomeState(u32);

impl OutcomeState {
    const SEEN: u32 = 1 << 31;
    const FINALLY: u32 = 1 << 30;
    const NUMBER: u32 = Self::FINALLY - 1;
    const UNOWNED: u32 = Self::NUMBER;

    const fn new(owner: Option<Owner>) -> Self {
        return Self(match owner {
            Some(Owner::Source(source)) => source & Self::NUMBER,
            Some(Owner::Finally(probe)) => (probe & Self::NUMBER) | Self::FINALLY,
            None => Self::UNOWNED,
        });
    }

    const fn owner(self) -> Option<Owner> {
        let number = self.0 & Self::NUMBER;
        if number == Self::UNOWNED {
            return None;
        }
        return Some(if self.0 & Self::FINALLY == 0 {
            Owner::Source(number)
        } else {
            Owner::Finally(number)
        });
    }

    const fn seen(self) -> bool {
        return self.0 & Self::SEEN != 0;
    }

    const fn see(&mut self) {
        self.0 |= Self::SEEN;
    }

    const fn forget(&mut self) {
        self.0 &= !Self::SEEN;
    }
}

#[derive(Debug, Clone, Copy)]
pub(crate) enum Fresh {
    Counted(u32),
    Uncounted,
}

impl Fresh {
    const fn any(self) -> bool {
        return !matches!(self, Self::Counted(0));
    }

    const fn entered(self) -> Self {
        return match self {
            Self::Counted(count) => Self::Counted(count.saturating_add(1)),
            Self::Uncounted => Self::Uncounted,
        };
    }

    const fn tested(self) -> Self {
        return match self {
            Self::Counted(count) => Self::Counted(count.saturating_sub(1)),
            Self::Uncounted => Self::Uncounted,
        };
    }

    const fn forgotten(self) -> Self {
        return match self {
            Self::Counted(_) => Self::Counted(0),
            Self::Uncounted => Self::Uncounted,
        };
    }
}

#[derive(Debug, Clone)]
pub(crate) struct LoopState {
    pub(crate) shape: LoopShape,
    pub(crate) zero_possible: bool,
    pub(crate) zero_seen: bool,
    pub(crate) second_seen: bool,
    pub(crate) source: Option<u32>,
    pub(crate) reset: Option<u32>,
    pub(crate) fresh: Fresh,
}

impl LoopState {
    const fn zero_wanted(&self) -> bool {
        return self.zero_possible && !self.zero_seen;
    }

    const fn wants_test(&self) -> bool {
        return !self.second_seen || (self.fresh.any() && self.zero_wanted());
    }

    const fn count_fresh(&mut self, fresh: Fresh) -> bool {
        let wanted = self.wants_test();
        self.fresh = fresh;
        return self.wants_test() != wanted;
    }

    const fn wants(&self, role: LoopRole) -> bool {
        return match role {
            LoopRole::Skip { .. } => self.zero_wanted(),
            LoopRole::Fetch { .. } => {
                !self.second_seen || (self.reset.is_none() && self.zero_wanted())
            }
            LoopRole::PreTest { .. } => self.wants_test(),
            LoopRole::PostTest { .. } => false,
        };
    }

    const fn saturated(&self) -> bool {
        return (self.zero_seen || !self.zero_possible) && self.second_seen;
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Pending {
    frame: usize,
    unit: UnitId,
    source: u32,
    started: Option<bool>,
}

#[derive(Debug, Default)]
pub(crate) struct Activations(Map<(usize, UnitId, u32), bool>);

impl Activations {
    pub(crate) fn clear(&mut self) {
        self.0.clear();
    }

    fn enter(&mut self, frame: usize, unit: UnitId, looped: u32) -> Option<bool> {
        return self.0.insert((frame, unit, looped), false);
    }

    fn iterate(&mut self, frame: usize, unit: UnitId, looped: u32) -> Option<bool> {
        return self.0.insert((frame, unit, looped), true);
    }

    fn leave(&mut self, frame: usize, unit: UnitId, looped: u32) -> Option<bool> {
        return self.0.remove(&(frame, unit, looped));
    }

    fn loops(&self) -> impl Iterator<Item = (UnitId, u32)> {
        return self
            .0
            .keys()
            .map(|&(_, unit, looped)| return (unit, looped));
    }

    fn forget(&mut self, unit: UnitId, looped: u32) {
        self.0
            .retain(|&(_, owner, which), _| return owner != unit || which != looped);
    }

    pub(crate) fn forget_unit(&mut self, unit: UnitId) {
        self.0.retain(|&(_, owner, _), _| return owner != unit);
    }
}

pub(crate) fn zero_possible(
    plan: &Plan,
    function: &Function,
    opcodes: *const zend_op,
) -> Box<[bool]> {
    return plan
        .loops()
        .iter()
        .map(|planned| {
            return match &planned.test {
                LoopTest::Foreach { .. } => true,
                LoopTest::PostTest { .. } => false,
                LoopTest::PreTest { test, .. } => function
                    .block(*test)
                    .and_then(|block| return usize::try_from(block.op_end().get()).ok())
                    .is_none_or(|op| {
                        // SAFETY: the caller passes the live opcodes of the function the plan
                        // describes; the test block's terminator lies within them.
                        let truth = unsafe { opcov_constant_truth(opcodes.wrapping_add(op)) };
                        return truth != 1;
                    }),
            };
        })
        .collect();
}

#[derive(Debug)]
struct Slots {
    index: Vec<u32>,
    probes: Vec<(u32, Probe)>,
    opcodes: *mut zend_op,
}

impl Slots {
    fn new(last: usize, opcodes: *mut zend_op) -> Self {
        return Self {
            index: vec![0; last],
            probes: Vec::new(),
            opcodes,
        };
    }

    fn at(&mut self, op: usize) -> Option<&mut Probe> {
        let entry = self.index.get_mut(op)?;
        if *entry == 0 {
            let number = u32::try_from(self.probes.len().checked_add(1)?).ok()?;
            // SAFETY: `op` indexes `index`, which has one entry per opcode of the op array; the
            // handler is the real one the reset installed.
            let handler = unsafe { Handler::of(self.opcodes.wrapping_add(op)) };
            self.probes
                .push((u32::try_from(op).ok()?, Probe::new(handler)));
            *entry = number;
        }
        return self
            .probes
            .get_mut(position(entry.checked_sub(1)?))
            .map(|(_, probe)| return probe);
    }

    fn finish(mut self) -> (ProbeIndex, Vec<u32>, Vec<Probe>) {
        self.probes.sort_unstable_by_key(|&(op, _)| return op);
        for (number, &(op, _)) in (1..).zip(&self.probes) {
            if let Some(entry) = self.index.get_mut(position(op)) {
                *entry = number;
            }
        }
        let (ops, probes) = self.probes.into_iter().unzip();
        return (ProbeIndex(self.index), ops, probes);
    }
}

struct ProbeIndex(Vec<u32>);

impl ProbeIndex {
    fn of(&self, op: usize) -> Option<u32> {
        return self
            .0
            .get(op)
            .copied()
            .and_then(|number| return number.checked_sub(1));
    }
}

type Target = (u32, usize, Branch);

struct Draft {
    site: usize,
    decision: Decision,
    successors: Vec<Target>,
    producer: Option<(usize, u8)>,
}

pub(crate) struct Built {
    pub(crate) ops: Box<[u32]>,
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
}

impl Built {
    pub(crate) fn into_unit(
        self,
        file: FileId,
        function: FunctionId,
        opcodes: *mut zend_op,
        last: usize,
    ) -> Unit {
        return Unit {
            opcodes: Some(opcodes),
            file,
            function,
            probed: ProbedOps::new(last, &self.ops),
            ops: self.ops,
            probes: self.probes,
            sources: self.sources,
            successors: self.successors,
            producers: self.producers,
            loop_roles: self.loop_roles,
            outcomes: self.outcomes,
            twins: self.twins,
            entries: self.entries,
            landings: self.landings,
            finals: self.finals,
            paths: self.paths,
            loops: self.loops,
            pending: 0,
        };
    }
}

pub(crate) struct Layout<'a> {
    pub(crate) op_array: *const zend_op_array,
    pub(crate) opcodes: *mut zend_op,
    pub(crate) last: usize,
    pub(crate) function: &'a Function,
    pub(crate) plan: &'a Plan,
    pub(crate) paths: Option<&'a PathPlan>,
    pub(crate) zero_possible: &'a [bool],
    pub(crate) lines: &'a [ProbeSite],
    pub(crate) instrs: &'a [Instr],
}

fn position(number: u32) -> usize {
    return usize::try_from(number).unwrap_or(usize::MAX);
}

fn op_position(op: OpIndex) -> usize {
    return position(op.get());
}

fn set_owner(owners: &mut [Option<Owner>], outcome: u32, owner: Owner) {
    if let Some(slot) = owners.get_mut(position(outcome)) {
        *slot = Some(owner);
    }
}

fn add_source_owner(
    owners: &mut [Option<Owner>],
    twins: &mut Vec<(u32, u32)>,
    outcome: u32,
    source: u32,
) {
    match owners.get(position(outcome)) {
        Some(Some(Owner::Source(_))) => twins.push((outcome, source)),
        Some(Some(Owner::Finally(_)) | None) | None => {
            set_owner(owners, outcome, Owner::Source(source));
        }
    }
}

fn owning_source(owners: &[Option<Owner>], outcome: OutcomeId) -> Option<u32> {
    return match owners.get(position(outcome.get()))? {
        Some(Owner::Source(source)) => Some(*source),
        Some(Owner::Finally(_)) | None => None,
    };
}

fn loop_role(planned: &LoopTest, looped: u32, owners: &[Option<Owner>]) -> Vec<(u32, LoopRole)> {
    let mut roles = Vec::new();
    let mut add = |outcome: OutcomeId, role: LoopRole| {
        if let Some(source) = owning_source(owners, outcome) {
            roles.push((source, role));
        }
    };
    match planned {
        LoopTest::Foreach { skip, back, exit } => {
            add(
                *skip,
                LoopRole::Skip {
                    looped,
                    skip: skip.get(),
                },
            );
            add(
                *back,
                LoopRole::Fetch {
                    looped,
                    back: back.get(),
                    exit: exit.get(),
                },
            );
        }
        LoopTest::PreTest { back, exit, .. } => add(
            *back,
            LoopRole::PreTest {
                looped,
                back: back.get(),
                exit: exit.get(),
            },
        ),
        LoopTest::PostTest { back, .. } => add(
            *back,
            LoopRole::PostTest {
                looped,
                back: back.get(),
            },
        ),
    }
    return roles;
}

impl Layout<'_> {
    fn block_start(&self, block: BlockId) -> Option<usize> {
        return self
            .function
            .block(block)
            .and_then(|found| return usize::try_from(found.op_start().get()).ok());
    }

    fn block_end(&self, block: BlockId) -> Option<usize> {
        return self
            .function
            .block(block)
            .and_then(|found| return usize::try_from(found.op_end().get()).ok());
    }

    unsafe fn producer(
        &self,
        block_start: usize,
        site: usize,
        opcode: Opcode,
    ) -> Option<(usize, u8)> {
        let wanted = match opcode {
            Opcode::Jmpz => IS_TMP_VAR | IS_SMART_BRANCH_JMPZ,
            Opcode::Jmpnz => IS_TMP_VAR | IS_SMART_BRANCH_JMPNZ,
            _ => return None,
        };
        let op = site.checked_sub(1).filter(|&op| return op >= block_start)?;
        // SAFETY: `op` lies within the block, below `last`.
        let result_type = unsafe { (*self.opcodes.wrapping_add(op)).result_type };
        return (result_type == wanted).then_some((op, result_type));
    }

    unsafe fn drafts(&self, slots: &mut Slots) -> (Vec<Draft>, Vec<(u32, usize)>) {
        let mut grouped: Vec<(BlockId, Vec<Target>)> = Vec::new();
        let mut finals = Vec::new();
        let mut planned: Vec<&OutcomeSite> = self
            .plan
            .outcomes()
            .iter()
            .chain(self.plan.twins())
            .collect();
        planned.sort_by_key(|outcome| {
            let to = match outcome.origin {
                Origin::Edge { to, .. } => to,
                Origin::FinallyEntry { block } => block,
            };
            return (outcome.site, to, outcome.kind);
        });
        for outcome in planned {
            let number = outcome.id.get();
            match outcome.origin {
                Origin::Edge { from, to, branch } => {
                    let Some(start) = self
                        .block_start(to)
                        .filter(|&start| return start < self.last)
                    else {
                        continue;
                    };
                    match grouped.last_mut() {
                        Some((last, successors)) if *last == from => {
                            successors.push((number, start, branch));
                        }
                        Some(_) | None => grouped.push((from, vec![(number, start, branch)])),
                    }
                }
                Origin::FinallyEntry { block } => {
                    if let Some(start) = self
                        .block_start(block)
                        .filter(|&start| return start < self.last)
                    {
                        slots.at(start);
                        finals.push((number, start));
                    }
                }
            }
        }
        let mut drafts = Vec::with_capacity(grouped.len());
        for (from, successors) in grouped {
            let (Some(start), Some(site)) = (self.block_start(from), self.block_end(from)) else {
                continue;
            };
            let Some(instr) = self.instrs.get(site).filter(|_| return site < self.last) else {
                continue;
            };
            slots.at(site);
            for &(_, target, _) in &successors {
                slots.at(target);
            }
            drafts.push(Draft {
                site,
                decision: Decision::of(instr.opcode),
                successors,
                // SAFETY: the block lies within the op array.
                producer: unsafe { self.producer(start, site, instr.opcode) },
            });
        }
        return (drafts, finals);
    }

    fn entries(&self, slots: &mut Slots) -> Vec<(usize, u32)> {
        let mut entry_ops = Vec::new();
        for (number, planned) in (0_u32..).zip(self.plan.loops()) {
            let LoopTest::PreTest { entries, .. } = &planned.test else {
                continue;
            };
            for &entry in entries {
                let Some(end) = self.block_end(entry).filter(|&end| return end < self.last) else {
                    continue;
                };
                let jumps = self
                    .instrs
                    .get(end)
                    .is_some_and(|instr| return Decision::of(instr.opcode) == Decision::Always);
                if jumps {
                    slots.at(end);
                    entry_ops.push((end, number));
                }
            }
        }
        return entry_ops;
    }

    fn path_ops(&self) -> impl Iterator<Item = usize> {
        return self.paths.into_iter().flat_map(|paths| {
            return paths
                .starts()
                .iter()
                .map(|start| return start.op)
                .chain(paths.exits().iter().copied())
                .map(op_position);
        });
    }

    fn path_probes(&self, index: &ProbeIndex) -> PathProbes {
        let Some(paths) = self.paths else {
            return PathProbes::default();
        };
        let entries = (0..)
            .zip(paths.starts())
            .filter_map(|(entry, start)| {
                return index.of(op_position(start.op)).map(|probe| {
                    return PathEntry {
                        probe,
                        entry,
                        kind: start.kind,
                    };
                });
            })
            .collect();
        let exits = paths
            .exits()
            .iter()
            .filter_map(|&exit| {
                let op = op_position(exit);
                return index.of(op).map(|probe| {
                    return PathExit {
                        probe,
                        returns_from_finally: self
                            .instrs
                            .get(op)
                            .is_some_and(|instr| return instr.opcode == Opcode::FastRet),
                    };
                });
            })
            .collect();
        return PathProbes { entries, exits };
    }

    fn source(
        &self,
        draft: &Draft,
        index: &ProbeIndex,
        successors: &mut Vec<Successor>,
        producers: &mut Vec<Producer>,
    ) -> Option<SourceProbe> {
        let probe = index.of(draft.site)?;
        let first = successors.len();
        let first_successor = u32::try_from(first).ok()?;
        successors.extend(
            draft
                .successors
                .iter()
                .filter_map(|&(outcome, start, branch)| {
                    return Successor::new(index.of(start)?, outcome, branch);
                }),
        );
        let producer = draft.producer.and_then(|(op, smart_type)| {
            let place = Place::next(producers)?;
            // SAFETY: `op` lies below `last`; the reset installed its real handler. The plain
            // handler is filled in by `prepare_producers` before the unit is armed.
            let handler = unsafe { Handler::of(self.opcodes.wrapping_add(op)) };
            producers.push(Producer {
                op: u32::try_from(op).ok()?,
                smart_type,
                smart: handler,
                plain: handler,
            });
            return Some(place);
        });
        return Some(SourceProbe {
            probe,
            first_successor,
            successors: u32::try_from(successors.len().checked_sub(first)?).ok()?,
            producer,
            loop_role: None,
            decision: draft.decision,
        });
    }

    unsafe fn attach_finals(
        &self,
        finals: Vec<(u32, usize)>,
        index: &ProbeIndex,
        owners: &mut [Option<Owner>],
    ) -> Box<[FinallyProbe]> {
        let mut attached = Vec::with_capacity(finals.len());
        for (outcome, start) in finals {
            let (Some(probe), Ok(finally_op)) = (index.of(start), u32::try_from(start)) else {
                continue;
            };
            // SAFETY: the caller passes the live op array this layout describes.
            let fast_call = unsafe { opcov_fast_call_var(self.op_array, finally_op) };
            if fast_call == u32::MAX {
                continue;
            }
            attached.push(FinallyProbe {
                probe,
                entry: FinallyEntry { outcome, fast_call },
            });
            set_owner(owners, outcome, Owner::Finally(probe));
        }
        attached.sort_unstable_by_key(|found| return found.probe);
        return attached.into_boxed_slice();
    }

    fn loops(
        &self,
        index: &ProbeIndex,
        entry_ops: &[(usize, u32)],
        owners: &[Option<Owner>],
        sources: &mut [SourceProbe],
    ) -> (Box<[LoopState]>, Vec<LoopRole>) {
        let mut loops = Vec::with_capacity(self.plan.loops().len());
        let mut all_roles = Vec::new();
        for (number, planned) in (0_u32..).zip(self.plan.loops()) {
            let roles = loop_role(&planned.test, number, owners);
            let mut tested_by = None;
            let mut reset = None;
            for (source, role) in roles {
                if matches!(role, LoopRole::Skip { .. }) {
                    reset = Some(source);
                } else {
                    tested_by = Some(source);
                }
                if let Some(found) = get_mut(sources, source) {
                    found.loop_role = Place::next(&all_roles);
                    all_roles.push(role);
                }
            }
            let entries = entry_ops
                .iter()
                .filter(|&&(op, looped)| return looped == number && index.of(op).is_some())
                .count();
            let fresh = match &planned.test {
                LoopTest::PreTest {
                    entries: planned, ..
                } if planned.len() != entries => Fresh::Uncounted,
                LoopTest::PreTest { .. } | LoopTest::Foreach { .. } | LoopTest::PostTest { .. } => {
                    Fresh::Counted(0)
                }
            };
            loops.push(LoopState {
                shape: planned.test.shape(),
                zero_possible: self
                    .zero_possible
                    .get(position(number))
                    .copied()
                    .unwrap_or(true),
                zero_seen: false,
                second_seen: false,
                source: tested_by,
                reset,
                fresh,
            });
        }
        return (loops.into_boxed_slice(), all_roles);
    }

    fn entered_once(&self) -> Vec<usize> {
        let blocks = self.function.blocks();
        let mut entered = vec![0_u32; blocks.len()];
        for edge in self.function.edges() {
            if let Some(count) = entered.get_mut(position(edge.to.get())) {
                *count = count.saturating_add(1);
            }
        }
        return blocks
            .iter()
            .zip(entered)
            .filter(|&(block, count)| {
                let flags = block.flags();
                let entered_otherwise = [BlockFlag::Start, BlockFlag::Catch, BlockFlag::Finally]
                    .into_iter()
                    .any(|flag| return flags.contains(flag));
                let runs_again = block
                    .ops()
                    .first()
                    .is_none_or(|op| return op.opcode == Opcode::YieldFrom);
                return count == 1 && !entered_otherwise && !runs_again;
            })
            .map(|(block, _)| return op_position(block.op_start()))
            .collect();
    }

    fn land(
        &self,
        ops: &[u32],
        probes: &[Probe],
        sources: &[SourceProbe],
        loop_roles: &[LoopRole],
        successors: &mut [Successor],
    ) -> Box<[Landing]> {
        if self.paths.is_some() {
            return Box::default();
        }
        let entered_once = self.entered_once();
        let mut landings = Vec::new();
        for (number, source) in (0..).zip(sources) {
            let skips_line = source.producer.is_some()
                && get(probes, source.probe).is_some_and(|slot| return slot.line.is_some());
            if skips_line {
                continue;
            }
            let repeated = match source
                .loop_role
                .and_then(|place| return place.of(loop_roles))
            {
                Some(&LoopRole::PostTest { back, .. }) => Some(back),
                _ => None,
            };
            let own = successors
                .get_mut(source.successor_range())
                .unwrap_or_default();
            for successor in own {
                let outcome = successor.outcome();
                let once = get(ops, successor.probe)
                    .is_some_and(|&op| return entered_once.binary_search(&position(op)).is_ok());
                if once && repeated != Some(outcome) {
                    *successor = successor.landing();
                    landings.push(Landing {
                        probe: successor.probe,
                        source: number,
                        outcome,
                    });
                }
            }
        }
        landings.sort_unstable_by_key(|landing| return landing.probe);
        return landings.into_boxed_slice();
    }

    pub(crate) unsafe fn build(&self) -> Built {
        let mut slots = Slots::new(self.last, self.opcodes);
        for site in self.lines {
            if let Some(slot) = slots.at(site.op) {
                slot.line = Some(site.line);
            }
        }
        // SAFETY: forwarded from the caller.
        let (drafts, finals) = unsafe { self.drafts(&mut slots) };
        let entry_ops = self.entries(&mut slots);
        for op in self.path_ops() {
            slots.at(op);
        }
        let (index, ops, mut probes) = slots.finish();
        let mut owners = vec![None; self.plan.outcomes().len()];
        let mut twins = Vec::new();
        let mut sources = Vec::with_capacity(drafts.len());
        let mut successors = Vec::with_capacity(
            drafts
                .iter()
                .map(|draft| return draft.successors.len())
                .sum(),
        );
        let mut producers = Vec::new();
        for draft in drafts {
            let Ok(number) = u32::try_from(sources.len()) else {
                break;
            };
            let Some(source) = self.source(&draft, &index, &mut successors, &mut producers) else {
                continue;
            };
            for successor in source.successors(&successors) {
                add_source_owner(&mut owners, &mut twins, successor.outcome(), number);
            }
            if let Some(slot) = get_mut(&mut probes, source.probe) {
                slot.source = Some(number);
            }
            sources.push(source);
        }
        // SAFETY: forwarded from the caller.
        let finals = unsafe { self.attach_finals(finals, &index, &mut owners) };
        let (loops, loop_roles) = self.loops(&index, &entry_ops, &owners, &mut sources);
        let landings = self.land(&ops, &probes, &sources, &loop_roles, &mut successors);
        let mut entries: Vec<LoopEntry> = entry_ops
            .iter()
            .filter_map(|&(op, looped)| {
                return index.of(op).map(|probe| return LoopEntry { probe, looped });
            })
            .collect();
        entries.sort_unstable_by_key(|entry| return (entry.probe, entry.looped));
        entries.dedup();
        twins.sort_unstable();
        return Built {
            ops: ops.into_boxed_slice(),
            probes: probes.into_boxed_slice(),
            sources: sources.into_boxed_slice(),
            successors: successors.into_boxed_slice(),
            producers: producers.into_boxed_slice(),
            loop_roles: loop_roles.into_boxed_slice(),
            outcomes: owners.into_iter().map(OutcomeState::new).collect(),
            twins: twins.into_boxed_slice(),
            entries: entries.into_boxed_slice(),
            landings,
            finals,
            paths: self.path_probes(&index),
            loops,
        };
    }
}

fn get<T>(items: &[T], number: u32) -> Option<&T> {
    return usize::try_from(number)
        .ok()
        .and_then(|at| return items.get(at));
}

fn get_mut<T>(items: &mut [T], number: u32) -> Option<&mut T> {
    return usize::try_from(number)
        .ok()
        .and_then(|at| return items.get_mut(at));
}

impl Unit {
    fn seen(&self, outcome: u32) -> bool {
        return get(&self.outcomes, outcome).is_none_or(|state| return state.seen());
    }

    pub(crate) fn successors(&self, source: SourceProbe) -> &[Successor] {
        return source.successors(&self.successors);
    }

    fn loop_role(&self, source: SourceProbe) -> Option<LoopRole> {
        return source.loop_role?.of(&self.loop_roles).copied();
    }

    fn role_of(&self, source: u32) -> Option<LoopRole> {
        return self.loop_role(*get(&self.sources, source)?);
    }

    fn successors_at(&self, source: SourceProbe, op: u32) -> impl Iterator<Item = Successor> {
        let probe = self
            .probed
            .probe_at(position(op))
            .and_then(|probe| return u32::try_from(probe).ok());
        return self
            .successors(source)
            .iter()
            .copied()
            .filter(move |successor| return Some(successor.probe) == probe);
    }

    fn placement(&self, source: SourceProbe) -> Placement {
        let loop_wants = self.loop_role(source).is_some_and(|role| {
            return get(&self.loops, role.looped()).is_some_and(|state| return state.wants(role));
        });
        if self.records_paths() || loop_wants {
            return Placement::Source;
        }
        let mut unseen = self
            .successors(source)
            .iter()
            .filter(|successor| return !self.seen(successor.outcome()))
            .peekable();
        if unseen.peek().is_none() {
            return Placement::Nowhere;
        }
        return if !forced_watch() && unseen.all(|successor| return successor.lands()) {
            Placement::Landings
        } else {
            Placement::Source
        };
    }

    fn settled(&self, source: SourceProbe) -> Settled {
        if self.records_paths() || forced_watch() {
            return Settled::default();
        }
        let (skip, zero_open, second_open) = match self.loop_role(source) {
            None => (None, false, false),
            Some(LoopRole::Skip { skip, .. }) => (Some(skip), false, false),
            Some(LoopRole::Fetch { looped, .. }) => {
                let Some(state) = get(&self.loops, looped) else {
                    return Settled::default();
                };
                (None, state.zero_wanted(), !state.second_seen)
            }
            Some(LoopRole::PreTest { .. } | LoopRole::PostTest { .. }) => {
                return Settled::default();
            }
        };
        let known = |value: bool| {
            return source.decision.branch(value).is_some_and(|branch| {
                let mut taken = self
                    .successors(source)
                    .iter()
                    .filter(|successor| return successor.takes(branch));
                return taken.next().is_none_or(|successor| {
                    let outcome = successor.outcome();
                    let teaches_the_loop = if value { second_open } else { zero_open };
                    return self.seen(outcome) && skip != Some(outcome) && !teaches_the_loop;
                }) && taken.next().is_none();
            });
        };
        return Settled::new(known(false), known(true));
    }

    pub(crate) unsafe fn knows(&self, op: usize, frame: Frame) -> bool {
        if !self.probed.any_settled(op) {
            return false;
        }
        // SAFETY: the caller passes the opline of a frame that runs this unit's opcodes.
        let opcode = unsafe { (*frame.opline).opcode };
        // SAFETY: as above.
        let value = unsafe { Decision::of(Opcode::decode(PHP, opcode)).evaluate(frame) };
        return value.is_some_and(|value| return self.probed.settled(op, value));
    }

    fn unsettle(&mut self, probe: u32) {
        if let Some(op) = self.op(probe) {
            self.probed.settle(op, Settled::default());
        }
    }

    fn see(&mut self, outcome: u32) -> bool {
        let Some(state) = get_mut(&mut self.outcomes, outcome) else {
            return false;
        };
        let newly_seen = !state.seen();
        state.see();
        return newly_seen;
    }

    unsafe fn land(&mut self, probe: u32) -> Option<u32> {
        let outcome = self.landing(probe)?.outcome;
        // SAFETY: forwarded from the caller; the unit is alive.
        unsafe { self.disarm(position(probe), Role::Landing) };
        return self.see(outcome).then_some(outcome);
    }

    pub(crate) unsafe fn decide(&self, source: u32, frame: Frame) -> Verdict {
        let (Some(opcodes), Some(&source), false) =
            (self.opcodes, get(&self.sources, source), forced_watch())
        else {
            return Verdict::Unknown;
        };
        let pick = |branch: Branch| -> Verdict {
            let mut found = self
                .successors(source)
                .iter()
                .filter(|successor| return successor.takes(branch));
            return match (found.next(), found.next()) {
                (Some(successor), None) => Verdict::Taken(*successor),
                (None, _) => Verdict::Untracked,
                (Some(_), Some(_)) => Verdict::Unknown,
            };
        };
        let op = frame.opline;
        // SAFETY: the frame and opline are the ones the VM is executing; the evaluators only read
        // the opcode's operands and never run user code.
        return unsafe {
            match source.decision {
                Decision::Truth { .. }
                | Decision::Set
                | Decision::Null
                | Decision::Enter
                | Decision::Fetch => source
                    .decision
                    .evaluate(frame)
                    .filter(|&value| return source.decision.runs_no_code(value, frame))
                    .and_then(|value| return source.decision.branch(value))
                    .map_or(Verdict::Unknown, pick),
                Decision::Always => pick(Branch::Target),
                Decision::Table => {
                    let target = opcov_match_target(frame.execute_data, op, opcodes);
                    u32::try_from(target).map_or(Verdict::Unknown, |target| {
                        return self
                            .successors_at(source, target)
                            .next()
                            .map_or(Verdict::Untracked, Verdict::Taken);
                    })
                }
                Decision::Catch => match opcov_catch(frame.execute_data, op) {
                    OPCOV_CATCH_MATCHES => pick(Branch::Fallthrough),
                    OPCOV_CATCH_NEXT => pick(Branch::Target),
                    _ => Verdict::Untracked,
                },
                Decision::Watch => Verdict::Unknown,
            }
        };
    }

    fn settle_firing(&mut self, source: u32) {
        let Some(&found) = get(&self.sources, source) else {
            return;
        };
        let Some((slot, &op)) = get(&self.probes, found.probe).zip(get(&self.ops, found.probe))
        else {
            return;
        };
        let settled = if slot.armed == Roles::of(Role::Source) {
            self.settled(found)
        } else {
            Settled::default()
        };
        self.probed.settle(op, settled);
    }

    unsafe fn set_producer(&mut self, source: u32, plain: bool) {
        let Some(producer) =
            get(&self.sources, source).and_then(|found| return found.producer?.of(&self.producers))
        else {
            return;
        };
        let Some(opcodes) = self.opcodes else {
            return;
        };
        let (result_type, handler) = if plain {
            (producer.plain_type(), producer.plain)
        } else {
            (producer.smart_type, producer.smart)
        };
        let op_index = position(producer.op);
        let op = opcodes.wrapping_add(op_index);
        // SAFETY: the unit is alive, so its opcodes are; the producer lies below `last`.
        unsafe { (*op).result_type = result_type };
        let labelled = self
            .probed
            .probe_at(op_index)
            .and_then(|probe| return self.probes.get_mut(probe))
            .is_some_and(|slot| {
                slot.handler = handler;
                return !slot.armed.is_empty();
            });
        if !labelled {
            // SAFETY: as above.
            unsafe { handler.install(op) };
        }
    }

    pub(crate) unsafe fn prepare_producers(&mut self, plain: &[(usize, Handler)]) {
        for producer in &mut self.producers {
            if let Some(&(_, handler)) = plain
                .iter()
                .find(|&&(op, _)| return op == position(producer.op))
            {
                producer.plain = handler;
            }
        }
    }

    pub(crate) fn producer_ops(&self) -> Vec<(usize, u8)> {
        return self
            .producers
            .iter()
            .map(|producer| return (position(producer.op), producer.plain_type()))
            .collect();
    }

    pub(crate) fn drop_producers(&mut self) {
        self.producers = Box::default();
    }

    pub(crate) fn restore_producers(&mut self) {
        let count = u32::try_from(self.sources.len()).unwrap_or(u32::MAX);
        for source in 0..count {
            // SAFETY: the unit is alive (or its opcodes are cleared and nothing is written).
            unsafe { self.set_producer(source, false) };
        }
    }

    unsafe fn settle_source(&mut self, source: u32, label: Handler) {
        let Some(&found) = get(&self.sources, source) else {
            return;
        };
        let placement = self.placement(found);
        let armed = get(&self.probes, found.probe)
            .is_some_and(|slot| return slot.armed.contains(Role::Source));
        if armed && placement == Placement::Source {
            self.unsettle(found.probe);
            return;
        }
        for index in found.successor_range() {
            let Some(&successor) = self.successors.get(index) else {
                break;
            };
            if !successor.lands() {
                continue;
            }
            let probe = position(successor.probe);
            // SAFETY: forwarded from the caller; the unit is alive.
            unsafe {
                if placement == Placement::Landings && !self.seen(successor.outcome()) {
                    self.arm(probe, Role::Landing, label);
                } else {
                    self.disarm(probe, Role::Landing);
                }
            }
        }
        let probe = position(found.probe);
        // SAFETY: forwarded from the caller; the unit is alive.
        unsafe {
            if armed {
                self.disarm(probe, Role::Source);
                self.set_producer(source, false);
            } else if placement == Placement::Source {
                self.set_producer(source, true);
                self.arm(probe, Role::Source, label);
            }
        }
    }

    unsafe fn arm_loop(&mut self, looped: u32, label: Handler) {
        let Some((source, reset)) =
            get(&self.loops, looped).map(|state| return (state.source, state.reset))
        else {
            return;
        };
        for index in 0..self.entries.len() {
            if let Some(entry) = self
                .entries
                .get(index)
                .copied()
                .filter(|entry| return entry.looped == looped)
            {
                // SAFETY: forwarded from the caller.
                unsafe { self.arm(position(entry.probe), Role::LoopEntry, label) };
            }
        }
        for source in source.into_iter().chain(reset) {
            // SAFETY: forwarded from the caller.
            unsafe { self.settle_source(source, label) };
        }
    }

    unsafe fn disarm_loop_entries(&mut self, looped: u32) {
        for index in 0..self.entries.len() {
            if let Some(entry) = self
                .entries
                .get(index)
                .copied()
                .filter(|entry| return entry.looped == looped)
            {
                // SAFETY: forwarded from the caller.
                unsafe { self.disarm(position(entry.probe), Role::LoopEntry) };
            }
        }
    }

    pub(crate) unsafe fn arm_everything(&mut self, label: Handler) {
        for probe in 0..self.probes.len() {
            if self
                .probes
                .get(probe)
                .is_some_and(|slot| return slot.line.is_some())
            {
                // SAFETY: forwarded from the caller.
                unsafe { self.arm(probe, Role::Line, label) };
            }
        }
        for index in 0..self.finals.len() {
            if let Some(probe) = self
                .finals
                .get(index)
                .map(|found| return position(found.probe))
            {
                // SAFETY: forwarded from the caller.
                unsafe { self.arm(probe, Role::FinallyEntry, label) };
            }
        }
        for (probe, role) in self.path_probes() {
            // SAFETY: forwarded from the caller.
            unsafe { self.arm(position(probe), role, label) };
        }
        let count = u32::try_from(self.sources.len()).unwrap_or(u32::MAX);
        for source in 0..count {
            // SAFETY: forwarded from the caller.
            unsafe { self.settle_source(source, label) };
        }
        let loops = u32::try_from(self.loops.len()).unwrap_or(u32::MAX);
        for looped in 0..loops {
            // SAFETY: forwarded from the caller.
            unsafe { self.arm_loop(looped, label) };
        }
    }

    pub(crate) unsafe fn rearm(&mut self, hit: Hit, label: Handler) {
        match hit {
            Hit::Line(probe) => {
                // SAFETY: forwarded from the caller.
                unsafe {
                    self.arm(position(probe), Role::Line, label);
                };
            }
            Hit::Outcome(outcome) => {
                if let Some(state) = get_mut(&mut self.outcomes, outcome) {
                    state.forget();
                }
                let first = self
                    .twins
                    .partition_point(|&(owned, _)| return owned < outcome);
                let twins = self.twins.get(first..).unwrap_or_default();
                let count = twins.partition_point(|&(owned, _)| return owned == outcome);
                for index in first..first.saturating_add(count) {
                    if let Some(&(_, source)) = self.twins.get(index) {
                        // SAFETY: forwarded from the caller.
                        unsafe { self.settle_source(source, label) };
                    }
                }
                match get(&self.outcomes, outcome).and_then(|state| return state.owner()) {
                    // SAFETY: forwarded from the caller.
                    Some(Owner::Source(source)) => unsafe { self.settle_source(source, label) },
                    Some(Owner::Finally(probe)) => {
                        // SAFETY: forwarded from the caller.
                        unsafe {
                            self.arm(position(probe), Role::FinallyEntry, label);
                        };
                    }
                    None => {}
                }
            }
            Hit::Zero(looped) | Hit::Second(looped) => {
                if let Some(state) = get_mut(&mut self.loops, looped) {
                    if matches!(hit, Hit::Zero(_)) {
                        state.zero_seen = false;
                    } else {
                        state.second_seen = false;
                    }
                }
                if get(&self.loops, looped).is_some_and(|state| {
                    return state.shape == LoopShape::PreTest || state.shape == LoopShape::Foreach;
                }) {
                    // SAFETY: forwarded from the caller.
                    unsafe { self.arm_loop(looped, label) };
                }
            }
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Frame {
    pub(crate) execute_data: *mut zend_execute_data,
    pub(crate) opline: *const zend_op,
}

impl Frame {
    pub(crate) fn key(self) -> usize {
        return self.execute_data.addr();
    }

    pub(crate) fn op(self, opcodes: *const zend_op) -> Option<usize> {
        return self
            .opline
            .addr()
            .checked_sub(opcodes.addr())
            .and_then(|bytes| return bytes.checked_div(size_of::<zend_op>()));
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Verdict {
    Taken(Successor),
    Untracked,
    Unknown,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Watched {
    Nothing,
    Branch,
    LoopStart,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum After {
    Restored,
    Armed,
}

#[derive(Debug)]
pub(crate) struct Firing<'e> {
    id: UnitId,
    pub(crate) unit: &'e mut Unit,
    fired: &'e mut Fired,
    activations: &'e mut Activations,
    frame: Frame,
    label: Handler,
    recording: bool,
}

impl Firing<'_> {
    fn record(&mut self, hit: Hit) {
        if self.recording {
            self.fired.record(self.id, self.unit, hit);
        }
    }

    fn learn_outcome(&mut self, outcome: u32) -> bool {
        let newly_seen = self.unit.see(outcome);
        if newly_seen {
            self.record(Hit::Outcome(outcome));
        }
        return newly_seen;
    }

    fn learn_loop(&mut self, looped: u32, zero: bool) -> bool {
        let Some(state) = get_mut(&mut self.unit.loops, looped) else {
            return false;
        };
        let flag = if zero {
            &mut state.zero_seen
        } else {
            &mut state.second_seen
        };
        if *flag || (zero && !state.zero_possible) {
            return false;
        }
        *flag = true;
        if state.saturated() {
            state.fresh = state.fresh.forgotten();
            // SAFETY: the unit is alive while its probes fire.
            unsafe { self.unit.disarm_loop_entries(looped) };
            self.activations.forget(self.id, looped);
        }
        self.record(if zero {
            Hit::Zero(looped)
        } else {
            Hit::Second(looped)
        });
        return true;
    }

    fn enter_finally(&mut self, probe: u32) {
        let Some(entry) = self.unit.finally_entry(probe) else {
            return;
        };
        // SAFETY: the frame is the one the VM is executing; the variable is the finally's fast-call
        // slot of this op array.
        if !unsafe { opcov_fast_call_threw(self.frame.execute_data, entry.fast_call) } {
            return;
        }
        self.learn_outcome(entry.outcome);
        if !self.unit.records_paths() {
            // SAFETY: the unit is alive while its probes fire.
            unsafe { self.unit.disarm(position(probe), Role::FinallyEntry) };
        }
    }

    fn first_test_ran(&mut self, looped: u32, before: Option<bool>) -> bool {
        return before == Some(false)
            && get_mut(&mut self.unit.loops, looped)
                .is_some_and(|state| return state.count_fresh(state.fresh.tested()));
    }

    fn enter_loop(&mut self, looped: u32) {
        let before = self.activations.enter(self.frame.key(), self.id, looped);
        let Some(state) = get_mut(&mut self.unit.loops, looped) else {
            return;
        };
        if before != Some(false)
            && state.count_fresh(state.fresh.entered())
            && let Some(source) = state.source
        {
            // SAFETY: the unit is alive while its probes fire.
            unsafe { self.unit.settle_source(source, self.label) };
        }
    }

    pub(crate) fn arrive(&mut self, armed: Roles, probe: u32) {
        if armed.contains(Role::Line) {
            // SAFETY: the unit is alive while its probes fire.
            unsafe { self.unit.disarm(position(probe), Role::Line) };
            self.record(Hit::Line(probe));
        }
        if armed.contains(Role::Landing)
            // SAFETY: as above.
            && let Some(outcome) = unsafe { self.unit.land(probe) }
        {
            self.record(Hit::Outcome(outcome));
        }
        if armed.contains(Role::LoopEntry) {
            for index in 0.. {
                let Some(looped) = self.unit.loop_entries(probe).nth(index) else {
                    break;
                };
                self.enter_loop(looped);
            }
        }
    }

    fn started(&self, source: u32) -> Option<bool> {
        let role = self.unit.role_of(source);
        return matches!(role, Some(LoopRole::Fetch { .. })).then(|| {
            // SAFETY: an FE_FETCH opcode of the running frame; only engine state is read.
            return unsafe { opcov_foreach_started(self.frame.execute_data, self.frame.opline) }
                == 1;
        });
    }

    pub(crate) fn conclude(&mut self, source: u32, verdict: Verdict) {
        match verdict {
            Verdict::Taken(successor) => self.taken(source, successor, self.started(source)),
            Verdict::Untracked | Verdict::Unknown => self.unit.settle_firing(source),
        }
    }

    fn taken(&mut self, source: u32, successor: Successor, started: Option<bool>) {
        let outcome = successor.outcome();
        let newly_seen = self.learn_outcome(outcome);
        let role = self.unit.role_of(source);
        let learned = match role {
            Some(LoopRole::Skip { looped, skip }) if outcome == skip => {
                self.learn_loop(looped, true)
            }
            Some(LoopRole::Fetch { looped, back, .. })
                if outcome == back && started == Some(true) =>
            {
                self.learn_loop(looped, false)
            }
            Some(LoopRole::Fetch { looped, exit, .. })
                if outcome == exit && started == Some(false) =>
            {
                self.learn_loop(looped, true)
            }
            Some(LoopRole::PostTest { looped, back }) if outcome == back => {
                self.learn_loop(looped, false)
            }
            Some(LoopRole::PreTest { looped, back, .. }) if outcome == back => {
                let before = self.activations.iterate(self.frame.key(), self.id, looped);
                let second = before == Some(true) && self.learn_loop(looped, false);
                self.first_test_ran(looped, before) || second
            }
            Some(LoopRole::PreTest { looped, exit, .. }) if outcome == exit => {
                let before = self.activations.leave(self.frame.key(), self.id, looped);
                let zero = before != Some(true) && self.learn_loop(looped, true);
                self.first_test_ran(looped, before) || zero
            }
            Some(_) | None => false,
        };
        if newly_seen || learned {
            // SAFETY: the unit is alive while its probes fire.
            unsafe { self.unit.settle_source(source, self.label) };
        } else {
            self.unit.settle_firing(source);
        }
    }

    pub(crate) fn after(&self, probe: usize) -> After {
        return if self
            .unit
            .probes
            .get(probe)
            .is_some_and(|slot| return !slot.armed.is_empty())
        {
            After::Armed
        } else {
            After::Restored
        };
    }
}

impl Engine {
    pub(crate) fn firing(&mut self, id: UnitId, frame: Frame) -> Option<Firing<'_>> {
        return Some(Firing {
            recording: self.recording(),
            label: self.label?,
            id,
            unit: self.units.get_mut(id)?,
            fired: &mut self.fired,
            activations: &mut self.activations,
            frame,
        });
    }

    fn recording(&self) -> bool {
        return self.request.is_some() && COLLECTION.disabled().is_none();
    }

    fn taken(
        &mut self,
        id: UnitId,
        frame: Frame,
        source: u32,
        successor: Successor,
        started: Option<bool>,
    ) {
        if self.recording() {
            self.path_takes(id, frame, &[successor]);
        }
        if let Some(mut firing) = self.firing(id, frame) {
            firing.taken(source, successor, started);
        }
    }

    pub(crate) fn drop_pending(&mut self) {
        let pending = core::mem::take(&mut self.pending);
        self.counters.discarded(pending.len());
        for entry in &pending {
            self.unwatch(*entry);
        }
    }

    pub(crate) fn forget_unit(&mut self, id: UnitId) {
        while let Some(position) = self
            .pending
            .iter()
            .position(|entry| return entry.unit == id)
        {
            let pending = self.pending.swap_remove(position);
            self.counters.discarded(1);
            self.unwatch(pending);
        }
        self.activations.forget_unit(id);
        self.paths.forget_unit(id);
    }

    fn unwatch(&mut self, pending: Pending) {
        self.adjust_watch(pending, None);
    }

    fn watch(&mut self, pending: Pending, label: Handler) {
        self.counters.watches_installed = self.counters.watches_installed.saturating_add(1);
        self.adjust_watch(pending, Some(label));
        self.pending.push(pending);
    }

    fn adjust_watch(&mut self, pending: Pending, label: Option<Handler>) {
        let Some(unit) = self.units.get_mut(pending.unit) else {
            return;
        };
        let Unit {
            opcodes,
            probed,
            ops,
            probes,
            sources,
            successors,
            ..
        } = unit;
        let Some(source) = get(sources, pending.source) else {
            return;
        };
        for successor in source.successors(successors) {
            let (Some(slot), Some(&op)) =
                (get_mut(probes, successor.probe), get(ops, successor.probe))
            else {
                continue;
            };
            let installed = if let Some(label) = label {
                slot.watchers = slot.watchers.saturating_add(1);
                slot.armed.insert(Role::Watch);
                probed.settle(op, Settled::default());
                label
            } else {
                slot.watchers = slot.watchers.saturating_sub(1);
                if slot.watchers > 0 {
                    continue;
                }
                slot.armed.remove(Role::Watch);
                if !slot.armed.is_empty() {
                    continue;
                }
                slot.handler
            };
            if let Some(opcodes) = *opcodes {
                // SAFETY: the unit is alive, so its opcodes are; the probe lies below `last`.
                unsafe { installed.install(opcodes.wrapping_add(position(op))) };
            }
        }
    }

    pub(crate) fn forget_activations(&mut self) {
        for (id, looped) in self.activations.loops() {
            if let Some(state) = self
                .units
                .get_mut(id)
                .and_then(|unit| return get_mut(&mut unit.loops, looped))
            {
                state.fresh = state.fresh.forgotten();
            }
        }
        self.activations.clear();
    }

    fn resolve_watch(&mut self, id: UnitId, frame: Frame, probe: u32) -> Watched {
        let Some(position) = self
            .pending
            .iter()
            .position(|entry| return entry.frame == frame.key() && entry.unit == id)
        else {
            return Watched::Nothing;
        };
        let pending = self.pending.swap_remove(position);
        self.unwatch(pending);
        let Some((unit, source)) = self
            .units
            .get(id)
            .and_then(|unit| return Some((unit, *get(&unit.sources, pending.source)?)))
        else {
            return Watched::Branch;
        };
        let skip = match unit.loop_role(source) {
            Some(LoopRole::Skip { skip, .. }) => Some(skip),
            _ => None,
        };
        let mut reached = unit
            .successors(source)
            .iter()
            .copied()
            .filter(|successor| return successor.probe == probe);
        match (reached.next(), reached.next()) {
            (Some(successor), None) => {
                self.taken(id, frame, pending.source, successor, pending.started);
                if skip.is_some_and(|skip| return skip != successor.outcome()) {
                    return Watched::LoopStart;
                }
            }
            (Some(first), Some(second)) if self.recording() => {
                let several: Vec<Successor> = [first, second].into_iter().chain(reached).collect();
                self.path_takes(id, frame, &several);
            }
            (None, _) | (Some(_), Some(_)) => {}
        }
        return Watched::Branch;
    }

    pub(crate) fn discard_frame(&mut self, frame: usize) {
        while let Some(position) = self
            .pending
            .iter()
            .position(|entry| return entry.frame == frame)
        {
            let pending = self.pending.swap_remove(position);
            self.counters.discarded(1);
            self.unwatch(pending);
        }
    }

    pub(crate) unsafe fn trigger(&mut self, id: UnitId, probe: usize, frame: Frame) -> After {
        let Some((armed, source)) = self.units.get(id).and_then(|unit| {
            let slot = unit.probes.get(probe)?;
            return Some((slot.armed, slot.source));
        }) else {
            return After::Restored;
        };
        let Ok(number) = u32::try_from(probe) else {
            return After::Restored;
        };
        let watched = if armed.contains(Role::Watch) {
            self.resolve_watch(id, frame, number)
        } else {
            Watched::Nothing
        };
        if watched == Watched::Nothing {
            self.discard_frame(frame.key());
        }
        if let Some(mut firing) = self.firing(id, frame) {
            firing.arrive(armed, number);
        }
        let recording = self.recording();
        if recording && armed.contains(Role::PathEntry) {
            self.path_begins(id, number, frame);
        }
        if armed.contains(Role::FinallyEntry)
            && let Some(mut firing) = self.firing(id, frame)
        {
            firing.enter_finally(number);
        }
        if recording && armed.contains(Role::PathExit) {
            self.path_ends(id, number, frame);
        }
        if (armed.contains(Role::Source) || watched == Watched::LoopStart)
            && let Some(number) = source
        {
            // SAFETY: forwarded from the caller.
            unsafe { self.fire_source(id, number, frame) };
        }
        return self
            .firing(id, frame)
            .map_or(After::Restored, |firing| return firing.after(probe));
    }

    unsafe fn fire_source(&mut self, id: UnitId, source: u32, frame: Frame) {
        let Some(mut firing) = self.firing(id, frame) else {
            return;
        };
        let (started, label) = (firing.started(source), firing.label);
        // SAFETY: the frame is the one the VM is executing.
        match unsafe { firing.unit.decide(source, frame) } {
            Verdict::Taken(successor) => self.taken(id, frame, source, successor, started),
            verdict @ Verdict::Untracked => firing.conclude(source, verdict),
            verdict @ Verdict::Unknown => {
                firing.conclude(source, verdict);
                self.watch(
                    Pending {
                        frame: frame.key(),
                        unit: id,
                        source,
                        started,
                    },
                    label,
                );
            }
        }
    }
}
