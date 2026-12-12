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
                consumer(
                    "Search\\AbstractContext::addDocument",
                    1,
                    Resolution::Dispatched
                ),
                consumer("Search\\ContextualIndexer::index", 1, Resolution::Typed),
                consumer("Search\\ExplicitIndexer::index", 1, Resolution::Dispatched),
                consumer(
                    "Search\\IndexContext::addDocument",
                    1,
                    Resolution::Dispatched
                ),
                consumer("Search\\OptionalIndexer::index", 1, Resolution::Dispatched),
                consumer(
                    "Search\\PooledContext::addDocument",
                    1,
                    Resolution::Dispatched
                ),
                consumer("Search\\SharedIndexer::index", 1, Resolution::Typed),
                consumer("Actions\\BuiltAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\EscapingAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\ExposedAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\MutatingAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\PooledAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\WritableAction::handle", 2, Resolution::Dispatched),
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
            "a getter or a context method used after the setter took another class, through a delegating setter too, and a constructor parameter bound to another class are no consumers, also for a protected property a subclass inherits or forwards through parent::__construct and when a class is built by `new $class` whose class-string is declared or inferred, while a `new $class(...)` of an unknown class keeps only a class its arguments could construct possible; a subclass writing the changed class into the property makes it typed; a strategy set in the constructor on a readonly, unshared context property holds in every method of the class, also through a subclass that forwards its own parameter to parent::__construct and a setter the context inherits, unless the property is writable, its class is a singleton, the class is built explicitly, another method writes it, it escapes, or code outside reads it to write it; a strategy set to the changed class or contextually bound to it is typed; a call through the interface whose class is not determined, also after a branch, a widening set, a method writing the property, an escape, a reassignment or in a loop that sets it again, is possible"
        );
    }

    #[test]
    fn a_narrowed_getter_and_an_injected_strategy_reach_their_own_class() {
        assert_eq!(
            consumers("App\\Search\\QdrantIndexStrategy::buildDocument"),
            [
                consumer("Actions\\HeldAction::handle", 1, Resolution::Typed),
                consumer("Jobs\\QdrantJob::handle", 1, Resolution::Typed),
                consumer(
                    "Search\\AbstractContext::addDocument",
                    1,
                    Resolution::Dispatched
                ),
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
                consumer(
                    "Search\\PooledContext::addDocument",
                    1,
                    Resolution::Dispatched
                ),
                consumer("Search\\SharedIndexer::index", 1, Resolution::Typed),
                consumer("Actions\\BuiltAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\EscapingAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\ExposedAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\ForwardedAction::handle", 2, Resolution::Typed),
                consumer("Actions\\MutatingAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\PooledAction::handle", 2, Resolution::Dispatched),
                consumer("Actions\\ReadAction::handle", 2, Resolution::Typed),
                consumer("Actions\\WritableAction::handle", 2, Resolution::Dispatched),
                consumer("Jobs\\BranchJob::handle", 2, Resolution::Dispatched),
                consumer("Jobs\\DelegatedJob::handle", 2, Resolution::Typed),
                consumer("Jobs\\IndexerJob::injected", 2, Resolution::Typed),
                consumer("Jobs\\IndexerJob::explicit", 2, Resolution::Dispatched),
                consumer("Jobs\\InheritedJob::handle", 2, Resolution::Typed),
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
    fn a_readonly_property_a_clone_may_reinitialise_may_hold_a_subclass() {
        assert_eq!(
            consumers("App\\Clones\\RemoteDisk::write"),
            [
                consumer("Clones\\AliasedWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\ClonedWithWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\DeepCopiedWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\InheritedWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\PublicSetWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\ReinitialisedWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\TraitedWrite::handle", 1, Resolution::Typed),
            ],
            "since PHP 8.3 __clone() may reinitialise a readonly property, also through an alias of $this or a dynamic name, and since \
             PHP 8.5 clone() with properties may set it, from anywhere when it is public(set), so the clone's property may \
             hold the subclass; opcov reads no vendor code, so a vendor parent class may reinitialise a protected one and \
             a vendor trait any; a clone that writes only another property leaves RelabelledWrite's disk exactly a \
             Disk, and a vendor parent cannot reach PrivatelyInheritedWrite's private one"
        );
        assert_eq!(
            consumers("App\\Clones\\Disk::write"),
            [
                consumer("Clones\\AliasedWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\ClonedWithWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\DeepCopiedWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\InheritedWrite::handle", 1, Resolution::Typed),
                consumer(
                    "Clones\\PrivatelyInheritedWrite::handle",
                    1,
                    Resolution::Typed
                ),
                consumer("Clones\\PublicSetWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\ReinitialisedWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\RelabelledWrite::handle", 1, Resolution::Typed),
                consumer("Clones\\TraitedWrite::handle", 1, Resolution::Typed),
            ],
            "the declared class's own method stays a call target of every holder"
        );
    }

    #[test]
    fn an_unbound_class_the_container_injects_is_not_one_of_its_subclasses() {
        assert_eq!(
            consumers("App\\Files\\WebDavFilesystemService::createFile"),
            [
                consumer("Files\\AnonymousCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ExplicitCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ForwardedCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ParentCreate::handle", 1, Resolution::Typed),
                consumer(
                    "Files\\WebDavFilesystemService::mounted",
                    1,
                    Resolution::Typed
                ),
                consumer("Files\\WritableCreate::handle", 1, Resolution::Typed),
            ],
            "CreateFile is only built by the container, which builds the unbound FilesystemService itself into its readonly \
             property, so the override is no call target there; a class built with `new` (also as an anonymous subclass), one whose subclass constructor \
             writes the property itself or forwards a parameter typed by the subclass, and a writable property still may \
             hold the subclass"
        );
        assert_eq!(
            consumers("App\\Files\\FilesystemService::createFile"),
            [
                consumer("Files\\AnonymousCreate::handle", 1, Resolution::Typed),
                consumer("Files\\CreateFile::createNewFile", 1, Resolution::Typed),
                consumer("Files\\ExplicitCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ExtendedCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ForwardedCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ParentCreate::handle", 1, Resolution::Typed),
                consumer("Files\\WritableCreate::handle", 1, Resolution::Typed),
                consumer("Files\\CreateFile::run", 2, Resolution::Typed),
            ],
            "the injected class's own method stays a call target"
        );
        assert_eq!(
            consumers("App\\Files\\ExtendedDavService::createFile"),
            [
                consumer("Files\\AnonymousCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ExplicitCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ExtendedCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ForwardedCreate::handle", 1, Resolution::Typed),
                consumer("Files\\ParentCreate::handle", 1, Resolution::Typed),
                consumer("Files\\WritableCreate::handle", 1, Resolution::Typed),
            ],
            "an extend() closure may hand out a subclass, so ExtendedCreate stays; CreateFile holds exactly a FilesystemService"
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
