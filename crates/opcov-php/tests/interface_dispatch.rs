#[cfg(test)]
mod interface_dispatch {
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Query, Request, Resolution};

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root =
                Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/interface_dispatch");
            return Index::build(&Project::open(&root).unwrap()).unwrap();
        });
    }

    fn consumers(target: &str) -> Vec<(String, u32, Resolution)> {
        let query = Query {
            changes: Vec::new(),
            request: Request {
                targets: vec![format!("method {target}").parse().unwrap()],
                within: Vec::new(),
            },
            depth: 2,
        };
        return index()
            .answer(&query)
            .tree
            .consumers
            .into_iter()
            .map(|consumer| {
                return (
                    consumer.member.unwrap_or(consumer.path),
                    consumer.depth,
                    consumer.resolution,
                );
            })
            .collect();
    }

    fn consumer(member: &str, depth: u32, resolution: Resolution) -> (String, u32, Resolution) {
        return (format!("method App\\{member}"), depth, resolution);
    }

    #[test]
    fn a_strategy_set_or_bound_to_another_class_does_not_reach_the_changed_implementation() {
        assert_eq!(
            consumers("App\\Search\\FileIndexStrategy::buildDocument"),
            [
                consumer("Search\\ContextualIndexer::index", 1, Resolution::Typed),
                consumer("Search\\ExplicitIndexer::index", 1, Resolution::Dispatched),
                consumer(
                    "Search\\IndexContext::addDocument",
                    1,
                    Resolution::Dispatched
                ),
                consumer("Search\\OptionalIndexer::index", 1, Resolution::Dispatched),
                consumer("Search\\SharedIndexer::index", 1, Resolution::Typed),
                consumer("Jobs\\BranchJob::handle", 2, Resolution::Dispatched),
                consumer("Jobs\\FileJob::handle", 2, Resolution::Typed),
                consumer("Jobs\\IndexerJob::contextual", 2, Resolution::Typed),
                consumer("Jobs\\IndexerJob::explicit", 2, Resolution::Dispatched),
                consumer("Jobs\\UnresolvedJob::handle", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::reset", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::swap", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::escape", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::reassign", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::loop", 2, Resolution::Dispatched),
            ],
            "a getter or a context method used after the setter took another class, through a delegating setter too, and a constructor parameter bound to another class are no consumers, also for a protected property a subclass inherits or forwards through parent::__construct and when a class is built by `new $class` whose class-string is declared or inferred, while a `new $class(...)` of an unknown class keeps only a class its arguments could construct possible; a subclass writing the changed class into the property makes it typed; a strategy set to the changed class or contextually bound to it is typed; a call through the interface whose class is not determined, also after a branch, a widening set, a method writing the property, an escape, a reassignment or in a loop that sets it again, is possible"
        );
    }

    #[test]
    fn a_narrowed_getter_and_an_injected_strategy_reach_their_own_class() {
        assert_eq!(
            consumers("App\\Search\\QdrantIndexStrategy::buildDocument"),
            [
                consumer("Jobs\\QdrantJob::handle", 1, Resolution::Typed),
                consumer("Search\\BaseIndexer::index", 1, Resolution::Typed),
                consumer("Search\\ChildIndexer::reindex", 1, Resolution::Typed),
                consumer("Search\\ExplicitIndexer::index", 1, Resolution::Dispatched),
                consumer("Search\\ForwardingIndexer::forward", 1, Resolution::Typed),
                consumer(
                    "Search\\IndexContext::addDocument",
                    1,
                    Resolution::Dispatched
                ),
                consumer("Search\\InjectedIndexer::index", 1, Resolution::Typed),
                consumer("Search\\OptionalIndexer::index", 1, Resolution::Dispatched),
                consumer("Search\\SharedIndexer::index", 1, Resolution::Typed),
                consumer("Jobs\\BranchJob::handle", 2, Resolution::Dispatched),
                consumer("Jobs\\DelegatedJob::handle", 2, Resolution::Typed),
                consumer("Jobs\\IndexerJob::injected", 2, Resolution::Typed),
                consumer("Jobs\\IndexerJob::explicit", 2, Resolution::Dispatched),
                consumer("Jobs\\UnresolvedJob::handle", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::reset", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::swap", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::escape", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::reassign", 2, Resolution::Dispatched),
                consumer("Jobs\\WidenedJob::loop", 2, Resolution::Dispatched),
            ],
            "the getter after the setter is typed to the class set, the context reaches it through the narrowed property, and the unconditional binding types the injected strategy"
        );
    }

    #[test]
    fn a_dispatched_consumer_is_written_as_dispatched() {
        assert_eq!(
            serde_json::to_value(Resolution::Dispatched).unwrap(),
            serde_json::json!("dispatched")
        );
    }
}
