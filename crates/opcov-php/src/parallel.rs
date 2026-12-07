use std::sync::OnceLock;

use rayon::{ThreadPool, ThreadPoolBuilder};

const MAGO_RECURSION_LIMIT: usize = 512;
const UNOPTIMISED_BYTES_PER_LEVEL: usize = 40 * 1024;
const HEADROOM: usize = 2;

const ANALYSIS_STACK: usize = MAGO_RECURSION_LIMIT * UNOPTIMISED_BYTES_PER_LEVEL * HEADROOM;

fn pool() -> &'static ThreadPool {
    static POOL: OnceLock<ThreadPool> = OnceLock::new();
    return POOL.get_or_init(|| {
        #[expect(
            clippy::expect_used,
            reason = "a pool that cannot start its threads leaves nothing to analyse with, as with rayon's global pool"
        )]
        let pool = ThreadPoolBuilder::new()
            .stack_size(ANALYSIS_STACK)
            .thread_name(|index| return format!("opcov-analysis-{index}"))
            .build()
            .expect("cannot start the analysis threads");
        return pool;
    });
}

pub(crate) fn analysed<T: Send>(work: impl FnOnce() -> T + Send) -> T {
    return pool().install(work);
}

#[derive(Debug, Default)]
pub(crate) struct Memo<T>(OnceLock<T>);

impl<T> Memo<T> {
    pub(crate) const fn new() -> Self {
        return Self(OnceLock::new());
    }

    pub(crate) fn get(&self) -> Option<&T> {
        return self.0.get();
    }

    pub(crate) fn get_or_compute(&self, compute: impl FnOnce() -> T) -> &T {
        if let Some(known) = self.0.get() {
            return known;
        }
        let computed = compute();
        return self.0.get_or_init(|| return computed);
    }
}
