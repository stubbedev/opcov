use core::{ffi::c_int, iter, slice};
use std::sync::OnceLock;

use opcov_sys::{
    IS_UNUSED, ZEND_HANDLE_EXCEPTION, ZEND_NOP, ZEND_USER_OPCODE, ZEND_USER_OPCODE_CONTINUE,
    ZEND_USER_OPCODE_DISPATCH, user_opcode_handler_t, zend_execute_data,
    zend_get_user_opcode_handler, zend_op, zend_op_array, zend_set_user_opcode_handler,
    zend_vm_set_opcode_handler,
};

use crate::{
    branches::{After, Frame, Verdict},
    compiler,
    engine::{Engine, Handler, Reserved, Role, Roles, UnitId, with_engine, with_idle_engine},
    guard::{EntryPoint, guard},
    threads, zend,
};

const OPCODES: usize = 256;

static PREVIOUS: OnceLock<[user_opcode_handler_t; OPCODES]> = OnceLock::new();

#[cfg(feature = "engine-selftest")]
pub(crate) static INJECT_PANIC: std::sync::atomic::AtomicBool =
    std::sync::atomic::AtomicBool::new(false);

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub(crate) struct Opcodes([u64; 4]);

impl Opcodes {
    const ALL: Self = Self([u64::MAX; 4]);

    fn locate(opcode: u8) -> (usize, u64) {
        return (
            usize::from(opcode >> 6),
            1_u64.wrapping_shl(u32::from(opcode & 63)),
        );
    }

    pub(crate) fn insert(&mut self, opcode: u8) {
        let (word, bit) = Self::locate(opcode);
        if let Some(bits) = self.0.get_mut(word) {
            *bits |= bit;
        }
    }

    fn probed(self) -> impl Iterator<Item = u8> {
        let mut words = self.0;
        let (word, bit) = Self::locate(ZEND_USER_OPCODE);
        if let Some(bits) = words.get_mut(word) {
            *bits &= !bit;
        }
        return (0_u8..).zip(words).flat_map(|(word, mut bits)| {
            return iter::from_fn(move || {
                if bits == 0 {
                    return None;
                }
                let low = bits.trailing_zeros();
                bits &= bits.wrapping_sub(1);
                return u8::try_from(low)
                    .ok()
                    .map(|low| return word.wrapping_shl(6) | low);
            });
        });
    }
}

fn set(opcodes: Opcodes, handler: impl Fn(u8) -> user_opcode_handler_t) {
    for opcode in opcodes.probed() {
        // SAFETY: installs a handler (or none) for a valid opcode other than ZEND_USER_OPCODE; the
        // caller holds the handler-table lock.
        unsafe { zend_set_user_opcode_handler(opcode, handler(opcode)) };
    }
}

fn previous(opcode: u8) -> user_opcode_handler_t {
    return PREVIOUS
        .get()
        .and_then(|table| return table.get(usize::from(opcode)).copied())
        .flatten();
}

pub(crate) fn register_with_previous() -> Handler {
    PREVIOUS.get_or_init(|| {
        let mut table: [user_opcode_handler_t; OPCODES] = [None; OPCODES];
        for opcode in Opcodes::ALL.probed() {
            if let Some(entry) = table.get_mut(usize::from(opcode)) {
                // SAFETY: reads the process-wide user opcode handler table for a valid opcode.
                *entry = unsafe { zend_get_user_opcode_handler(opcode) };
            }
        }
        return table;
    });
    set(Opcodes::ALL, |_| return Some(probe));
    let mut nop = zend_op {
        opcode: ZEND_NOP,
        op1_type: IS_UNUSED,
        op2_type: IS_UNUSED,
        result_type: IS_UNUSED,
        ..zend_op::default()
    };
    // SAFETY: a NOP with unused operands needs no operand to pick its handler; while every opcode
    // has a user handler, the VM picks the ZEND_USER_OPCODE handler, which is the probe label.
    unsafe { zend_vm_set_opcode_handler(&raw mut nop) };
    // SAFETY: `nop` is a live local opcode.
    return unsafe { Handler::of(&raw const nop) };
}

pub(crate) fn watch_exceptions(label: Handler) {
    // SAFETY: the executor globals of the request thread, whose exception opcodes the engine set up
    // before any extension's request startup.
    for op in unsafe { &mut (*zend::executor_globals()).exception_op } {
        // SAFETY: a live opcode of the request thread.
        unsafe { label.install(op) };
    }
}

pub(crate) fn unregister() {
    set(Opcodes::ALL, previous);
}

pub(crate) fn with_real_handlers<R>(opcodes: Opcodes, body: impl FnOnce() -> R) -> Option<R> {
    return threads::with_handler_table(|| {
        set(opcodes, previous);
        let result = body();
        set(opcodes, |_| return Some(probe));
        return result;
    });
}

pub(crate) unsafe fn opcodes_of(op_array: *const zend_op_array, present: &mut Opcodes) {
    // SAFETY: the caller passes a live op array.
    for op in unsafe { ops(op_array) } {
        present.insert(op.opcode);
    }
}

unsafe fn ops<'a>(op_array: *const zend_op_array) -> &'a mut [zend_op] {
    // SAFETY: the caller passes a live op array whose `last` opcodes start at `opcodes`.
    let (opcodes, last) = unsafe { ((*op_array).opcodes, (*op_array).last) };
    let Ok(last) = usize::try_from(last) else {
        return &mut [];
    };
    if opcodes.is_null() {
        return &mut [];
    }
    // SAFETY: as above; the owner thread is the only writer of the opcodes.
    return unsafe { slice::from_raw_parts_mut(opcodes, last) };
}

pub(crate) unsafe fn reset_handlers(op_array: *const zend_op_array) {
    // SAFETY: forwarded from the caller.
    for op in unsafe { ops(op_array) } {
        // SAFETY: a live opcode of the op array; the caller removed opcov's user handler for its
        // opcode, so the VM picks the opcode's real handler.
        unsafe { zend_vm_set_opcode_handler(op) };
    }
}

pub(crate) unsafe fn plain_handlers(
    opcodes: *mut zend_op,
    producers: &[(usize, u8)],
) -> Option<Vec<(usize, Handler)>> {
    let mut present = Opcodes::default();
    for &(op, _) in producers {
        // SAFETY: the caller passes live opcodes and producer indexes below `last`.
        present.insert(unsafe { (*opcodes.wrapping_add(op)).opcode });
    }
    return with_real_handlers(present, || {
        return producers
            .iter()
            .map(|&(op, plain_type)| {
                let opcode = opcodes.wrapping_add(op);
                // SAFETY: the caller passes live opcodes and producer indexes below `last`; opcov's
                // user handler is removed for the producers' opcodes, so the VM picks the real
                // handler for the operand types, which are put back right after.
                unsafe {
                    let smart_type = (*opcode).result_type;
                    let smart = Handler::of(opcode);
                    (*opcode).result_type = plain_type;
                    zend_vm_set_opcode_handler(opcode);
                    let plain = Handler::of(opcode);
                    (*opcode).result_type = smart_type;
                    smart.install(opcode);
                    return (op, plain);
                }
            })
            .collect();
    });
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Outcome {
    Continue,
    Forward,
}

impl From<After> for Outcome {
    fn from(after: After) -> Self {
        return match after {
            After::Restored => Self::Continue,
            After::Armed => Self::Forward,
        };
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Hit {
    Done(Outcome),
    Adopt,
}

impl Engine {
    unsafe fn hit_simply(&mut self, id: UnitId, frame: Frame) -> Option<Outcome> {
        if !self.pending.is_empty() {
            return None;
        }
        let mut firing = self.firing(id, frame)?;
        let op = frame.op(firing.unit.opcodes?)?;
        // SAFETY: the caller passes the frame the VM is executing, which runs this unit's opcodes.
        if unsafe { firing.unit.knows(op, frame) } {
            return Some(Outcome::Forward);
        }
        let probe = firing.unit.probed.probe_at(op)?;
        let slot = firing.unit.probes.get(probe)?;
        let (armed, source) = (slot.armed, slot.source);
        if armed.is_empty() || !armed.within(Roles::SIMPLE) {
            return None;
        }
        let decided = if armed.contains(Role::Source) {
            let source = source.filter(|_| return !firing.unit.records_paths())?;
            // SAFETY: as above.
            match unsafe { firing.unit.decide(source, frame) } {
                Verdict::Unknown => return None,
                verdict @ (Verdict::Taken(_) | Verdict::Untracked) => Some((source, verdict)),
            }
        } else {
            None
        };
        firing.arrive(armed, u32::try_from(probe).ok()?);
        if let Some((source, verdict)) = decided {
            firing.conclude(source, verdict);
        }
        return Some(firing.after(probe).into());
    }

    unsafe fn hit(&mut self, op_array: *const zend_op_array, frame: Frame) -> Hit {
        // SAFETY: forwarded from the caller.
        let reserved = unsafe { Reserved::read(op_array, self.slot) };
        let id = match reserved {
            Reserved::Unknown | Reserved::Deferred(_) if self.label.is_some() => return Hit::Adopt,
            Reserved::Unknown | Reserved::Deferred(_) | Reserved::NoProbes => {
                return Hit::Done(Outcome::Forward);
            }
            Reserved::Unit(id) => id,
        };
        let Some(unit) = self.units.get_mut(id) else {
            return Hit::Done(Outcome::Forward);
        };
        let Some(opcodes) = unit.opcodes else {
            return Hit::Done(Outcome::Forward);
        };
        let Some(probe) = frame
            .op(opcodes)
            .and_then(|op| return unit.probed.probe_at(op))
        else {
            return Hit::Done(Outcome::Forward);
        };
        let Some(armed) = unit.probes.get(probe).map(|slot| return slot.armed) else {
            return Hit::Done(Outcome::Forward);
        };
        if armed.is_empty() {
            return Hit::Done(Outcome::Forward);
        }
        #[cfg(feature = "engine-selftest")]
        inject_panic();
        // SAFETY: the frame is the one the VM is executing and the probe belongs to its unit.
        return Hit::Done(unsafe { self.trigger(id, probe, frame) }.into());
    }
}

#[cfg(feature = "engine-selftest")]
fn inject_panic() {
    assert!(
        !INJECT_PANIC.swap(false, std::sync::atomic::Ordering::Relaxed),
        "deliberate panic injected into the probe callback"
    );
}

#[cfg(feature = "engine-selftest")]
fn panic_injected() -> bool {
    return INJECT_PANIC.load(std::sync::atomic::Ordering::Relaxed);
}

#[cfg(not(feature = "engine-selftest"))]
const fn panic_injected() -> bool {
    return false;
}

unsafe fn fire_simply(execute_data: *mut zend_execute_data) -> Option<Outcome> {
    // SAFETY: the VM passes the frame of the opcode it is executing.
    let (opline, function) = unsafe { ((*execute_data).opline, (*execute_data).func) };
    if panic_injected() || function.is_null() || opline.is_null() {
        return None;
    }
    // SAFETY: a non-null frame function is live while its frame runs.
    if !unsafe { zend::is_user_code(function) } {
        return None;
    }
    return with_idle_engine(|engine| {
        // SAFETY: user code is an op array, live while its frame runs.
        let reserved = unsafe { Reserved::read(&raw const (*function).op_array, engine.slot) };
        let Reserved::Unit(id) = reserved else {
            return None;
        };
        let frame = Frame {
            execute_data,
            opline,
        };
        // SAFETY: the frame is the one the VM is executing and runs the unit's opcodes.
        return unsafe { engine.hit_simply(id, frame) };
    });
}

unsafe fn fire(execute_data: *mut zend_execute_data) -> Outcome {
    if threads::foreign() {
        return Outcome::Forward;
    }
    // SAFETY: the VM passes the frame of the opcode it is executing.
    let (opline, function) = unsafe { ((*execute_data).opline, (*execute_data).func) };
    // SAFETY: a non-null frame function is live while its frame runs.
    if function.is_null() || opline.is_null() || !unsafe { zend::is_user_code(function) } {
        return Outcome::Forward;
    }
    let frame = Frame {
        execute_data,
        opline,
    };
    // SAFETY: checked non-null above.
    if unsafe { (*opline).opcode } == ZEND_HANDLE_EXCEPTION {
        with_engine(|engine| engine.discard_frame(frame.key()));
        return Outcome::Forward;
    }
    // SAFETY: user code is an op array.
    let op_array = unsafe { &raw mut (*function).op_array };
    // SAFETY: `op_array` and `opline` belong to the running frame.
    let first = with_engine(|engine| return unsafe { engine.hit(op_array, frame) });
    return match first {
        Some(Hit::Done(outcome)) => outcome,
        // SAFETY: `op_array` is the running frame's live op array.
        Some(Hit::Adopt) if unsafe { compiler::adopt(op_array) } => {
            // SAFETY: as above.
            match with_engine(|engine| return unsafe { engine.hit(op_array, frame) }) {
                Some(Hit::Done(outcome)) => outcome,
                Some(Hit::Adopt) | None => Outcome::Forward,
            }
        }
        Some(Hit::Adopt) | None => Outcome::Forward,
    };
}

unsafe fn forward(execute_data: *mut zend_execute_data) -> c_int {
    // SAFETY: the VM passes the frame of the opcode it is executing.
    let opline = unsafe { (*execute_data).opline };
    if opline.is_null() {
        return ZEND_USER_OPCODE_DISPATCH;
    }
    // SAFETY: checked non-null above; the opcode belongs to the running frame.
    let opcode = unsafe { (*opline).opcode };
    return previous(opcode).map_or(ZEND_USER_OPCODE_DISPATCH, |handler| {
        // SAFETY: a handler another extension registered for this opcode, called as the VM would.
        return unsafe { handler(execute_data) };
    });
}

unsafe extern "C" fn probe(execute_data: *mut zend_execute_data) -> c_int {
    // SAFETY: the VM calls this handler with the frame of the opcode it is executing.
    let outcome = unsafe { fire_simply(execute_data) }.unwrap_or_else(|| {
        // SAFETY: as above.
        return guard(EntryPoint::Probe, Outcome::Forward, || unsafe {
            return fire(execute_data);
        });
    });
    return match outcome {
        Outcome::Continue => ZEND_USER_OPCODE_CONTINUE,
        // SAFETY: as above.
        Outcome::Forward => unsafe { forward(execute_data) },
    };
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn probed_lists_inserted_opcodes_in_order_without_the_user_opcode() {
        let mut opcodes = Opcodes::default();
        for opcode in [255, 0, 64, ZEND_USER_OPCODE, 63, 128, 64] {
            opcodes.insert(opcode);
        }
        assert_eq!(
            opcodes.probed().collect::<Vec<_>>(),
            [0, 63, 64, 128, 255],
            "each inserted opcode once, ascending, ZEND_USER_OPCODE left out"
        );
        assert!(
            Opcodes::ALL
                .probed()
                .eq((0..=u8::MAX).filter(|&opcode| return opcode != ZEND_USER_OPCODE)),
            "every opcode but ZEND_USER_OPCODE"
        );
        assert_eq!(Opcodes::default().probed().count(), 0, "nothing inserted");
    }
}
