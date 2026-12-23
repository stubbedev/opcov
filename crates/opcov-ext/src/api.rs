use core::ffi::c_char;
use std::{
    ffi::OsStr,
    fs,
    os::unix::ffi::OsStrExt as _,
    path::{Path, PathBuf},
    sync::OnceLock,
};

use opcov_core::{
    cfg::{Analysis, FilePath, FunctionInput, FunctionKey, Line},
    encoding,
    filter::SkipReason,
    output::write_atomically,
    report::{Bucket, LoopId, OutcomeId, PathBase, Root, Subject},
};
use opcov_sys::{
    ArgInfo, HashTable, MAXPATHLEN, MAY_BE_ARRAY, MAY_BE_NULL, MAY_BE_STRING, MAY_BE_VOID, ZTS,
    argument, function_entry, opcov_array_entry_at, opcov_array_value_at, opcov_getcwd,
    opcov_parse_array, opcov_parse_optional_string, opcov_parse_path, opcov_parse_path_and_array,
    opcov_parse_string_and_optional_string, opcov_read_bool, opcov_read_string, opcov_type_name,
    optional_argument, zend_execute_data, zend_function_entry, zend_string, zend_ulong, zval,
};
use serde_json::{Map, Value, json};

use crate::{
    accepts_no_arguments,
    code::{Code, Explained},
    compiler,
    conflicts::{Conflict, Conflicts, Environment},
    engine::{
        Covered, Engine, FileId, FileRecord, OffReason, Ordered, Probe, Role, Roles, Unit, Verdict,
        with_engine,
    },
    guard::{COLLECTION, Caught, EntryPoint, guard},
    info, ini,
    php::{self, Exception},
    report::{self, Entry},
    threads, zend,
};

pub(crate) static STARTUP: OnceLock<OffReason> = OnceLock::new();

const CANNOT_COLLECT: &str = "opcov cannot collect coverage";

static VOID: ArgInfo<0> = ArgInfo::returning(MAY_BE_VOID);
static ARRAY: ArgInfo<0> = ArgInfo::returning(MAY_BE_ARRAY);
static FILES: ArgInfo<1> = ArgInfo::new(1, MAY_BE_ARRAY, [argument(c"files", MAY_BE_ARRAY)]);
static FILE: ArgInfo<1> = ArgInfo::new(1, MAY_BE_ARRAY, [argument(c"file", MAY_BE_STRING)]);
static TEST: ArgInfo<1> = ArgInfo::new(
    0,
    MAY_BE_ARRAY,
    [optional_argument(
        c"test",
        MAY_BE_STRING | MAY_BE_NULL,
        c"null",
    )],
);
static FINISHED_TEST: ArgInfo<1> = ArgInfo::new(
    0,
    MAY_BE_VOID,
    [optional_argument(
        c"test",
        MAY_BE_STRING | MAY_BE_NULL,
        c"null",
    )],
);
static REPORT: ArgInfo<2> = ArgInfo::new(
    1,
    MAY_BE_VOID,
    [
        argument(c"path", MAY_BE_STRING),
        optional_argument(c"options", MAY_BE_ARRAY, c"[]"),
    ],
);

static OUTSIDE: ArgInfo<2> = ArgInfo::new(
    1,
    MAY_BE_VOID,
    [
        argument(c"bucket", MAY_BE_STRING),
        optional_argument(c"class", MAY_BE_STRING | MAY_BE_NULL, c"null"),
    ],
);

pub(crate) const ENSURE_CAN_COLLECT: zend_function_entry =
    function_entry(c"opcov\\ensure_can_collect", ensure_can_collect, &VOID);
pub(crate) const START: zend_function_entry = function_entry(c"opcov\\start", start, &VOID);
pub(crate) const STOP: zend_function_entry = function_entry(c"opcov\\stop", stop, &TEST);
pub(crate) const FINISH: zend_function_entry =
    function_entry(c"opcov\\finish", finish, &FINISHED_TEST);
pub(crate) const RESET: zend_function_entry = function_entry(c"opcov\\reset", reset, &VOID);
pub(crate) const ATTRIBUTE_OUTSIDE: zend_function_entry =
    function_entry(c"opcov\\attribute_outside", attribute_outside, &OUTSIDE);
pub(crate) const EXECUTABLE: zend_function_entry =
    function_entry(c"opcov\\executable", executable, &FILES);
pub(crate) const GET_STATUS: zend_function_entry =
    function_entry(c"opcov\\get_status", get_status, &ARRAY);
pub(crate) const GET_DEBUG_INFO: zend_function_entry =
    function_entry(c"opcov\\get_debug_info", get_debug_info, &FILE);
#[cfg(feature = "engine-selftest")]
pub(crate) const SELFTEST_CFG_INPUTS: zend_function_entry =
    function_entry(c"opcov\\selftest_cfg_inputs", selftest_cfg_inputs, &FILE);
pub(crate) const WRITE_REPORT: zend_function_entry =
    function_entry(c"opcov\\write_report", write_report, &REPORT);

fn off_reason() -> Option<OffReason> {
    let conflicts = with_engine(|engine| {
        return engine.request.as_mut().map(|request| {
            request.environment.refresh();
            return request.environment.conflicts();
        });
    })
    .flatten()
    .unwrap_or_else(|| return Environment::current().conflicts());
    return off_reason_in(conflicts);
}

fn off_reason_in(conflicts: Vec<Conflict>) -> Option<OffReason> {
    if let Some(disabled) = COLLECTION.disabled() {
        return Some(OffReason::Panic(disabled.clone()));
    }
    if threads::second_thread_started() {
        return Some(OffReason::SecondThread);
    }
    if let Some(startup) = STARTUP.get() {
        return Some(startup.clone());
    }
    if let Some(conflicts) = Conflicts::of(conflicts) {
        return Some(OffReason::Conflicts(conflicts));
    }
    return with_engine(|engine| {
        if engine.request.is_none() {
            return Some(OffReason::NotEnabled);
        }
        return engine.problem().cloned();
    })
    .unwrap_or(Some(OffReason::NotEnabledAtStartup));
}

fn refuse(reason: &OffReason) {
    php::throw(
        Exception::CannotCollect,
        &format!("{CANNOT_COLLECT}: {reason}"),
    );
}

impl Engine {
    fn selected_files(&self) -> impl Iterator<Item = FileId> {
        let mut selected: Vec<FileId> = self
            .request
            .iter()
            .flat_map(|request| return request.decisions.values())
            .filter_map(|verdict| {
                return match verdict {
                    Verdict::Measure(file) => Some(*file),
                    Verdict::MeasureEval { .. } | Verdict::Skip(_) | Verdict::Off => None,
                };
            })
            .collect();
        selected.sort_unstable();
        selected.dedup();
        return selected.into_iter();
    }

    fn measured(&self, file: FileId) -> Option<&FileRecord> {
        return self
            .files
            .get(file)
            .filter(|record| return record.modelled());
    }

    fn path(&self, file: FileId) -> Option<&FilePath> {
        return self.measured(file).map(|record| return &record.path);
    }
}

unsafe extern "C" fn ensure_can_collect(
    execute_data: *mut zend_execute_data,
    _return_value: *mut zval,
) {
    guard(EntryPoint::EnsureCanCollect, (), || {
        // SAFETY: the engine calls this handler with the frame of this call.
        if !unsafe { accepts_no_arguments(execute_data) } {
            return;
        }
        if let Some(reason) = off_reason() {
            refuse(&reason);
            return;
        }
        let empty_run = with_engine(|engine| {
            if engine.completed_cycles == 0 || engine.selected_files().next().is_some() {
                return None;
            }
            let compiled = engine
                .request
                .as_ref()
                .map_or(0, |request| return request.decisions.len());
            return Some(OffReason::NothingSelected { compiled });
        })
        .flatten();
        if let Some(reason) = empty_run {
            refuse(&reason);
        }
    });
}

unsafe extern "C" fn start(execute_data: *mut zend_execute_data, _return_value: *mut zval) {
    guard(EntryPoint::Start, (), || {
        // SAFETY: the engine calls this handler with the frame of this call.
        if !unsafe { accepts_no_arguments(execute_data) } {
            return;
        }
        if let Some(reason) = off_reason() {
            refuse(&reason);
            return;
        }
        let started = with_engine(|engine| {
            if engine.collecting {
                return false;
            }
            engine.attribute_strays(Bucket::BetweenTests);
            engine.paths.cut_all();
            engine.collecting = true;
            return true;
        });
        if started == Some(false) {
            php::throw(
                Exception::Logic,
                "opcov\\start() was called while collecting; call opcov\\stop() first",
            );
        }
    });
}

impl Engine {
    fn end_collection(&mut self, test: Option<&str>) {
        self.collecting = false;
        self.completed_cycles = self.completed_cycles.saturating_add(1);
        self.drop_pending();
        let subject = test.map(|test| return Subject::Test(test.to_owned()));
        self.paths.close_window(subject.clone());
        self.paths.cut_all();
        let orders = &mut self.scratch.orders;
        orders.clear();
        for list in &mut self.fired.covered {
            list.sort_unstable();
            orders.append(list);
        }
        orders.dedup();
        if let Some(subject) = subject {
            self.attribution.attribute(subject, orders);
        }
    }

    fn keep_hits(&mut self) {
        self.scratch.covered.clear();
        self.scratch.covered.extend(
            self.scratch
                .orders
                .iter()
                .filter_map(|&order| return Covered::from_order(order)),
        );
        self.fired.stopped.append(&mut self.fired.hits);
    }

    fn rearm_every_hit(&mut self) {
        self.attribute_strays(Bucket::BetweenTests);
        self.rearm_all();
    }
}

enum TestArgument<'a> {
    Refused,
    Absent,
    Given(&'a str),
}

unsafe fn test_argument<'a>(
    entry: EntryPoint,
    execute_data: *mut zend_execute_data,
) -> TestArgument<'a> {
    let mut raw: *const c_char = core::ptr::null();
    let mut length = 0_usize;
    // SAFETY: the caller passes the frame of this call.
    if !unsafe { opcov_parse_optional_string(execute_data, &raw mut raw, &raw mut length) } {
        return TestArgument::Refused;
    }
    if raw.is_null() {
        return TestArgument::Absent;
    }
    // SAFETY: a PHP string argument's bytes stay alive during this call.
    let bytes = unsafe { core::slice::from_raw_parts(raw.cast::<u8>(), length) };
    let Ok(test) = str::from_utf8(bytes) else {
        php::throw(
            Exception::Value,
            &format!("{}: Argument #1 ($test) must be valid UTF-8", entry.name()),
        );
        return TestArgument::Refused;
    };
    if test.is_empty() {
        php::throw(
            Exception::Value,
            &format!("{}: Argument #1 ($test) must not be empty", entry.name()),
        );
        return TestArgument::Refused;
    }
    return TestArgument::Given(test);
}

unsafe fn end(
    entry: EntryPoint,
    execute_data: *mut zend_execute_data,
    then: impl FnOnce(&mut Engine) -> Caught<()>,
) {
    guard(entry, (), || {
        // SAFETY: the caller passes the frame the engine handed to its handler.
        let test = match unsafe { test_argument(entry, execute_data) } {
            TestArgument::Refused => return,
            TestArgument::Absent => None,
            TestArgument::Given(test) => Some(test),
        };
        if let Some(reason) = off_reason() {
            with_engine(|engine| engine.collecting = false);
            refuse(&reason);
            return;
        }
        let ended = with_engine(|engine| -> Caught<bool> {
            if !engine.collecting {
                return Ok(false);
            }
            engine.end_collection(test);
            then(engine)?;
            return Ok(true);
        });
        if matches!(ended, None | Some(Ok(false))) {
            php::throw(
                Exception::Logic,
                &format!("{} was called without opcov\\start()", entry.name()),
            );
        }
    });
}

unsafe extern "C" fn stop(execute_data: *mut zend_execute_data, return_value: *mut zval) {
    // SAFETY: the engine calls this handler with the frame of this call.
    unsafe {
        end(EntryPoint::Stop, execute_data, |engine| {
            engine.keep_hits();
            let Engine {
                hits,
                files,
                scratch,
                ..
            } = engine;
            // SAFETY: the engine passes this call's return slot.
            match hits.emit(files, &scratch.covered, return_value) {
                Some(emitted) => emitted?,
                None => php::throw(
                    Exception::Runtime,
                    "opcov\\stop() cannot allocate the keys of its result",
                ),
            }
            return Ok(());
        });
    }
}

unsafe extern "C" fn finish(execute_data: *mut zend_execute_data, _return_value: *mut zval) {
    // SAFETY: the engine calls this handler with the frame of this call.
    unsafe {
        end(EntryPoint::Finish, execute_data, |engine| {
            engine.rearm_every_hit();
            return Ok(());
        });
    }
}

unsafe extern "C" fn reset(execute_data: *mut zend_execute_data, _return_value: *mut zval) {
    guard(EntryPoint::Reset, (), || {
        // SAFETY: the engine calls this handler with the frame of this call.
        if !unsafe { accepts_no_arguments(execute_data) } {
            return;
        }
        let collecting = with_engine(|engine| {
            if engine.collecting {
                return true;
            }
            engine.rearm_every_hit();
            return false;
        });
        if collecting == Some(true) {
            php::throw(
                Exception::Logic,
                "opcov\\reset() was called while collecting; call opcov\\stop() first",
            );
        }
    });
}

unsafe fn bucket_argument(execute_data: *mut zend_execute_data) -> Option<Result<Bucket, String>> {
    let (mut kind, mut kind_length) = (core::ptr::null::<c_char>(), 0_usize);
    let (mut class, mut class_length) = (core::ptr::null::<c_char>(), 0_usize);
    // SAFETY: the caller passes the frame of this call.
    let parsed = unsafe {
        opcov_parse_string_and_optional_string(
            execute_data,
            &raw mut kind,
            &raw mut kind_length,
            &raw mut class,
            &raw mut class_length,
        )
    };
    if !parsed {
        return None;
    }
    let text = |raw: *const c_char, length: usize, name: &str| {
        // SAFETY: a PHP string argument's bytes stay alive during this call.
        let bytes = unsafe { core::slice::from_raw_parts(raw.cast::<u8>(), length) };
        return str::from_utf8(bytes)
            .map(str::to_owned)
            .map_err(|_invalid| return format!("Argument {name} must be valid UTF-8"));
    };
    let kind = match text(kind, kind_length, "#1 ($bucket)") {
        Ok(kind) => kind,
        Err(error) => return Some(Err(error)),
    };
    let class = if class.is_null() {
        None
    } else {
        match text(class, class_length, "#2 ($class)") {
            Ok(class) => Some(class),
            Err(error) => return Some(Err(error)),
        }
    };
    return Some(Bucket::new(&kind, class).map_err(|error| return error.to_string()));
}

unsafe extern "C" fn attribute_outside(
    execute_data: *mut zend_execute_data,
    _return_value: *mut zval,
) {
    guard(EntryPoint::AttributeOutside, (), || {
        // SAFETY: the engine calls this handler with the frame of this call.
        let bucket = match unsafe { bucket_argument(execute_data) } {
            None => return,
            Some(Err(error)) => {
                php::throw(
                    Exception::Value,
                    &format!("opcov\\attribute_outside(): {error}"),
                );
                return;
            }
            Some(Ok(bucket)) => bucket,
        };
        if let Some(reason) = off_reason() {
            refuse(&reason);
            return;
        }
        let collecting = with_engine(|engine| {
            if engine.collecting {
                return true;
            }
            engine.attribute_strays(bucket);
            return false;
        });
        if collecting == Some(true) {
            php::throw(
                Exception::Logic,
                "opcov\\attribute_outside() was called while collecting; call opcov\\stop() first",
            );
        }
    });
}

fn requested_paths(files: &HashTable) -> Result<Vec<&[u8]>, u32> {
    let mut paths = Vec::new();
    for index in 0..zend::map_used(files) {
        // SAFETY: `index` is below nNumUsed of the borrowed argument array.
        let value = unsafe { opcov_array_value_at(files, index) };
        if value.is_null() {
            continue;
        }
        let mut text: *const c_char = core::ptr::null();
        let mut length = 0_usize;
        // SAFETY: `value` is a live element of the argument array.
        if !unsafe { opcov_read_string(value, &raw mut text, &raw mut length) } {
            return Err(index);
        }
        // SAFETY: a PHP string's bytes stay alive while the borrowed array that holds it does.
        paths.push(unsafe { core::slice::from_raw_parts(text.cast::<u8>(), length) });
    }
    return Ok(paths);
}

impl Engine {
    fn find_file(&self, requested: &[u8]) -> Option<FileId> {
        if let Some(found) = self.files.find(&encoding::encode(requested)) {
            return Some(found);
        }
        let resolved = fs::canonicalize(OsStr::from_bytes(requested)).ok()?;
        return self.files.find(&encoding::encode_path(&resolved));
    }

    fn file_model(&self, file: FileId) -> Result<(&FilePath, Entry), String> {
        let record = self
            .files
            .get(file)
            .ok_or_else(|| return format!("file {file:?} is not recorded"))?;
        return report::unhit_entry(self.files.records(), record)
            .map(|entry| return (&record.path, entry))
            .map_err(|error| return format!("{}: {error}", record.path));
    }
}

#[derive(Debug)]
enum EntryError {
    Bailout,
    Serialize(serde_json::Error),
}

impl From<crate::guard::Bailout> for EntryError {
    fn from(_bailout: crate::guard::Bailout) -> Self {
        return Self::Bailout;
    }
}

impl From<serde_json::Error> for EntryError {
    fn from(error: serde_json::Error) -> Self {
        return Self::Serialize(error);
    }
}

unsafe fn emit_entry(target: *mut zval, entry: &Entry) -> Result<(), EntryError> {
    // SAFETY: the caller passes a writable zval; every child is moved into its parent.
    unsafe {
        php::array(target, 2)?;
        let mut lines = zval::default();
        php::array(&raw mut lines, entry.lines.len())?;
        for (line, hits) in &entry.lines {
            let mut tests = zval::default();
            php::emit(&raw mut tests, &serde_json::to_value(hits)?)?;
            php::set_index(&raw mut lines, line.get(), &mut tests)?;
        }
        php::set(target, "lines", &mut lines)?;
        let mut functions = zval::default();
        php::array(&raw mut functions, entry.functions.len())?;
        for (key, function) in &entry.functions {
            let mut model = zval::default();
            php::emit(&raw mut model, &serde_json::to_value(function)?)?;
            php::set(&raw mut functions, key.to_string(), &mut model)?;
        }
        php::set(target, "functions", &mut functions)?;
    }
    return Ok(());
}

unsafe extern "C" fn executable(execute_data: *mut zend_execute_data, return_value: *mut zval) {
    guard(EntryPoint::Executable, (), || {
        // SAFETY: the engine calls this handler with the frame of this call; the shim returns the
        // argument's array, live during this call, or null when parsing failed and threw.
        let Some(files) = (unsafe { opcov_parse_array(execute_data).as_ref() }) else {
            return;
        };
        let requested = match requested_paths(files) {
            Ok(requested) => requested,
            Err(position) => {
                php::throw(
                    Exception::Logic,
                    &format!(
                        "opcov\\executable() expects file paths; element {position} is not a string"
                    ),
                );
                return;
            }
        };
        let files: Vec<FileId> = with_engine(|engine| {
            return requested
                .iter()
                .filter_map(|path| return engine.find_file(path))
                .collect();
        })
        .unwrap_or_default();
        for file in files {
            compiler::record(Some(file));
        }
        let models = with_engine(|engine| {
            let mut files = core::mem::take(&mut engine.scratch.files);
            files.clear();
            files.extend(
                requested
                    .iter()
                    .filter_map(|path| return engine.find_file(path))
                    .filter(|&file| return engine.measured(file).is_some()),
            );
            files.sort_unstable_by(|left, right| {
                return engine.path(*left).cmp(&engine.path(*right));
            });
            files.dedup();
            let models = files
                .iter()
                .map(|&file| {
                    return engine
                        .file_model(file)
                        .map(|(path, model)| return (path.clone(), model));
                })
                .collect::<Result<Vec<(FilePath, Entry)>, String>>();
            engine.scratch.files = files;
            return models;
        })
        .unwrap_or_else(|| return Ok(Vec::new()));
        let models = match models {
            Ok(models) => models,
            Err(message) => {
                php::throw(
                    Exception::Runtime,
                    &format!("opcov\\executable() cannot describe {message}"),
                );
                return;
            }
        };
        // SAFETY: the engine passes this call's return slot; every child is moved into it.
        unsafe {
            if php::array(return_value, models.len()).is_err() {
                return;
            }
            for (path, model) in &models {
                let mut entry = zval::default();
                match emit_entry(&raw mut entry, model) {
                    Ok(()) => {}
                    Err(EntryError::Bailout) => return,
                    Err(EntryError::Serialize(error)) => {
                        php::throw(
                            Exception::Runtime,
                            &format!("opcov\\executable() cannot describe {path}: {error}"),
                        );
                        return;
                    }
                }
                if php::set(return_value, path.to_bytes(), &mut entry).is_err() {
                    return;
                }
            }
        }
    });
}

impl Engine {
    fn status_detail(&self) -> (Vec<Value>, Map<String, Value>, Map<String, Value>, Value) {
        let selected: Vec<Value> = self
            .selected_files()
            .filter_map(|file| return self.path(file))
            .map(|path| return Value::String(path.to_string()))
            .collect();
        let failed: Map<String, Value> = self
            .files
            .records()
            .files
            .iter()
            .filter_map(|record| {
                let unmodelled = record.unmodelled.as_ref()?;
                return Some((
                    record.path.to_string(),
                    json!({"code": Code::SnapshotFailed.name(), "reason": unmodelled.to_string()}),
                ));
            })
            .collect();
        let skipped: Map<String, Value> = self
            .request
            .iter()
            .flat_map(|request| return &request.decisions)
            .filter_map(|(name, verdict)| {
                return match verdict {
                    Verdict::Skip(reason) => Some((name.clone(), Value::String(skip_text(reason)))),
                    Verdict::Measure(_) | Verdict::MeasureEval { .. } | Verdict::Off => None,
                };
            })
            .collect();
        let counters = json!({
            "files_selected": selected.len(),
            "files_skipped": skipped.len(),
            "files_failed": failed.len(),
            "units": self.units.count_live(),
            "probes_installed": self.counters.probes_installed,
            "probes_fired": self.counters.probes_fired,
            "probes_rearmed": self.counters.probes_rearmed,
            "watches_installed": self.counters.watches_installed,
            "pending_discards": self.counters.pending_discards,
            "jump_table_files": self.counters.jump_table_files,
        });
        return (selected, skipped, failed, counters);
    }
}

fn skip_text(reason: &SkipReason) -> String {
    return match reason {
        SkipReason::PatternFailed => Explained {
            code: Code::ExcludePatternFailed,
            text: reason,
        }
        .to_string(),
        SkipReason::NotInCollectPaths
        | SkipReason::ExcludedByPath(_)
        | SkipReason::ExcludedByPattern
        | SkipReason::StreamWrapper
        | SkipReason::Unresolvable => reason.to_string(),
    };
}

fn status(engine: Option<&Engine>, reason: Option<&OffReason>, environment: &Environment) -> Value {
    let (selected, skipped, failed, counters) = engine.map_or_else(
        || return (Vec::new(), Map::new(), Map::new(), json!({})),
        Engine::status_detail,
    );
    let conflicts: Vec<Value> = environment
        .conflicts()
        .iter()
        .map(Conflict::to_json)
        .collect();
    return json!({
        "enabled": ini::enabled(),
        "collecting": engine.is_some_and(|engine| return engine.collecting),
        "off_reason": reason.map(ToString::to_string),
        "off_code": reason.map(|reason| return reason.code().name()),
        "owner_thread": threads::owner().name(),
        "zts": ZTS,
        "vm_kind": info::vm_kind().to_string_lossy(),
        "sapi": environment.sapi,
        "opcache": environment
            .opcache
            .as_ref()
            .map_or(Value::Null, |opcache| return opcache.to_json(&environment.sapi)),
        "conflicts": conflicts,
        "selected_files": selected,
        "skipped_files": skipped,
        "failed_files": failed,
        "counters": counters,
    });
}

unsafe extern "C" fn get_status(execute_data: *mut zend_execute_data, return_value: *mut zval) {
    guard(EntryPoint::GetStatus, (), || {
        // SAFETY: the engine calls this handler with the frame of this call.
        if !unsafe { accepts_no_arguments(execute_data) } {
            return;
        }
        compiler::record(None);
        let environment = Environment::current();
        let reason = off_reason_in(environment.conflicts());
        let built =
            with_engine(|engine| return status(Some(engine), reason.as_ref(), &environment))
                .unwrap_or_else(|| return status(None, reason.as_ref(), &environment));
        // SAFETY: the engine passes this call's return slot.
        if unsafe { php::emit(return_value, &built) }.is_err() {
            return;
        }
    });
}

type NamedInput = (FunctionKey, Result<FunctionInput, String>);

fn role_names(roles: Roles) -> Vec<&'static str> {
    return roles.iter().map(Role::name).collect();
}

impl Engine {
    fn probe_detail(&self, unit: &Unit, number: u32, probe: &Probe) -> Value {
        let function = self
            .files
            .function(unit.function)
            .map_or_else(String::new, |record| return record.key.to_string());
        let watched_by: Vec<String> = unit
            .sources
            .iter()
            .flat_map(|source| return source.successors.iter())
            .filter(|successor| return successor.probe == number)
            .map(|successor| return OutcomeId::new(successor.outcome).to_string())
            .collect();
        let loop_entries: Vec<String> = unit
            .loop_entries(number)
            .map(|looped| return LoopId::new(looped).to_string())
            .collect();
        let finally = unit.finally_entry(number);
        let mut roles = Roles::default();
        if probe.line.is_some() {
            roles.insert(Role::Line);
        }
        if probe.source.is_some() {
            roles.insert(Role::Source);
        }
        if !watched_by.is_empty() {
            roles.insert(Role::Watch);
        }
        if !loop_entries.is_empty() {
            roles.insert(Role::LoopEntry);
        }
        if finally.is_some() {
            roles.insert(Role::FinallyEntry);
        }
        if unit.landing(number).is_some() {
            roles.insert(Role::Landing);
        }
        for role in unit.path_roles(number) {
            roles.insert(role);
        }
        let source_outcomes: Vec<String> = probe
            .source
            .and_then(|source| return unit.sources.get(usize::try_from(source).ok()?))
            .map_or_else(Vec::new, |source| {
                return source
                    .successors
                    .iter()
                    .map(|successor| return OutcomeId::new(successor.outcome).to_string())
                    .collect();
            });
        return json!({
            "function": function,
            "op": unit.ops.get(usize::try_from(number).unwrap_or(usize::MAX)),
            "line": probe.line.map(Line::get),
            "roles": role_names(roles),
            "armed": role_names(probe.armed),
            "watchers": probe.watchers,
            "source_outcomes": source_outcomes,
            "watched_outcomes": watched_by,
            "loop_entries": loop_entries,
            "finally_outcome": finally.map(|entry| return OutcomeId::new(entry.outcome).to_string()),
        });
    }

    fn debug_info(&self, requested: &[u8], inputs: Vec<NamedInput>) -> Value {
        let decision = self
            .request
            .as_ref()
            .and_then(|request| return request.decisions.get(&*encoding::encode(requested)));
        let failure = self
            .find_file(requested)
            .and_then(|file| return self.files.get(file)?.unmodelled.as_ref());
        let skip = match (decision, failure) {
            (_, Some(unmodelled)) => Value::String(unmodelled.to_string()),
            (Some(Verdict::Skip(reason)), None) => Value::String(skip_text(reason)),
            (Some(Verdict::Off), None) => Value::String(String::from("collection is off")),
            (Some(Verdict::Measure(_) | Verdict::MeasureEval { .. }) | None, None) => Value::Null,
        };
        let Some(file) = self.find_file(requested) else {
            return json!({"skip_reason": skip, "executable_lines": [], "functions": {}, "probes": [], "units": 0});
        };
        let Some(record) = self.files.get(file) else {
            return Value::Null;
        };
        let functions: Map<String, Value> = inputs
            .into_iter()
            .map(|(key, input)| {
                let analysis = input
                    .and_then(|input| {
                        return Analysis::try_from(input).map_err(|error| return error.to_string());
                    })
                    .and_then(|analysis| {
                        return serde_json::to_value(analysis)
                            .map_err(|error| return error.to_string());
                    })
                    .unwrap_or_else(|error| {
                        return Value::String(format!("cannot describe the analysis: {error}"));
                    });
                return (key.to_string(), analysis);
            })
            .collect();
        let units: Vec<&Unit> = self
            .units
            .live()
            .filter(|unit| return unit.file == file)
            .collect();
        let probes: Vec<Value> = units
            .iter()
            .flat_map(|unit| {
                return (0..)
                    .zip(unit.probes.iter())
                    .map(move |(number, probe)| return self.probe_detail(unit, number, probe));
            })
            .collect();
        return json!({
            "skip_reason": skip,
            "executable_lines": record.lines.iter().map(|line| return line.get()).collect::<Vec<_>>(),
            "functions": functions,
            "probes": probes,
            "units": units.len(),
        });
    }
}

#[cfg(feature = "engine-selftest")]
unsafe extern "C" fn selftest_cfg_inputs(
    execute_data: *mut zend_execute_data,
    return_value: *mut zval,
) {
    guard(EntryPoint::SelftestCfgInputs, (), || {
        let mut text: *const c_char = core::ptr::null();
        let mut length = 0_usize;
        // SAFETY: the engine calls this handler with the frame of this call.
        if !unsafe { opcov_parse_path(execute_data, &raw mut text, &raw mut length) } {
            return;
        }
        // SAFETY: the argument string stays alive during this call.
        let bytes = unsafe { core::slice::from_raw_parts(text.cast::<u8>(), length) };
        let file = with_engine(|engine| return engine.find_file(bytes)).flatten();
        let inputs = file.map_or_else(Vec::new, |file| {
            compiler::record(Some(file));
            return compiler::inputs(file);
        });
        let built = inputs
            .into_iter()
            .map(|(key, input)| {
                let value = input
                    .and_then(|input| {
                        return serde_json::to_value(input)
                            .map_err(|error| return error.to_string());
                    })
                    .unwrap_or_else(|error| {
                        return Value::String(format!("cannot describe the CFG input: {error}"));
                    });
                return (key.to_string(), value);
            })
            .collect::<Map<String, Value>>()
            .into();
        // SAFETY: the engine passes this call's return slot.
        if unsafe { php::emit(return_value, &built) }.is_err() {
            return;
        }
    });
}

unsafe extern "C" fn get_debug_info(execute_data: *mut zend_execute_data, return_value: *mut zval) {
    guard(EntryPoint::GetDebugInfo, (), || {
        let mut text: *const c_char = core::ptr::null();
        let mut length = 0_usize;
        // SAFETY: the engine calls this handler with the frame of this call.
        if !unsafe { opcov_parse_path(execute_data, &raw mut text, &raw mut length) } {
            return;
        }
        // SAFETY: the argument string stays alive during this call.
        let bytes = unsafe { core::slice::from_raw_parts(text.cast::<u8>(), length) };
        let file = with_engine(|engine| return engine.find_file(bytes)).flatten();
        let inputs = file.map_or_else(Vec::new, |file| {
            compiler::probe_all(file);
            return compiler::inputs(file);
        });
        let built = with_engine(|engine| return engine.debug_info(bytes, inputs)).unwrap_or_else(|| {
            return json!({"skip_reason": "collection is off", "executable_lines": [], "functions": {}, "probes": [], "units": 0});
        });
        // SAFETY: the engine passes this call's return slot.
        if unsafe { php::emit(return_value, &built) }.is_err() {
            return;
        }
    });
}

const WRITE_REPORT_NAME: &str = "opcov\\write_report()";
const ROOT_OPTION: &str = "root";
const ABSOLUTE_OPTION: &str = "absolute_paths";

#[derive(Debug, Default)]
struct ReportOptions {
    root: Option<PathBuf>,
    absolute: bool,
}

#[derive(Debug)]
struct Refusal {
    kind: Exception,
    message: String,
}

impl Refusal {
    fn new(kind: Exception, message: impl Into<String>) -> Self {
        return Self {
            kind,
            message: format!("{WRITE_REPORT_NAME}: {}", message.into()),
        };
    }

    fn option(kind: Exception, message: &str) -> Self {
        return Self::new(kind, format!("Argument #2 ($options) {message}"));
    }

    fn throw(&self) {
        php::throw(self.kind, &self.message);
    }
}

unsafe fn option_name(key: *const zend_string, number: zend_ulong) -> String {
    // SAFETY: the caller passes a live array key or null.
    return unsafe { zend::bytes(key) }.map_or_else(
        || return number.to_string(),
        |bytes| return format!("\"{}\"", String::from_utf8_lossy(bytes)),
    );
}

unsafe fn type_name(value: *const zval) -> String {
    // SAFETY: the caller passes a live zval; the engine returns a static type name.
    let name = unsafe { core::ffi::CStr::from_ptr(opcov_type_name(value)) };
    return name.to_string_lossy().into_owned();
}

unsafe fn root_option(value: *const zval) -> Result<PathBuf, Refusal> {
    let mut text: *const c_char = core::ptr::null();
    let mut length = 0_usize;
    // SAFETY: the caller passes a live array value.
    if !unsafe { opcov_read_string(value, &raw mut text, &raw mut length) } {
        return Err(Refusal::option(
            Exception::Type,
            &format!(
                "key \"{ROOT_OPTION}\" must be of type string, {} given",
                // SAFETY: as above.
                unsafe { type_name(value) }
            ),
        ));
    }
    // SAFETY: a PHP string's bytes stay alive while the argument array does, i.e. this call.
    let bytes = unsafe { core::slice::from_raw_parts(text.cast::<u8>(), length) };
    if bytes.is_empty() || bytes.contains(&0) {
        return Err(Refusal::option(
            Exception::Value,
            &format!("key \"{ROOT_OPTION}\" must be a non-empty path without NUL bytes"),
        ));
    }
    return Ok(PathBuf::from(OsStr::from_bytes(bytes)));
}

fn report_options(options: Option<&HashTable>) -> Result<ReportOptions, Refusal> {
    let mut parsed = ReportOptions::default();
    let Some(options) = options else {
        return Ok(parsed);
    };
    for index in 0..zend::map_used(options) {
        let mut key: *mut zend_string = core::ptr::null_mut();
        let mut number: zend_ulong = 0;
        let mut value: *const zval = core::ptr::null();
        // SAFETY: `index` is below nNumUsed of the borrowed argument array.
        if !unsafe {
            opcov_array_entry_at(
                options,
                index,
                &raw mut key,
                &raw mut number,
                &raw mut value,
            )
        } {
            continue;
        }
        // SAFETY: the key is null or a live string of the argument array.
        let name = unsafe { zend::bytes(key) };
        match name {
            Some(b"root") => {
                // SAFETY: `value` is a live element of the argument array.
                parsed.root = Some(unsafe { root_option(value) }?);
            }
            Some(b"absolute_paths") => {
                let mut flag = false;
                // SAFETY: as above.
                if !unsafe { opcov_read_bool(value, &raw mut flag) } {
                    return Err(Refusal::option(
                        Exception::Type,
                        &format!(
                            "key \"{ABSOLUTE_OPTION}\" must be of type bool, {} given",
                            // SAFETY: as above.
                            unsafe { type_name(value) }
                        ),
                    ));
                }
                parsed.absolute = flag;
            }
            _ => {
                return Err(Refusal::option(
                    Exception::Value,
                    &format!(
                        "contains the unknown key {}; the known keys are \"{ABSOLUTE_OPTION}\" and \"{ROOT_OPTION}\"",
                        // SAFETY: as above.
                        unsafe { option_name(key, number) }
                    ),
                ));
            }
        }
    }
    if parsed.absolute && parsed.root.is_some() {
        return Err(Refusal::option(
            Exception::Value,
            &format!("key \"{ROOT_OPTION}\" cannot be combined with \"{ABSOLUTE_OPTION}\" => true"),
        ));
    }
    return Ok(parsed);
}

fn working_directory() -> Result<PathBuf, Refusal> {
    let size = usize::try_from(MAXPATHLEN).unwrap_or(4096);
    let mut buffer = vec![0_u8; size];
    // SAFETY: the buffer holds `size` writable bytes; the engine writes a NUL-terminated path.
    let found = unsafe { opcov_getcwd(buffer.as_mut_ptr().cast(), size) };
    if found.is_null() {
        return Err(Refusal::new(
            Exception::Runtime,
            "cannot determine the working directory",
        ));
    }
    let path = core::ffi::CStr::from_bytes_until_nul(&buffer).map_err(|_unterminated| {
        return Refusal::new(
            Exception::Runtime,
            "the working directory the engine returned is not NUL-terminated",
        );
    })?;
    return Ok(PathBuf::from(OsStr::from_bytes(path.to_bytes())));
}

fn report_paths(options: &ReportOptions, cwd: &Path) -> Result<PathBase, Refusal> {
    if options.absolute {
        return Ok(PathBase::Absolute);
    }
    let requested = options
        .root
        .as_deref()
        .map_or_else(|| return cwd.to_path_buf(), |root| return cwd.join(root));
    let resolved = fs::canonicalize(&requested).map_err(|error| {
        return Refusal::new(
            Exception::Runtime,
            format!(
                "cannot resolve the report root {}: {error}",
                requested.display()
            ),
        );
    })?;
    let root = Root::new(encoding::encode_path(&resolved).into_owned()).map_err(|error| {
        return Refusal::new(Exception::Runtime, format!("invalid report root: {error}"));
    })?;
    return Ok(PathBase::Relative(root));
}

unsafe fn report_arguments(
    execute_data: *mut zend_execute_data,
) -> Option<Result<(PathBuf, PathBase), Refusal>> {
    let mut text: *const c_char = core::ptr::null();
    let mut length = 0_usize;
    let mut options: *const HashTable = core::ptr::null();
    // SAFETY: the caller passes the frame of this call.
    if !unsafe {
        opcov_parse_path_and_array(
            execute_data,
            &raw mut text,
            &raw mut length,
            &raw mut options,
        )
    } {
        return None;
    }
    // SAFETY: the path argument's bytes stay alive during this call.
    let bytes = unsafe { core::slice::from_raw_parts(text.cast::<u8>(), length) };
    // SAFETY: the optional argument is null when omitted, otherwise an array live during this call.
    let options = unsafe { options.as_ref() };
    let parsed = (|| {
        if bytes.is_empty() {
            return Err(Refusal::new(
                Exception::Value,
                "Argument #1 ($path) must not be empty",
            ));
        }
        let options = report_options(options)?;
        let cwd = working_directory()?;
        let paths = report_paths(&options, &cwd)?;
        return Ok((cwd.join(OsStr::from_bytes(bytes)), paths));
    })();
    return Some(parsed);
}

unsafe extern "C" fn write_report(execute_data: *mut zend_execute_data, _return_value: *mut zval) {
    guard(EntryPoint::WriteReport, (), || {
        // SAFETY: the engine calls this handler with the frame of this call.
        let (target, paths) = match unsafe { report_arguments(execute_data) } {
            None => return,
            Some(Err(refusal)) => {
                refusal.throw();
                return;
            }
            Some(Ok(arguments)) => arguments,
        };
        if let Some(reason) = off_reason() {
            refuse(&reason);
            return;
        }
        compiler::record(None);
        let Some(written) = with_engine(|engine| {
            if engine.collecting {
                return Err(Refusal::new(
                    Exception::Logic,
                    "called while collecting; call opcov\\stop() first",
                ));
            }
            engine.attribute_strays(Bucket::BetweenTests);
            return write_atomically(&target, |out| return engine.write_report(paths, out))
                .map_err(|error| {
                    return Refusal::new(
                        Exception::Runtime,
                        report::write_failure(&target, &error),
                    );
                });
        }) else {
            refuse(&OffReason::NotEnabledAtStartup);
            return;
        };
        if let Err(refusal) = written {
            refusal.throw();
        }
    });
}
