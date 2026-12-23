use core::ops::RangeInclusive;
use std::collections::{BTreeMap, BTreeSet};

use opcov_core::{
    cfg::{PathPlan, StartKind, Step},
    report::{Bucket, NodeId, OutcomeId, PathGap, PathKey, Subject},
};
use opcov_sys::opcov_fast_call_threw;

use crate::{
    branches::{Frame, Successor},
    engine::{Attribution, Engine, Files, FunctionId, Map, Ordered, Role, Unit, UnitId},
};

const MAX_PREFIXES: usize = 1 << 14;
const MAX_ACTIVATIONS: usize = 1 << 16;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct PathEntry {
    pub(crate) probe: u32,
    pub(crate) entry: u32,
    pub(crate) kind: StartKind,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct PathExit {
    pub(crate) probe: u32,
    pub(crate) returns_from_finally: bool,
}

#[derive(Debug, Default)]
pub(crate) struct PathProbes {
    pub(crate) entries: Box<[PathEntry]>,
    pub(crate) exits: Box<[PathExit]>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct PrefixId(u32);

impl PrefixId {
    fn index(self) -> usize {
        return usize::try_from(self.0).unwrap_or(usize::MAX);
    }
}

#[derive(Debug)]
struct Prefix {
    parent: Option<(PrefixId, OutcomeId)>,
    entry: u32,
    node: NodeId,
    longer: Vec<(OutcomeId, PrefixId)>,
    window: u64,
}

#[derive(Debug, Default)]
struct Prefixes {
    all: Vec<Prefix>,
    roots: BTreeMap<u32, PrefixId>,
    gaps: BTreeSet<PathGap>,
}

impl Prefixes {
    fn add(&mut self, prefix: Prefix) -> Option<PrefixId> {
        if self.all.len() >= MAX_PREFIXES {
            self.gaps.insert(PathGap::TooManyPaths);
            return None;
        }
        let id = PrefixId(u32::try_from(self.all.len()).ok()?);
        self.all.push(prefix);
        return Some(id);
    }

    fn root(&mut self, plan: &PathPlan, entry: u32) -> Option<PrefixId> {
        if let Some(&root) = self.roots.get(&entry) {
            return Some(root);
        }
        let node = *plan.graph().entries().get(usize::try_from(entry).ok()?)?;
        let root = self.add(Prefix {
            parent: None,
            entry,
            node,
            longer: Vec::new(),
            window: 0,
        })?;
        self.roots.insert(entry, root);
        return Some(root);
    }

    fn step(&mut self, plan: &PathPlan, at: PrefixId, outcome: OutcomeId) -> Option<PrefixId> {
        let label = plan.label(outcome);
        let found = self.all.get(at.index())?;
        if let Some(&(_, longer)) = found
            .longer
            .iter()
            .find(|&&(taken, _)| return taken == label)
        {
            return Some(longer);
        }
        let entry = found.entry;
        return match plan.step(found.node, label) {
            Step::Ignored => Some(at),
            Step::Lost => {
                self.gaps.insert(PathGap::UnresolvedOutcome);
                None
            }
            Step::To(node) => {
                let longer = self.add(Prefix {
                    parent: Some((at, label)),
                    entry,
                    node,
                    longer: Vec::new(),
                    window: 0,
                })?;
                self.all.get_mut(at.index())?.longer.push((label, longer));
                Some(longer)
            }
        };
    }

    fn key(&self, id: PrefixId) -> Option<PathKey> {
        let last = self.all.get(id.index())?;
        let mut outcomes = Vec::new();
        let mut at = last;
        while let Some((parent, outcome)) = at.parent {
            outcomes.push(outcome);
            at = self.all.get(parent.index())?;
        }
        outcomes.reverse();
        return Some(PathKey {
            entry: last.entry,
            outcomes,
        });
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Activation {
    at: Option<PrefixId>,
    reentered: bool,
    returning: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub(crate) struct Taken {
    function: FunctionId,
    prefix: u32,
}

impl Ordered for Taken {
    fn order(self) -> u64 {
        return u64::from(self.function.0).wrapping_shl(32) | u64::from(self.prefix);
    }

    fn from_order(order: u64) -> Option<Self> {
        return Some(Self {
            function: FunctionId(u32::try_from(order.wrapping_shr(32)).ok()?),
            prefix: u32::try_from(order & u64::from(u32::MAX)).ok()?,
        });
    }
}

impl Taken {
    pub(crate) const fn of(function: FunctionId) -> RangeInclusive<Self> {
        return Self {
            function,
            prefix: 0,
        }..=Self {
            function,
            prefix: u32::MAX,
        };
    }
}

#[derive(Debug, Default)]
pub(crate) struct PathRecorder {
    open: Map<(usize, UnitId), Activation>,
    functions: Map<FunctionId, Prefixes>,
    window: Vec<u64>,
    windows: u64,
    attribution: Attribution<Taken>,
}

impl PathRecorder {
    fn begin(
        &mut self,
        plan: &PathPlan,
        function: FunctionId,
        activation: (usize, UnitId),
        entry: PathEntry,
    ) {
        if matches!(entry.kind, StartKind::Function { .. })
            && let Some(open) = self.open.get_mut(&activation)
            && core::mem::take(&mut open.returning)
        {
            return;
        }
        if self.open.len() >= MAX_ACTIVATIONS && !self.open.contains_key(&activation) {
            self.gap(function, PathGap::TooManyActivations);
            return;
        }
        let prefixes = self.functions.entry(function).or_default();
        let root = prefixes.root(plan, entry.entry);
        let at = match entry.kind {
            StartKind::Finally { raised } => {
                root.and_then(|root| return prefixes.step(plan, root, raised))
            }
            StartKind::Function { .. } | StartKind::Catch => root,
        };
        self.open.insert(
            activation,
            Activation {
                at,
                reentered: plan.reentered_at().is_some(),
                returning: false,
            },
        );
    }

    fn follow(
        &mut self,
        plan: &PathPlan,
        function: FunctionId,
        activation: (usize, UnitId),
        taken: &[Successor],
        returning: bool,
    ) {
        let Some(open) = self.open.get_mut(&activation) else {
            return;
        };
        open.returning = returning;
        let Some(at) = open.at else {
            return;
        };
        let prefixes = self.functions.entry(function).or_default();
        let mut reached = taken.iter().map(|successor| {
            return prefixes.step(plan, at, OutcomeId::new(successor.outcome()));
        });
        let first = reached.next().flatten();
        let agreed = reached.all(|other| return other == first);
        if !agreed {
            prefixes.gaps.insert(PathGap::UnresolvedOutcome);
        }
        open.at = first.filter(|_| return agreed);
    }

    fn finish(&mut self, plan: &PathPlan, function: FunctionId, activation: (usize, UnitId)) {
        let Some(at) = self
            .open
            .remove(&activation)
            .and_then(|open| return open.at)
        else {
            return;
        };
        let Some(prefixes) = self.functions.get_mut(&function) else {
            return;
        };
        let Some(prefix) = prefixes.all.get_mut(at.index()) else {
            return;
        };
        if !plan.ends(prefix.node) {
            prefixes.gaps.insert(PathGap::UnresolvedOutcome);
            return;
        }
        let window = self.windows.saturating_add(1);
        if prefix.window != window {
            prefix.window = window;
            self.window.push(
                Taken {
                    function,
                    prefix: at.0,
                }
                .order(),
            );
        }
    }

    pub(crate) fn gap(&mut self, function: FunctionId, gap: PathGap) {
        self.functions.entry(function).or_default().gaps.insert(gap);
    }

    pub(crate) fn cut_all(&mut self) {
        self.open.retain(|_, open| {
            open.at = None;
            return open.reentered;
        });
    }

    pub(crate) fn forget_unit(&mut self, unit: UnitId) {
        self.open.retain(|&(_, owner), _| return owner != unit);
    }

    pub(crate) fn clear(&mut self) {
        self.open.clear();
    }

    pub(crate) fn close_window(&mut self, subject: Option<Subject>) -> bool {
        self.windows = self.windows.saturating_add(1);
        self.window.sort_unstable();
        let took = !self.window.is_empty();
        if took && let Some(subject) = subject {
            self.attribution.attribute(subject, &self.window);
        }
        self.window.clear();
        return took;
    }

    pub(crate) fn subjects(&self) -> impl Iterator<Item = (&Subject, impl Iterator<Item = Taken>)> {
        return self
            .attribution
            .subjects()
            .zip(0..)
            .map(|(subject, at)| return (subject, self.attribution.items(at)));
    }

    pub(crate) fn key(&self, taken: Taken) -> Option<PathKey> {
        return self
            .functions
            .get(&taken.function)?
            .key(PrefixId(taken.prefix));
    }

    pub(crate) fn gaps(&self, function: FunctionId) -> BTreeSet<PathGap> {
        return self
            .functions
            .get(&function)
            .map_or_default(|found| return found.gaps.clone());
    }
}

fn planned(files: &Files, function: FunctionId) -> Option<&PathPlan> {
    return files.function(function)?.paths.as_ref()?.as_ref().ok();
}

impl Unit {
    pub(crate) const fn records_paths(&self) -> bool {
        return !self.paths.entries.is_empty();
    }

    pub(crate) fn path_probes(&self) -> Vec<(u32, Role)> {
        return self
            .paths
            .entries
            .iter()
            .map(|entry| return (entry.probe, Role::PathEntry))
            .chain(
                self.paths
                    .exits
                    .iter()
                    .map(|exit| return (exit.probe, Role::PathExit)),
            )
            .collect();
    }

    pub(crate) fn path_roles(&self, probe: u32) -> impl Iterator<Item = Role> {
        return self
            .path_probes()
            .into_iter()
            .filter(move |&(found, _)| return found == probe)
            .map(|(_, role)| return role);
    }

    fn path_entry(&self, probe: u32) -> impl Iterator<Item = PathEntry> {
        return self
            .paths
            .entries
            .iter()
            .copied()
            .filter(move |entry| return entry.probe == probe);
    }
}

impl Engine {
    pub(crate) fn path_begins(&mut self, id: UnitId, probe: u32, frame: Frame) {
        let Some(unit) = self.units.get(id) else {
            return;
        };
        let Some(plan) = planned(&self.files, unit.function) else {
            return;
        };
        for entry in unit.path_entry(probe) {
            let raised = !matches!(entry.kind, StartKind::Finally { .. })
                || unit.finally_entry(probe).is_some_and(|finally| {
                    // SAFETY: the frame is the one the VM is executing; the variable is the
                    // finally's fast-call slot of this op array.
                    return unsafe { opcov_fast_call_threw(frame.execute_data, finally.fast_call) };
                });
            if raised {
                self.paths
                    .begin(plan, unit.function, (frame.key(), id), entry);
            }
        }
    }

    pub(crate) fn path_takes(&mut self, id: UnitId, frame: Frame, taken: &[Successor]) {
        let Some(unit) = self
            .units
            .get(id)
            .filter(|unit| return unit.records_paths())
        else {
            return;
        };
        if let Some(plan) = planned(&self.files, unit.function) {
            let returning = plan.reentered_at().is_some_and(|reentered| {
                return taken
                    .iter()
                    .any(|successor| return unit.op(successor.probe) == Some(reentered.get()));
            });
            self.paths
                .follow(plan, unit.function, (frame.key(), id), taken, returning);
        }
    }

    pub(crate) fn path_ends(&mut self, id: UnitId, probe: u32, frame: Frame) {
        let Some(unit) = self.units.get(id) else {
            return;
        };
        let Some(plan) = planned(&self.files, unit.function) else {
            return;
        };
        let leaves = unit
            .paths
            .exits
            .iter()
            .find(|exit| return exit.probe == probe)
            .is_some_and(|exit| {
                // SAFETY: the opline is the FAST_RET the VM is executing; its first operand is the
                // finally's fast-call variable of the running frame.
                return !exit.returns_from_finally
                    || unsafe {
                        opcov_fast_call_threw(frame.execute_data, (*frame.opline).op1.var)
                    };
            });
        if leaves {
            self.paths.finish(plan, unit.function, (frame.key(), id));
        }
    }

    pub(crate) fn attribute_paths(&mut self, bucket: Bucket) {
        let subject = Subject::Bucket(bucket);
        if self.paths.close_window(Some(subject.clone())) {
            self.attribution.attribute(subject, &[]);
        }
    }
}
