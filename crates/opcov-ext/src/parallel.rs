use core::num::NonZeroUsize;
use std::{panic, sync::mpsc, thread};

const AHEAD: usize = 8;

pub(crate) fn in_order<T: Send, R: Send, E>(
    items: Vec<T>,
    work: impl Fn(T) -> R + Sync,
    mut consume: impl FnMut(R) -> Result<(), E>,
) -> Result<(), E> {
    let workers = thread::available_parallelism()
        .map_or(1, NonZeroUsize::get)
        .min(items.len());
    if workers <= 1 {
        return items
            .into_iter()
            .try_for_each(|item| return consume(work(item)));
    }
    let share = items.len().div_ceil(workers);
    let mut hands: Vec<Vec<T>> = (0..workers)
        .map(|_| return Vec::with_capacity(share))
        .collect();
    let mut items = items.into_iter();
    while items.len() > 0 {
        for (hand, item) in hands.iter_mut().zip(items.by_ref().take(workers)) {
            hand.push(item);
        }
    }
    return thread::scope(|scope| {
        let work = &work;
        let (results, handles): (Vec<_>, Vec<_>) = hands
            .into_iter()
            .map(|hand| {
                let (sender, receiver) = mpsc::sync_channel(AHEAD);
                let handle = scope.spawn(move || {
                    for item in hand {
                        if sender.send(work(item)).is_err() {
                            return;
                        }
                    }
                });
                return (receiver, handle);
            })
            .unzip();
        let consumed = results
            .iter()
            .cycle()
            .map_while(|receiver| return receiver.recv().ok())
            .try_for_each(&mut consume);
        drop(results);
        for handle in handles {
            if let Err(payload) = handle.join() {
                panic::resume_unwind(payload);
            }
        }
        return consumed;
    });
}

#[cfg(test)]
mod tests {
    use core::convert::Infallible;

    use super::in_order;

    #[test]
    fn results_arrive_in_the_order_of_their_items() {
        for count in [0_usize, 1, 2, 7, 1000] {
            let mut seen = Vec::new();
            let done = in_order(
                (0..count).collect(),
                |item| return item * 2,
                |result| {
                    seen.push(result);
                    return Ok::<_, Infallible>(());
                },
            );
            assert_eq!(done, Ok(()), "nothing fails for {count} items");
            assert_eq!(
                seen,
                (0..count).map(|item| return item * 2).collect::<Vec<_>>(),
                "{count} items stay in order"
            );
        }
    }

    #[test]
    fn a_failure_ends_the_work() {
        let mut seen = 0_usize;
        let done = in_order(
            (0..10_000_usize).collect(),
            |item| return item,
            |item| {
                seen += 1;
                return if item == 3 { Err("stopped") } else { Ok(()) };
            },
        );
        assert_eq!(done, Err("stopped"), "the failure is returned");
        assert_eq!(seen, 4, "nothing is consumed after it");
    }

    #[test]
    #[should_panic(expected = "work failed")]
    fn a_panic_in_the_work_reaches_the_caller() {
        let done = in_order(
            (0..100_usize).collect(),
            |item| {
                assert!(item != 50, "work failed");
            },
            |()| return Ok::<_, Infallible>(()),
        );
        assert_eq!(done, Ok(()), "not reached");
    }
}
