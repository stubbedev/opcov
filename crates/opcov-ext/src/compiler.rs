use core::{
    ffi::{c_char, c_int},
    ptr, slice,
};
use std::{fs, ops::Range, rc::Rc, sync::OnceLock};

use opcov_core::{
    cfg::{
        Analysis, FilePath, Function, FunctionFlag, FunctionInput, FunctionKey, Line, LineSpan,
        LoopTest, PathPlan, Plan,
    },
    filter::SkipReason,
    report::{PathGap, Sha256},
};
use opcov_sys::{
    ZEND_ACC_ANON_CLASS, ZEND_ACC_CLOSURE, ZEND_ACC_DONE_PASS_TWO, ZEND_COMPILE_NO_JUMPTABLES,
    ZEND_PROPERTY_HOOK_COUNT, opcov_compile_file, opcov_compile_string, opcov_is_user_class,
    opcov_string_release, zend_class_entry, zend_compile_file, zend_compile_position,
    zend_compile_string, zend_file_handle, zend_function, zend_op, zend_op_array,
    zend_property_info, zend_resolve_path, zend_string,
};

use crate::{
    branches::{self, Layout},
    deferred::{DeferredId, Origin, Progress},
    engine::{
        Content, Engine, FileId, FileRecord, Fingerprint, FunctionId, FunctionRecord, Map,
        Origin as FunctionOrigin, PlannedLoop, PlannedOutcome, Reserved, Unit, UnitId, Verdict,
        with_engine,
    },
    guard::{self, COLLECTION, EntryPoint, guard},
    lines::{self, Instr, LineBlock},
    ordinals::{Group, Ordinals},
    probes::{self, Opcodes},
    select::decide,
    snapshot::{self, Names, PHP, Snapshot, SnapshotFailure},
    threads, zend,
};

#[cfg(feature = "engine-selftest")]
pub(crate) static FAIL_NEXT_SNAPSHOT: core::sync::atomic::AtomicBool =
    core::sync::atomic::AtomicBool::new(false);

type CompileFile = unsafe extern "C" fn(*mut zend_file_handle, c_int) -> *mut zend_op_array;
type CompileString = unsafe extern "C" fn(
    *mut zend_string,
    *const c_char,
    zend_compile_position,
) -> *mut zend_op_array;

#[derive(Debug, Clone, Copy)]
struct Originals {
    file: CompileFile,
    string: CompileString,
}

static ORIGINALS: OnceLock<Originals> = OnceLock::new();

pub(crate) fn hook() -> bool {
    // SAFETY: reads and replaces the engine's compile hooks at the first request, on the owner
    // thread, before any file of that request is compiled.
    unsafe {
        let (Some(file), Some(string)) = (zend_compile_file, zend_compile_string) else {
            return false;
        };
        if ORIGINALS.set(Originals { file, string }).is_err() {
            return true;
        }
        zend_compile_file = Some(compile_file);
        zend_compile_string = Some(compile_string);
    }
    return true;
}

fn measuring() -> bool {
    return with_engine(|engine| return engine.measuring()).unwrap_or(false);
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum JumpTables {
    Unchanged,
    Keep,
    Remove,
}

impl JumpTables {
    const fn apply(self, options: u32) -> u32 {
        return match self {
            Self::Unchanged => options,
            Self::Keep => options & !ZEND_COMPILE_NO_JUMPTABLES,
            Self::Remove => options | ZEND_COMPILE_NO_JUMPTABLES,
        };
    }

    fn of(verdict: &Verdict) -> Self {
        return match verdict {
            Verdict::Skip(reason) if matches!(**reason, SkipReason::Unresolvable) => Self::Remove,
            Verdict::Measure(_) | Verdict::MeasureEval { .. } | Verdict::Off => Self::Remove,
            Verdict::Skip(_) => Self::Keep,
        };
    }
}

unsafe fn resolved_name(handle: *const zend_file_handle) -> JumpTables {
    // SAFETY: the engine passes a live file handle.
    let (opened, filename) = unsafe { ((*handle).opened_path, (*handle).filename) };
    // SAFETY: an opened path is null or a live zend_string.
    if let Some(name) = unsafe { zend::bytes(opened) } {
        return JumpTables::of(&decide(name));
    }
    // SAFETY: the handle's file name is null or a live zend_string.
    if let Some(name) = unsafe { zend::bytes(filename) }
        && name.starts_with(b"/")
    {
        return JumpTables::of(&decide(name));
    }
    // SAFETY: reads the engine's resolver hook by value.
    let (Some(resolve), false) = (unsafe { zend_resolve_path }, filename.is_null()) else {
        return JumpTables::Remove;
    };
    // SAFETY: `filename` is the handle's live file name; the resolver returns a new string or null.
    let resolved = unsafe { resolve(filename) };
    // SAFETY: null or a live zend_string returned above.
    let Some(name) = (unsafe { zend::bytes(resolved) }) else {
        return JumpTables::Remove;
    };
    let decision = JumpTables::of(&decide(name));
    // SAFETY: releases the string the resolver returned.
    unsafe { opcov_string_release(resolved) };
    return decision;
}

unsafe fn jump_tables(handle: *const zend_file_handle) -> JumpTables {
    if !measuring() {
        return JumpTables::Unchanged;
    }
    // SAFETY: forwarded from the caller.
    let decision = unsafe { resolved_name(handle) };
    if decision == JumpTables::Keep {
        with_engine(|engine| {
            engine.counters.jump_table_files = engine.counters.jump_table_files.saturating_add(1);
        });
    }
    return decision;
}

unsafe extern "C" fn compile_file(
    handle: *mut zend_file_handle,
    kind: c_int,
) -> *mut zend_op_array {
    let Some(originals) = ORIGINALS.get().copied() else {
        return ptr::null_mut();
    };
    let globals = zend::compiler_globals();
    // SAFETY: the compiler globals are live during compilation.
    let options = unsafe { (*globals).compiler_options };
    // SAFETY: the engine passes a live file handle.
    let tables = guard(EntryPoint::CompileFile, JumpTables::Remove, || unsafe {
        return jump_tables(handle);
    });
    // SAFETY: as above; the original options are put back right after compilation.
    let (first_function, first_class) = unsafe {
        (*globals).compiler_options = tables.apply(options);
        (zend::function_table_used(), zend::class_table_used())
    };
    let mut op_array: *mut zend_op_array = ptr::null_mut();
    // SAFETY: calls the hook that was installed before opcov's with the engine's own arguments; a
    // fatal error during compilation is caught inside the call.
    let completed =
        unsafe { opcov_compile_file(Some(originals.file), handle, kind, &raw mut op_array) };
    // SAFETY: as above.
    unsafe { (*globals).compiler_options = options };
    if !completed {
        guard::resume_bailout();
    }
    guard(EntryPoint::CompileFile, (), || {
        // SAFETY: the op array (or null) was just compiled from the live handle; the tables are
        // live.
        unsafe {
            after_compile(
                op_array,
                Compiled::File(handle),
                first_function,
                first_class,
            );
        }
    });
    return op_array;
}

unsafe extern "C" fn compile_string(
    source: *mut zend_string,
    filename: *const c_char,
    position: zend_compile_position,
) -> *mut zend_op_array {
    let Some(originals) = ORIGINALS.get().copied() else {
        return ptr::null_mut();
    };
    let globals = zend::compiler_globals();
    let tables = guard(EntryPoint::CompileString, JumpTables::Remove, || {
        return if measuring() {
            JumpTables::Remove
        } else {
            JumpTables::Unchanged
        };
    });
    // SAFETY: the compiler globals are live during compilation; the options are put back below.
    let (options, first_function, first_class) = unsafe {
        let options = (*globals).compiler_options;
        (*globals).compiler_options = tables.apply(options);
        (
            options,
            zend::function_table_used(),
            zend::class_table_used(),
        )
    };
    let mut op_array: *mut zend_op_array = ptr::null_mut();
    // SAFETY: calls the hook that was installed before opcov's with the engine's own arguments; a
    // fatal error during compilation is caught inside the call.
    let completed = unsafe {
        opcov_compile_string(
            Some(originals.string),
            source,
            filename,
            position,
            &raw mut op_array,
        )
    };
    // SAFETY: as above.
    unsafe { (*globals).compiler_options = options };
    if !completed {
        guard::resume_bailout();
    }
    guard(EntryPoint::CompileString, (), || {
        // SAFETY: the op array (or null) was just compiled from the live source; the tables are
        // live.
        unsafe {
            after_compile(
                op_array,
                Compiled::String(source),
                first_function,
                first_class,
            );
        }
    });
    return op_array;
}

unsafe fn gather(list: &mut Vec<*mut zend_op_array>, op_array: *mut zend_op_array, slot: usize) {
    // SAFETY: the caller passes a live op array.
    let array = unsafe { &*op_array };
    let compiled = !array.opcodes.is_null() && array.fn_flags & ZEND_ACC_DONE_PASS_TWO != 0;
    // SAFETY: an op array is layout-compatible with the zend_function union it is part of.
    let user = unsafe { zend::is_user_code(op_array.cast::<zend_function>()) };
    // SAFETY: forwarded from the caller.
    if !user || !compiled || unsafe { Reserved::read(op_array, slot) } != Reserved::Unknown {
        return;
    }
    list.push(op_array);
    let Ok(count) = usize::try_from(array.num_dynamic_func_defs) else {
        return;
    };
    for index in 0..count {
        // SAFETY: `dynamic_func_defs` holds `num_dynamic_func_defs` live op arrays.
        let nested = unsafe { *array.dynamic_func_defs.wrapping_add(index) };
        if !nested.is_null() {
            // SAFETY: as above.
            unsafe { gather(list, nested, slot) };
        }
    }
}

unsafe fn gather_function(
    list: &mut Vec<*mut zend_op_array>,
    function: *mut zend_function,
    slot: usize,
) {
    // SAFETY: the caller passes a live function.
    if !function.is_null() && unsafe { zend::is_user_code(function) } {
        // SAFETY: user code is an op array.
        unsafe { gather(list, &raw mut (*function).op_array, slot) };
    }
}

unsafe fn gather_class(
    list: &mut Vec<*mut zend_op_array>,
    class: *mut zend_class_entry,
    slot: usize,
) {
    // SAFETY: the caller passes a live class entry.
    if !unsafe { opcov_is_user_class(class) } {
        return;
    }
    // SAFETY: as above.
    let entry = unsafe { &*class };
    // SAFETY: a class's method table is a live map of zend_function pointers.
    for function in unsafe { zend::map_values::<zend_function>(&entry.function_table, 0) } {
        // SAFETY: as above.
        unsafe { gather_function(list, function, slot) };
    }
    if entry.num_hooked_props == 0 {
        return;
    }
    // SAFETY: a class's property table is a live map of zend_property_info pointers.
    let properties = unsafe { zend::map_values::<zend_property_info>(&entry.properties_info, 0) };
    for property in properties {
        // SAFETY: each value is a live property info.
        let hooks = unsafe { (*property).hooks };
        if hooks.is_null() {
            continue;
        }
        for index in 0..ZEND_PROPERTY_HOOK_COUNT {
            let Ok(offset) = usize::try_from(index) else {
                continue;
            };
            // SAFETY: a non-null hook array holds ZEND_PROPERTY_HOOK_COUNT entries.
            let hook = unsafe { *hooks.wrapping_add(offset) };
            // SAFETY: a hook is null or a live function.
            unsafe { gather_function(list, hook, slot) };
        }
    }
}

unsafe fn prepare_producers(unit: &mut Unit, opcodes: *mut zend_op) {
    let producers = unit.producer_ops();
    if producers.is_empty() {
        return;
    }
    // SAFETY: forwarded from the caller.
    match unsafe { probes::plain_handlers(opcodes, &producers) } {
        // SAFETY: as above.
        Some(handlers) => unsafe { unit.prepare_producers(&handlers) },
        None => unit.drop_producers(),
    }
}

unsafe fn reset(op_array: *const zend_op_array) -> bool {
    let mut present = Opcodes::default();
    // SAFETY: the caller passes a live op array.
    unsafe { probes::opcodes_of(op_array, &mut present) };
    return probes::with_real_handlers(present, || {
        // SAFETY: as above; opcov's user handlers are removed for every opcode it holds.
        unsafe { probes::reset_handlers(op_array) };
    })
    .is_some();
}

impl Engine {
    unsafe fn reset_window(&self, window: Range<usize>) -> bool {
        let pending = self.scratch.op_arrays.get(window).unwrap_or_default();
        let unshared = || {
            return pending.iter().copied().filter(|&op_array| {
                // SAFETY: gathered op arrays are live.
                return self.units.find(unsafe { (*op_array).opcodes }).is_none();
            });
        };
        let mut present = Opcodes::default();
        for op_array in unshared() {
            // SAFETY: as above.
            unsafe { probes::opcodes_of(op_array, &mut present) };
        }
        return probes::with_real_handlers(present, || {
            for op_array in unshared() {
                // SAFETY: as above; opcov's user handlers are removed for every opcode they hold.
                unsafe { probes::reset_handlers(op_array) };
            }
        })
        .is_some();
    }

    fn plan_paths(&self, cfg: &Function, plan: &Plan) -> Option<Result<PathPlan, PathGap>> {
        return self
            .request
            .as_ref()
            .filter(|request| return request.path_coverage)
            .map(|_| return PathPlan::of(cfg, plan));
    }

    fn replan_paths(&mut self, function: FunctionId, paths: Option<Result<PathPlan, PathGap>>) {
        let planned = self
            .files
            .function(function)
            .is_some_and(|record| return record.paths.is_some());
        if planned == paths.is_some() {
            return;
        }
        self.paths.gap(function, PathGap::NotRecorded);
        if let Some(paths) = paths {
            self.files.plan_paths(function, paths);
        }
    }

    unsafe fn describe(
        &mut self,
        op_array: *mut zend_op_array,
        file: FileId,
        model: Model,
        purpose: Purpose,
    ) -> Reserved {
        let Some(label) = self.label else {
            return Reserved::NoProbes;
        };
        // SAFETY: the caller passes a live op array.
        let (opcodes, last) = unsafe { ((*op_array).opcodes, (*op_array).last) };
        let Ok(last) = usize::try_from(last) else {
            return Reserved::NoProbes;
        };
        let Model {
            analysis,
            origin,
            instrs,
            blocks,
        } = model;
        let cfg = &analysis.function;
        let key = cfg.key().clone();
        let abstract_function = cfg.flags().contains(FunctionFlag::Abstract);
        let plan = Plan::of(cfg);
        let zero_possible = branches::zero_possible(&plan, cfg, opcodes);
        let declarations_only =
            matches!(key, FunctionKey::Main { .. }) && lines::declarations_only(&instrs);
        let paths = (!declarations_only && !abstract_function)
            .then(|| return self.plan_paths(cfg, &plan))
            .flatten();
        let placement = if declarations_only {
            lines::Placement::default()
        } else {
            lines::place(PHP, &instrs, &blocks, plan.fallbacks())
        };
        let probed =
            purpose == Purpose::Probe && !abstract_function && COLLECTION.disabled().is_none();
        // SAFETY: the op array is live; the layout only reads its opcodes and try/catch table.
        let built = probed.then(|| unsafe {
            return Layout {
                op_array,
                opcodes,
                last,
                function: cfg,
                plan: &plan,
                paths: paths.as_ref().and_then(|paths| return paths.as_ref().ok()),
                zero_possible: &zero_possible,
                lines: &placement.probes,
                instrs: &instrs,
            }
            .build();
        });
        let function = match self.files.find_function(file, &key) {
            Some(function) => {
                self.replan_paths(function, paths);
                Some(function)
            }
            None => self.files.add_function(FunctionRecord {
                file,
                key,
                outcomes: planned_outcomes(&plan),
                loops: planned_loops(&plan, &zero_possible),
                paths,
                origin,
            }),
        };
        let Some(function) = function else {
            return Reserved::NoProbes;
        };
        if abstract_function {
            return Reserved::NoProbes;
        }
        if let Some(record) = self.files.get_mut(file) {
            record.lines.extend(placement.lines.iter().copied());
        }
        let Some(built) = built else {
            return Reserved::NoProbes;
        };
        let mut unit = built.into_unit(file, function, opcodes, last);
        // SAFETY: the op array is live and the unit's producers lie below `last`.
        unsafe { prepare_producers(&mut unit, opcodes) };
        // SAFETY: the op array is live; the unit's probes lie below `last`.
        unsafe { unit.arm_everything(label) };
        self.counters.probes_installed = self
            .counters
            .probes_installed
            .saturating_add(u64::try_from(unit.probes.len()).unwrap_or(u64::MAX));
        return self
            .units
            .insert(unit)
            .map_or(Reserved::NoProbes, Reserved::Unit);
    }
}

fn planned_outcomes(plan: &Plan) -> Box<[PlannedOutcome]> {
    return plan
        .outcomes()
        .iter()
        .map(|outcome| {
            return PlannedOutcome {
                site: outcome.site,
                line: outcome.line,
                kind: outcome.kind,
            };
        })
        .collect();
}

fn planned_loops(plan: &Plan, zero_possible: &[bool]) -> Box<[PlannedLoop]> {
    return plan
        .loops()
        .iter()
        .zip(zero_possible)
        .map(|(planned, &zero_possible)| {
            let (LoopTest::Foreach { back, .. }
            | LoopTest::PreTest { back, .. }
            | LoopTest::PostTest { back, .. }) = &planned.test;
            return PlannedLoop {
                site: plan.outcome(*back).map(|outcome| return outcome.site),
                line: planned.line,
                shape: planned.test.shape(),
                zero_possible,
            };
        })
        .collect();
}

struct Model {
    analysis: Analysis,
    origin: FunctionOrigin,
    instrs: Vec<Instr>,
    blocks: Vec<LineBlock>,
}

impl Model {
    fn of(snapshot: Snapshot, deferred: Option<DeferredId>) -> Result<Self, SnapshotFailure> {
        let Snapshot {
            input,
            instrs,
            blocks,
        } = snapshot;
        let origin = deferred.map_or_else(
            || return FunctionOrigin::Kept(Box::new(input.clone())),
            FunctionOrigin::Deferred,
        );
        return Ok(Self {
            analysis: Analysis::try_from(input).map_err(SnapshotFailure::Cfg)?,
            origin,
            instrs,
            blocks,
        });
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Purpose {
    Record,
    Probe,
}

impl Engine {
    fn closures_taken(&self, group: &Group) -> u32 {
        let (file, start, end) = group;
        let Ok(file) = FilePath::from_bytes(file) else {
            return 0;
        };
        let Some(record) = self
            .files
            .find(file.as_str())
            .and_then(|id| return self.files.get(id))
        else {
            return 0;
        };
        let Some(lines) = Line::new(*start)
            .zip(Line::new(*end))
            .and_then(|(start, end)| return LineSpan::new(start, end))
        else {
            return 0;
        };
        let key = |ordinal| {
            return FunctionKey::Closure {
                file: file.clone(),
                lines,
                ordinal,
            };
        };
        return record
            .functions
            .range(key(0)..=key(u32::MAX))
            .next_back()
            .map_or(0, |(last, _)| {
                return match last {
                    FunctionKey::Closure { ordinal, .. } => ordinal.saturating_add(1),
                    _ => 0,
                };
            });
    }
}

unsafe fn is_ranked(op_array: *const zend_op_array) -> bool {
    // SAFETY: the caller passes a live, compiled op array, whose scope is null or a live class.
    return unsafe {
        let scope = (*op_array).scope;
        (*op_array).fn_flags & ZEND_ACC_CLOSURE != 0
            || (!scope.is_null() && (*scope).ce_flags & ZEND_ACC_ANON_CLASS != 0)
    };
}

unsafe fn rank(window: &[*mut zend_op_array], taken: impl Fn(&Group) -> u32) -> Ordinals {
    let ranked = window
        .iter()
        // SAFETY: the caller passes live, compiled op arrays.
        .any(|&op_array| return unsafe { is_ranked(op_array) });
    if !ranked {
        return Ordinals::default();
    }
    // SAFETY: as above.
    return unsafe { Ordinals::rank(window, taken) };
}

unsafe fn snapshot_of(
    op_array: *const zend_op_array,
    names: &mut Names,
    ordinals: &Ordinals,
) -> Result<Snapshot, SnapshotFailure> {
    // SAFETY: forwarded from the caller.
    let key = unsafe { snapshot::name(op_array, names, ordinals)? };
    // SAFETY: as above.
    let taken = unsafe { snapshot::take(op_array, key) };
    #[cfg(feature = "engine-selftest")]
    let taken = taken.and_then(|snapshot| {
        if FAIL_NEXT_SNAPSHOT.swap(false, core::sync::atomic::Ordering::Relaxed) {
            return Err(SnapshotFailure::Injected);
        }
        return Ok(snapshot);
    });
    return taken;
}

unsafe fn describe(
    op_array: *mut zend_op_array,
    file: FileId,
    names: &mut Names,
    ordinals: &Ordinals,
    deferred: Option<DeferredId>,
    purpose: Purpose,
) -> Reserved {
    // SAFETY: the caller passes a live, compiled op array.
    let taken = unsafe { snapshot_of(op_array, names, ordinals) }
        .and_then(|snapshot| return Model::of(snapshot, deferred));
    return with_engine(|engine| match taken {
        // SAFETY: as above.
        Ok(model) => return unsafe { engine.describe(op_array, file, model, purpose) },
        Err(failure) => {
            if let Some(record) = engine.files.get_mut(file) {
                record.give_up(format!(
                    "cannot analyse code compiled from {}: {failure}",
                    record.path
                ));
            }
            return Reserved::NoProbes;
        }
    })
    .unwrap_or(Reserved::NoProbes);
}

impl Engine {
    fn measures(&self, file: FileId) -> bool {
        return COLLECTION.disabled().is_none()
            && self.files.get(file).is_some_and(FileRecord::modelled);
    }
}

unsafe fn instrument(window: Range<usize>, file: Option<FileId>, ordinals: &Ordinals) {
    let mut names = Names::default();
    for position in window {
        let next = with_engine(|engine| {
            let op_array = engine.scratch.op_arrays.get(position).copied()?;
            // SAFETY: gathered op arrays are live.
            let (reserved, opcodes) =
                unsafe { (Reserved::read(op_array, engine.slot), (*op_array).opcodes) };
            if reserved != Reserved::Unknown {
                return None;
            }
            let file = file.filter(|&file| return engine.measures(file));
            return Some((engine.slot, op_array, engine.units.find(opcodes), file));
        })
        .flatten();
        let Some((slot, op_array, shared, file)) = next else {
            continue;
        };
        let reserved = match (file, shared) {
            (Some(_), Some(unit)) => Reserved::Unit(unit),
            // SAFETY: as above.
            (Some(file), None) => unsafe {
                describe(op_array, file, &mut names, ordinals, None, Purpose::Probe)
            },
            (None, _) => Reserved::NoProbes,
        };
        // SAFETY: as above.
        unsafe { reserved.write(op_array, slot) };
    }
}

impl Engine {
    unsafe fn defer(&mut self, window: Range<usize>, file: FileId, ordinals: Rc<Ordinals>) {
        if self.deferrals.begin(file, ordinals).is_none() {
            return;
        }
        let mut known: Map<usize, DeferredId> = Map::default();
        for position in window {
            let Some(&op_array) = self.scratch.op_arrays.get(position) else {
                return;
            };
            // SAFETY: gathered op arrays are live.
            let opcodes = unsafe { (*op_array).opcodes }.addr();
            let id = if let Some(&id) = known.get(&opcodes) {
                id
            } else {
                let Some(id) = self.deferrals.defer(op_array) else {
                    return;
                };
                known.insert(opcodes, id);
                id
            };
            // SAFETY: as above.
            unsafe { Reserved::Deferred(id).write(op_array, self.slot) };
        }
    }
}

struct Gathered {
    start: usize,
    at_once: usize,
    end: usize,
}

unsafe fn compiled_from(op_array: *const zend_op_array, main: *const zend_op_array) -> bool {
    // SAFETY: the caller passes live, compiled op arrays, whose file names are live strings.
    return unsafe {
        let (own, name) = ((*op_array).filename, (*main).filename);
        own == name || zend::bytes(own) == zend::bytes(name)
    };
}

pub(crate) unsafe fn adopt(op_array: *mut zend_op_array) -> bool {
    let reserved = with_engine(|engine| {
        engine.label?;
        // SAFETY: the caller passes the running frame's live op array.
        return Some((engine.slot, unsafe {
            Reserved::read(op_array, engine.slot)
        }));
    })
    .flatten();
    let Some((slot, reserved)) = reserved else {
        return false;
    };
    return match reserved {
        // SAFETY: as above.
        Reserved::Unknown => unsafe { adopt_unknown(op_array) },
        Reserved::Deferred(id) => {
            let Some(settled) = probe(id) else {
                return false;
            };
            // SAFETY: as above.
            unsafe { settled.write(op_array, slot) };
            true
        }
        Reserved::NoProbes | Reserved::Unit(_) => true,
    };
}

unsafe fn adopt_unknown(op_array: *mut zend_op_array) -> bool {
    // SAFETY: the caller passes a live op array, whose file name is a live zend_string.
    let verdict = decide(unsafe { zend::bytes((*op_array).filename) }.unwrap_or_default());
    let file = match verdict {
        Verdict::Measure(file) => Some(file),
        Verdict::MeasureEval { .. } | Verdict::Skip(_) | Verdict::Off => None,
    };
    // SAFETY: as above.
    let ranked = unsafe { is_ranked(op_array) };
    if let Some(file) = file.filter(|_| return ranked) {
        record(Some(file));
    }
    let started = with_engine(|engine| {
        let start = engine.scratch.op_arrays.len();
        // SAFETY: as above.
        unsafe { gather(&mut engine.scratch.op_arrays, op_array, engine.slot) };
        let window = start..engine.scratch.op_arrays.len();
        // SAFETY: the gathered op arrays are live.
        if !unsafe { engine.reset_window(window.clone()) } {
            engine.scratch.op_arrays.truncate(start);
            return None;
        }
        let gathered = engine
            .scratch
            .op_arrays
            .get(window.clone())
            .unwrap_or_default();
        // SAFETY: as above.
        let ordinals = unsafe { rank(gathered, |group| return engine.closures_taken(group)) };
        return Some((window, ordinals));
    })
    .flatten();
    let Some((window, ordinals)) = started else {
        return false;
    };
    // SAFETY: as above.
    unsafe { instrument(window.clone(), file, &ordinals) };
    with_engine(|engine| engine.scratch.op_arrays.truncate(window.start));
    return true;
}

fn settle(id: DeferredId, origin: &Origin, names: &mut Names, purpose: Purpose) -> Reserved {
    // SAFETY: a deferred op array that was not destroyed is live.
    return unsafe {
        describe(
            origin.op_array,
            origin.file,
            names,
            &origin.ordinals,
            Some(id),
            purpose,
        )
    };
}

const fn unprobed(progress: Progress) -> bool {
    return matches!(progress, Progress::Waiting | Progress::Recorded);
}

fn probe(id: DeferredId) -> Option<Reserved> {
    let (slot, progress, origin, measured) = with_engine(|engine| {
        let origin = engine.deferrals.origin(id)?;
        let measured = engine.measures(origin.file);
        return Some((engine.slot, engine.deferrals.progress(id), origin, measured));
    })
    .flatten()?;
    match progress {
        Progress::Probed(unit) => return Some(Reserved::Unit(unit)),
        Progress::Unprobed | Progress::Destroyed => return Some(Reserved::NoProbes),
        Progress::Waiting | Progress::Recorded => {}
    }
    // SAFETY: a deferred op array that was not destroyed is live.
    if !unsafe { reset(origin.op_array) } {
        return None;
    }
    let reserved = if measured {
        settle(id, &origin, &mut Names::default(), Purpose::Probe)
    } else {
        Reserved::NoProbes
    };
    with_engine(|engine| {
        engine.deferrals.reach(
            id,
            match reserved {
                Reserved::Unit(unit) => Progress::Probed(unit),
                Reserved::NoProbes | Reserved::Unknown | Reserved::Deferred(_) => {
                    Progress::Unprobed
                }
            },
        );
    });
    // SAFETY: as above.
    unsafe { reserved.write(origin.op_array, slot) };
    return Some(reserved);
}

pub(crate) fn inputs(file: FileId) -> Vec<(FunctionKey, Result<FunctionInput, String>)> {
    let functions = with_engine(|engine| {
        let record = engine.files.get(file)?;
        return Some(
            record
                .functions
                .iter()
                .filter_map(|(key, &id)| {
                    let known = match &engine.files.function(id)?.origin {
                        FunctionOrigin::Kept(input) => Ok((**input).clone()),
                        FunctionOrigin::Deferred(id) => {
                            Err(engine.deferrals.origin(*id).filter(|_| {
                                return engine.deferrals.progress(*id) != Progress::Destroyed;
                            }))
                        }
                    };
                    return Some((key.in_file(&record.path), known));
                })
                .collect::<Vec<_>>(),
        );
    })
    .flatten()
    .unwrap_or_default();
    return functions
        .into_iter()
        .map(|(key, known)| {
            let input = match known {
                Ok(input) => Ok(input),
                Err(Some(origin)) => {
                    // SAFETY: a deferred op array that was not destroyed is live.
                    unsafe { snapshot_of(origin.op_array, &mut Names::default(), &origin.ordinals) }
                        .map(|snapshot| return snapshot.input)
                        .map_err(|failure| return failure.to_string())
                }
                Err(None) => Err(String::from("PHP destroyed its code")),
            };
            return (key, input);
        })
        .collect();
}

pub(crate) fn probe_all(file: FileId) {
    let waiting = with_engine(|engine| return engine.deferrals.pending(Some(file), unprobed))
        .unwrap_or_default();
    for id in waiting {
        probe(id);
    }
}

pub(crate) fn record(file: Option<FileId>) {
    let waiting = with_engine(|engine| {
        return engine
            .deferrals
            .pending(file, |progress| return progress == Progress::Waiting);
    })
    .unwrap_or_default();
    let mut names = Names::default();
    let mut previous = None;
    for id in waiting {
        let origin = with_engine(|engine| {
            return engine
                .deferrals
                .origin(id)
                .filter(|origin| return engine.measures(origin.file));
        })
        .flatten();
        if let Some(origin) = origin {
            if previous.replace(origin.file) != Some(origin.file) {
                names = Names::default();
            }
            settle(id, &origin, &mut names, Purpose::Record);
            with_engine(|engine| engine.deferrals.reach(id, Progress::Recorded));
        }
    }
}

#[derive(Debug, Clone, Copy)]
enum Compiled {
    File(*const zend_file_handle),
    String(*const zend_string),
}

unsafe fn compiled_content(compiled: Compiled, path: &FilePath) -> Result<Content, String> {
    let handle = match compiled {
        Compiled::String(source) => {
            // SAFETY: the caller passes the live source string of the compilation.
            return unsafe { zend::bytes(source) }
                .map(|text| return Content::Text(Sha256::digest(text)))
                .ok_or_else(|| return format!("the compiled source of {path} is missing"));
        }
        Compiled::File(handle) => handle,
    };
    // SAFETY: the caller passes the live handle of the compilation; after the scanner read the
    // file, `buf` holds its `len` bytes until the handle is destroyed.
    let (buf, len) = unsafe { ((*handle).buf, (*handle).len) };
    if buf.is_null() {
        return fs::read(path.to_path_buf())
            .map(|bytes| return Content::File(Fingerprint::of(&bytes)))
            .map_err(|error| return format!("cannot read {path}: {error}"));
    }
    // SAFETY: as above.
    let bytes = unsafe { slice::from_raw_parts(buf.cast::<u8>(), len) };
    return Ok(Content::File(Fingerprint::of(bytes)));
}

unsafe fn eval_file(compiled: Compiled, name: &FilePath) -> Option<FileId> {
    let Compiled::String(source) = compiled else {
        return None;
    };
    // SAFETY: the caller passes the live source string of the compilation.
    let sha256 = Sha256::digest(unsafe { zend::bytes(source) }?);
    return with_engine(|engine| return engine.eval_file(name, sha256)).flatten();
}

unsafe fn record_source(main: *const zend_op_array, compiled: Compiled) -> Option<FileId> {
    // SAFETY: the caller passes a live, compiled op array.
    let name = unsafe { zend::bytes((*main).filename) }.unwrap_or_default();
    let file = match decide(name) {
        Verdict::Measure(file) => file,
        // SAFETY: forwarded from the caller.
        Verdict::MeasureEval { compiled: name } => return unsafe { eval_file(compiled, &name) },
        Verdict::Skip(_) | Verdict::Off => return None,
    };
    let path = with_engine(|engine| {
        return engine
            .files
            .get(file)
            .map(|record| return record.path.clone());
    })
    .flatten()?;
    // SAFETY: forwarded from the caller.
    let content = unsafe { compiled_content(compiled, &path) };
    with_engine(|engine| {
        if let Some(record) = engine.files.get_mut(file) {
            record.compiled_from(content);
        }
    });
    return Some(file);
}

unsafe fn after_compile(
    main: *mut zend_op_array,
    compiled: Compiled,
    first_function: u32,
    first_class: u32,
) {
    if main.is_null() || threads::foreign() {
        return;
    }
    // SAFETY: `main` was just compiled from `compiled`, which is still live.
    let Some(file) = (unsafe { record_source(main, compiled) }) else {
        return;
    };
    let gathered = with_engine(|engine| {
        engine.label?;
        let slot = engine.slot;
        let list = &mut engine.scratch.op_arrays;
        let start = list.len();
        // SAFETY: the compiler's tables are live; the new entries start at the given positions.
        unsafe {
            gather(list, main, slot);
        }
        let at_once = list.len();
        // SAFETY: as above.
        unsafe {
            for function in zend::new_functions(first_function) {
                gather_function(list, function, slot);
            }
            for class in zend::new_classes(first_class) {
                gather_class(list, class, slot);
            }
        }
        let mut position = 0_usize;
        list.retain(|&op_array| {
            // SAFETY: as above.
            let own = position < at_once || unsafe { compiled_from(op_array, main) };
            position = position.saturating_add(1);
            return own;
        });
        let end = list.len();
        let window = start..end;
        // SAFETY: the gathered op arrays are live.
        let ordinals = unsafe { rank(list.get(window).unwrap_or_default(), |_| return 0) };
        // SAFETY: as above.
        if !unsafe { engine.reset_window(start..at_once) } {
            engine.scratch.op_arrays.truncate(start);
            return None;
        }
        return Some((
            Gathered {
                start,
                at_once,
                end,
            },
            Rc::new(ordinals),
        ));
    })
    .flatten();
    let Some((gathered, ordinals)) = gathered else {
        return;
    };
    // SAFETY: as above.
    unsafe { instrument(gathered.start..gathered.at_once, Some(file), &ordinals) };
    with_engine(|engine| {
        // SAFETY: as above.
        unsafe { engine.defer(gathered.at_once..gathered.end, file, ordinals) };
        engine.scratch.op_arrays.truncate(gathered.start);
    });
}

impl Engine {
    fn deferral_destroyed(&mut self, id: DeferredId) -> Option<UnitId> {
        let progress = self.deferrals.progress(id);
        self.deferrals.reach(id, Progress::Destroyed);
        if progress == Progress::Waiting
            && self.request.is_some()
            && let Some(origin) = self.deferrals.origin(id)
            && let Some(record) = self.files.get_mut(origin.file)
        {
            record.give_up(format!(
                "PHP destroyed a function compiled from {} before opcov analysed it",
                record.path
            ));
        }
        return match progress {
            Progress::Probed(unit) => Some(unit),
            Progress::Waiting | Progress::Recorded | Progress::Unprobed | Progress::Destroyed => {
                None
            }
        };
    }
}

pub(crate) unsafe extern "C" fn op_array_dtor(op_array: *mut zend_op_array) {
    guard(EntryPoint::OpArrayDtor, (), || {
        if threads::foreign() {
            return;
        }
        with_engine(|engine| {
            // SAFETY: the engine passes the op array being destroyed; only its fields are read.
            let id = match unsafe { Reserved::read(op_array, engine.slot) } {
                Reserved::Unit(id) => id,
                Reserved::Deferred(id) => match engine.deferral_destroyed(id) {
                    Some(unit) => unit,
                    None => return,
                },
                Reserved::Unknown | Reserved::NoProbes => return,
            };
            // SAFETY: as above.
            unsafe { Reserved::Unknown.write(op_array, engine.slot) };
            engine.forget_unit(id);
            engine.units.destroyed(id);
        });
    });
}
