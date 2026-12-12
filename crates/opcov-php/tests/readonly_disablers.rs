#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod readonly_disablers {
    use std::fs;
    use std::path::{Path, PathBuf};

    use opcov_php::{Index, Project, Query, Request};

    use crate::fixture::{copy, fixture_copy};

    const RELABELLED: &str = "method App\\Clones\\RelabelledWrite::handle";

    fn disablers() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/readonly_disablers");
    }

    fn install(root: &Path, disabler: &str) {
        let target = root.join("app/Disablers");
        fs::create_dir_all(&target).unwrap();
        fs::copy(
            disablers().join(format!("{disabler}.php")),
            target.join(format!("{disabler}.php")),
        )
        .unwrap();
    }

    fn reaches_relabelled(disabler: Option<&str>) -> bool {
        let name = format!("readonly-disablers-{}", disabler.unwrap_or("none"));
        let root = fixture_copy("interface_dispatch", &name);
        if let Some(disabler) = disabler {
            install(&root, disabler);
        }
        return relabelled_reached(&root);
    }

    fn reaches_relabelled_over_vendor(disabler: &str) -> bool {
        let root = fixture_copy(
            "interface_dispatch",
            &format!("readonly-disablers-vendor-{disabler}"),
        );
        copy(&disablers().join("vendor"), &root.join("vendor"));
        install(&root, disabler);
        return relabelled_reached(&root);
    }

    fn relabelled_reached(root: &Path) -> bool {
        let index = Index::build(&Project::open(root).unwrap()).unwrap();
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
        fs::remove_dir_all(root).unwrap();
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

    #[test]
    fn unserialize_may_make_any_class_without_its_constructor() {
        assert!(
            reaches_relabelled(Some("Unserialized")),
            "unserialize() without allowed_classes may build a RelabelledWrite with any disk"
        );
    }

    #[test]
    fn unserialize_allowing_the_class_may_make_it_without_its_constructor() {
        assert!(
            reaches_relabelled(Some("UnserializedClass")),
            "allowed_classes names RelabelledWrite, so unserialize() may build one with any disk"
        );
    }

    #[test]
    fn unserialize_allowing_only_other_classes_leaves_the_property_exact() {
        assert!(
            !reaches_relabelled(Some("UnserializedElsewhere")),
            "allowed_classes names only RemoteDisk or no class, so no RelabelledWrite is built from the data"
        );
    }

    #[test]
    fn a_vendor_hydrator_may_make_any_class_without_its_constructor() {
        assert!(
            reaches_relabelled(Some("Hydrated")),
            "a deserializer builds whatever its type and the types of its properties name, beyond what opcov can read"
        );
    }

    #[test]
    fn eloquent_hydrate_runs_the_model_constructor() {
        assert!(
            !reaches_relabelled_over_vendor("HydratedModel"),
            "Model::hydrate() and Builder::hydrate() build each model through newFromBuilder() and \
             newInstance(), which run the constructor"
        );
    }

    #[test]
    fn eloquent_hydrate_through_a_vendor_override_may_skip_the_constructor() {
        assert!(
            reaches_relabelled_over_vendor("HydratedRawModel"),
            "a vendor trait replaces newFromBuilder(), so hydrate() may build the model without its constructor"
        );
    }

    #[test]
    fn a_name_built_at_run_time_handed_to_a_vendor_callable_parameter_may_be_clone() {
        assert!(
            reaches_relabelled_over_vendor("RuntimeEach"),
            "Collection::each() calls its callable, which 'clo' . $suffix may name as clone()"
        );
    }

    #[test]
    fn a_name_built_at_run_time_handed_to_an_unknown_receiver_may_reach_a_vendor_callable_parameter()
     {
        assert!(
            reaches_relabelled_over_vendor("RuntimeEachUnknown"),
            "the receiver is unknown, and Collection::each(), loaded through the return type, is a vendor method of \
             that name taking a callable"
        );
    }

    #[test]
    fn spelled_callables_and_mixed_vendor_parameters_leave_the_property_exact() {
        assert!(
            !reaches_relabelled_over_vendor("SpelledEach"),
            "a closure, a first-class callable and a literal name call nothing that may write the disk, and \
             Collection::where() takes a string as a key, not as a callable"
        );
    }

    #[test]
    fn a_clone_name_built_at_run_time_names_no_property() {
        assert!(
            reaches_relabelled(Some("RuntimeClone")),
            "'clo' . 'ne' may be called as clone() with any properties"
        );
    }

    #[test]
    fn a_callable_name_built_at_run_time_may_be_clone() {
        assert!(
            reaches_relabelled(Some("RuntimeCallable")),
            "call_user_func() may call the clone() a concatenation names"
        );
    }

    #[test]
    fn a_method_name_built_at_run_time_may_be_a_reflection_write() {
        assert!(
            reaches_relabelled(Some("RuntimeReflection")),
            "'set' . $suffix may name ReflectionProperty::setValue()"
        );
    }

    #[test]
    fn a_method_name_built_at_run_time_on_a_project_class_calls_only_code_opcov_reads() {
        assert!(
            !reaches_relabelled(Some("DynamicOnProject")),
            "RemoteDisk and its hierarchy are project classes, so any method a name picks is one opcov reads"
        );
    }

    #[test]
    fn a_method_name_built_at_run_time_on_a_vendor_class_may_be_a_rewriter() {
        assert!(
            reaches_relabelled(Some("DynamicOnVendor")),
            "DeepCopy is vendor code opcov does not read, so the name may pick a method that rewrites the disk"
        );
    }

    #[test]
    fn a_parameter_that_may_be_a_name_may_name_clone() {
        assert!(
            reaches_relabelled(Some("ClosureOrName")),
            "a Closure|string parameter may hold 'clone'"
        );
    }

    #[test]
    fn calls_of_closures_and_spelled_names_leave_the_property_exact() {
        assert!(
            !reaches_relabelled(Some("SpelledCalls")),
            "a Closure parameter, variables holding only closures, a first-class callable and a literal method \
             name call nothing that may write the disk"
        );
    }
}
