#[cfg(test)]
mod queue_hooks {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/queue_hooks");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            return Index::build(&Project::open(&root()).unwrap()).unwrap();
        });
    }

    fn uses(targets: &[&str]) -> Vec<String> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec!["app/Uses".to_owned()],
        };
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return format!(
                    "{}:{} {} {:?}",
                    found.path, found.line, found.target, found.resolution
                );
            })
            .collect();
    }

    fn methods(class: &str, names: &[&str]) -> Vec<String> {
        return names
            .iter()
            .map(|name| return format!("method {class}::{name}"))
            .collect();
    }

    fn found(targets: &[String]) -> Vec<String> {
        let targets: Vec<&str> = targets.iter().map(String::as_str).collect();
        return uses(&targets);
    }

    fn at(line: u32, class: &str, names: &[&str]) -> Vec<String> {
        let mut found: Vec<String> = names
            .iter()
            .map(|name| {
                return format!("app/Uses/Dispatches.php:{line} method {class}::{name} Typed");
            })
            .collect();
        found.sort();
        return found;
    }

    #[test]
    fn dispatching_a_queued_job_reaches_every_hook_the_queue_calls() {
        assert_eq!(
            found(&methods(
                "App\\Jobs\\Report",
                &[
                    "handle",
                    "middleware",
                    "displayName",
                    "tries",
                    "backoff",
                    "retryUntil",
                    "tags",
                    "uniqueId",
                    "summary",
                ],
            )),
            at(
                28,
                "App\\Jobs\\Report",
                &[
                    "handle",
                    "middleware",
                    "displayName",
                    "tries",
                    "backoff",
                    "retryUntil",
                    "tags",
                ],
            ),
            "uniqueId without ShouldBeUnique and a plain helper are never called by the queue"
        );
    }

    #[test]
    fn creating_a_unique_job_reaches_its_lock_hooks() {
        assert_eq!(
            found(&methods(
                "App\\Jobs\\Unique",
                &["uniqueId", "uniqueFor", "uniqueVia"]
            )),
            at(
                29,
                "App\\Jobs\\Unique",
                &["uniqueId", "uniqueFor", "uniqueVia"]
            ),
        );
    }

    #[test]
    fn invoke_runs_a_job_only_when_it_has_no_handle() {
        assert_eq!(
            found(&[
                "method App\\Jobs\\Invoked::__invoke".to_owned(),
                "method App\\Jobs\\Handled::__invoke".to_owned(),
                "method App\\Jobs\\Handled::handle".to_owned(),
            ]),
            [
                "app/Uses/Dispatches.php:30 method App\\Jobs\\Invoked::__invoke Typed",
                "app/Uses/Dispatches.php:31 method App\\Jobs\\Handled::handle Typed",
            ],
        );
    }

    #[test]
    fn a_dispatchable_job_preparing_for_dispatch_is_asked_first() {
        assert_eq!(
            found(&methods("App\\Jobs\\Prepared", &["prepareForDispatch"])),
            at(32, "App\\Jobs\\Prepared", &["prepareForDispatch"]),
        );
    }

    #[test]
    fn scheduling_a_job_by_class_reaches_its_handle_and_hooks() {
        assert_eq!(
            found(&methods("App\\Jobs\\Scheduled", &["handle", "backoff"])),
            at(34, "App\\Jobs\\Scheduled", &["handle", "backoff"]),
        );
    }

    #[test]
    fn the_middleware_a_job_or_queued_listener_returns_runs_where_they_are_queued() {
        assert_eq!(
            found(&[
                "method App\\Queue\\Throttle::handle".to_owned(),
                "method App\\Queue\\Overlap::handle".to_owned(),
                "method App\\Queue\\Overlap::expireAfter".to_owned(),
                "method App\\Queue\\Limit::handle".to_owned(),
                "method App\\Queue\\Unlisted::handle".to_owned(),
                "method App\\Queue\\Gated::handle".to_owned(),
                "method App\\Queue\\Built::handle".to_owned(),
            ]),
            [
                "app/Uses/Dispatches.php:28 method App\\Queue\\Built::handle Typed",
                "app/Uses/Dispatches.php:28 method App\\Queue\\Gated::handle Typed",
                "app/Uses/Dispatches.php:28 method App\\Queue\\Limit::handle Typed",
                "app/Uses/Dispatches.php:28 method App\\Queue\\Overlap::handle Typed",
                "app/Uses/Dispatches.php:28 method App\\Queue\\Throttle::handle Typed",
                "app/Uses/Dispatches.php:33 method App\\Queue\\Throttle::handle Typed",
            ],
            "a closure's return inside middleware() lists nothing; a static factory returns its declared static or new static"
        );
    }

    #[test]
    fn dispatching_an_event_reaches_the_hooks_of_its_queued_listeners() {
        assert_eq!(
            found(
                &[
                    methods(
                        "App\\Listeners\\SendReceipt",
                        &[
                            "handle",
                            "shouldQueue",
                            "viaQueue",
                            "middleware",
                            "retryUntil",
                            "failed",
                            "uniqueId",
                            "displayName",
                        ],
                    ),
                    methods("App\\Listeners\\LogOrder", &["handle", "viaQueue"]),
                ]
                .concat()
            ),
            [
                at(33, "App\\Listeners\\LogOrder", &["handle"]),
                at(
                    33,
                    "App\\Listeners\\SendReceipt",
                    &[
                        "handle",
                        "shouldQueue",
                        "viaQueue",
                        "middleware",
                        "retryUntil",
                        "failed",
                    ],
                ),
            ]
            .concat(),
            "a listener that is not queued has no queue hooks, uniqueId needs ShouldBeUnique, and a queued listener is no bus job"
        );
    }

    #[test]
    fn middleware_given_to_through_on_a_dispatch_runs_where_it_is_dispatched() {
        assert_eq!(
            found(&[
                "method App\\Queue\\Single::handle".to_owned(),
                "method App\\Queue\\Piped::handle".to_owned(),
                "method App\\Jobs\\Thru::handle".to_owned(),
            ]),
            [
                "app/Uses/Dispatches.php:35 method App\\Jobs\\Thru::handle Typed",
                "app/Uses/Dispatches.php:35 method App\\Queue\\Single::handle Typed",
                "app/Uses/Dispatches.php:36 method App\\Jobs\\Thru::handle Typed",
                "app/Uses/Dispatches.php:36 method App\\Queue\\Single::handle Typed",
            ],
            "through() on anything but a dispatch passes no job middleware"
        );
    }

    #[test]
    fn a_queued_mailable_is_sent_through_its_own_wrapper_not_as_a_bus_job() {
        assert_eq!(
            found(&methods(
                "App\\Mail\\Receipt",
                &["displayName", "tries", "queue"]
            )),
            Vec::<String>::new(),
        );
    }

    #[test]
    fn unique_lock_hooks_apply_to_unique_broadcast_events_too() {
        assert_eq!(
            found(&[
                "method App\\Events\\Pinged::uniqueId".to_owned(),
                "method App\\Events\\Ponged::uniqueId".to_owned(),
            ]),
            at(39, "App\\Events\\Pinged", &["uniqueId"]),
        );
    }

    #[test]
    fn through_on_a_class_is_no_middleware() {
        assert_eq!(
            found(&["method App\\Queue\\Held::handle".to_owned()]),
            [
                "app/Uses/HeldThrough.php:12 method App\\Queue\\Held::handle Typed",
                "app/Uses/HeldThrough.php:13 method App\\Queue\\Held::handle Unresolved(Receiver)",
            ],
            "through() is the pending dispatch's and the queueable job's, both object-side, so a class-side through() on an unknown class passes no middleware while an unknown object still does"
        );
    }

    #[test]
    fn a_through_on_a_pending_dispatch_still_runs_the_middleware() {
        assert_eq!(
            found(&["method App\\Queue\\Held::handle".to_owned()])
                .into_iter()
                .filter(|found| return found.starts_with("app/Uses/HeldThrough.php:12"))
                .collect::<Vec<String>>(),
            ["app/Uses/HeldThrough.php:12 method App\\Queue\\Held::handle Typed"],
            "a pending dispatch's through() still passes the middleware it is given"
        );
    }

    #[test]
    fn schedule_job_dispatches_any_class_it_is_given() {
        assert_eq!(
            found(&[
                "method App\\Jobs\\Plain::handle".to_owned(),
                "method App\\Jobs\\PlainInvoked::__invoke".to_owned(),
                "method App\\Jobs\\Unscheduled::handle".to_owned(),
            ]),
            [
                "app/Uses/Dispatches.php:41 method App\\Jobs\\Plain::handle Typed",
                "app/Uses/Dispatches.php:42 method App\\Jobs\\PlainInvoked::__invoke Typed",
            ],
            "a plain class nobody schedules is no job"
        );
    }
}
