#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod readonly_disablers {
    use std::fs;
    use std::path::Path;

    use opcov_php::{Index, Project, Query, Request};

    use crate::fixture::fixture_copy;

    const RELABELLED: &str = "method App\\Clones\\RelabelledWrite::handle";

    fn reaches_relabelled(disabler: Option<&str>) -> bool {
        let name = format!("readonly-disablers-{}", disabler.unwrap_or("none"));
        let root = fixture_copy("interface_dispatch", &name);
        if let Some(disabler) = disabler {
            let source = Path::new(env!("CARGO_MANIFEST_DIR"))
                .join("tests/fixtures/readonly_disablers")
                .join(format!("{disabler}.php"));
            let target = root.join("app/Disablers");
            fs::create_dir_all(&target).unwrap();
            fs::copy(source, target.join(format!("{disabler}.php"))).unwrap();
        }
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let query = Query {
            changes: Vec::new(),
            request: Request {
                targets: vec!["method App\\Clones\\RemoteDisk::write".parse().unwrap()],
                within: Vec::new(),
            },
            depth: 1,
        };
        let reached = index
            .answer(&query)
            .tree
            .consumers
            .into_iter()
            .any(|consumer| {
                return consumer.member.as_deref() == Some(RELABELLED);
            });
        fs::remove_dir_all(&root).unwrap();
        return reached;
    }

    #[test]
    fn without_a_disabler_a_readonly_property_only_the_container_fills_is_exact() {
        assert!(
            !reaches_relabelled(None),
            "nothing in the fixture may write RelabelledWrite's disk again"
        );
    }

    #[test]
    fn a_clone_call_through_a_string_names_no_property() {
        assert!(
            reaches_relabelled(Some("CloneString")),
            "the string 'clone' may be called as clone() with any properties"
        );
    }

    #[test]
    fn a_clone_first_class_callable_names_no_property() {
        assert!(
            reaches_relabelled(Some("CloneCallable")),
            "clone(...) may be called with any properties"
        );
    }

    #[test]
    fn a_spread_clone_call_names_no_property() {
        assert!(
            reaches_relabelled(Some("CloneSpread")),
            "clone(...$arguments) may pass any properties"
        );
    }

    #[test]
    fn a_clone_with_properties_built_at_run_time_names_no_property() {
        assert!(
            reaches_relabelled(Some("CloneDynamic")),
            "clone($object, $properties) may set any property"
        );
    }

    #[test]
    fn a_closure_bound_into_the_class_may_write_the_property() {
        assert!(
            reaches_relabelled(Some("ClosureBind")),
            "Closure::bind() runs the closure in RelabelledWrite's scope, where it writes the disk"
        );
    }

    #[test]
    fn a_reflection_write_may_set_the_property() {
        assert!(
            reaches_relabelled(Some("ReflectionWrite")),
            "ReflectionProperty::setValue() may initialise the disk of an object made without its constructor"
        );
    }
}
