#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod readonly_disablers {
    use std::fs;
    use std::path::{Path, PathBuf};

    use mago_prelude::Prelude;
    use opcov_php::{Index, Project, Query, Request};

    use crate::fixture::{copy, fixture_copy};

    const RELABELLED: &str = "method App\\Clones\\RelabelledWrite::handle";
    const PRELUDE: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/prelude.bin"));
    const UNTYPED_NON_CALLABLES: [&str; 2] = ["dio_fcntl", "imagefilter"];
    const UOPZ: &str = "uopz_";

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

    fn reaches_relabelled_with(name: &str, source: &str) -> bool {
        let root = fixture_copy("interface_dispatch", &format!("readonly-disablers-{name}"));
        let target = root.join("app/Disablers");
        fs::create_dir_all(&target).unwrap();
        fs::write(target.join(format!("{name}.php")), source).unwrap();
        return relabelled_reached(&root);
    }

    fn uopz_functions() -> Vec<String> {
        let prelude = Prelude::decode(PRELUDE).unwrap();
        let mut functions: Vec<String> = prelude
            .metadata
            .function_likes
            .values()
            .filter(|function| return function.kind.is_function())
            .map(|function| return function.original_name.to_string())
            .filter(|function| return function.starts_with(UOPZ))
            .collect();
        functions.sort();
        return functions;
    }

    fn untyped_variadic_functions() -> Vec<String> {
        let prelude = Prelude::decode(PRELUDE).unwrap();
        let mut functions: Vec<String> = prelude
            .metadata
            .function_likes
            .values()
            .filter(|function| {
                return function.kind.is_function()
                    && function.parameters.iter().any(|parameter| {
                        return parameter.flags.is_variadic()
                            && parameter.type_declaration_metadata.is_none()
                            && parameter.type_metadata.is_none();
                    });
            })
            .map(|function| return function.original_name.to_string())
            .filter(|function| {
                return !UNTYPED_NON_CALLABLES.contains(&function.as_str())
                    && !function.starts_with(UOPZ);
            })
            .collect();
        functions.sort();
        return functions;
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
    fn a_clone_through_a_function_alias_with_properties_built_at_run_time_names_no_property() {
        assert!(
            reaches_relabelled(Some("CloneAliased")),
            "copy() is clone() imported under another name, called with properties built at run time"
        );
    }

    #[test]
    fn a_clone_first_class_callable_through_a_function_alias_names_no_property() {
        assert!(
            reaches_relabelled(Some("CloneAliasedCallable")),
            "copy(...) is clone(...), which may be called with any properties"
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
    fn unserialize_through_a_function_alias_may_make_any_class_without_its_constructor() {
        assert!(
            reaches_relabelled(Some("UnserializedAliased")),
            "restore() is unserialize() imported under another name, without allowed_classes"
        );
    }

    #[test]
    fn an_aliased_unserialize_allowing_only_other_classes_leaves_the_property_exact() {
        assert!(
            !reaches_relabelled(Some("UnserializedAliasedElsewhere")),
            "restore() is unserialize(), and allowed_classes names only RemoteDisk"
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
    fn a_name_built_at_run_time_handed_to_a_native_callable_parameter_may_be_clone() {
        assert!(
            reaches_relabelled(Some("RuntimeErrorHandler")),
            "set_error_handler() takes a callable, which $handler may name as clone()"
        );
    }

    #[test]
    fn a_name_built_at_run_time_last_in_a_native_function_whose_stub_leaves_its_callable_untyped_may_be_clone()
     {
        let functions = untyped_variadic_functions();
        assert!(
            functions
                .iter()
                .any(|function| return function == "array_udiff"),
            "the pinned stubs leave array_udiff()'s callable untyped, found only {functions:?}"
        );
        for function in functions {
            let class = format!("Trailing{}", function.replace('_', ""));
            let source = format!(
                "<?php\n\nnamespace App\\Disablers;\n\nfinal class {class}\n{{\n    public function run(string $name): void\n    {{\n        {function}([], [], $name);\n    }}\n}}\n"
            );
            assert!(
                reaches_relabelled_with(&class, &source),
                "{function}() calls the callable passed last, which $name may name as clone()"
            );
        }
    }

    #[test]
    fn every_uopz_call_may_write_the_property() {
        let functions = uopz_functions();
        assert!(
            functions
                .iter()
                .any(|function| return function == "uopz_set_property"),
            "the pinned stubs declare uopz_set_property(), found only {functions:?}"
        );
        for function in functions {
            let class = format!("Uopz{}", function.replace('_', ""));
            let source = format!(
                "<?php\n\nnamespace App\\Disablers;\n\nfinal class {class}\n{{\n    public function run(mixed $value): void\n    {{\n        {function}(\\App\\Clones\\RelabelledWrite::class, 'disk', $value);\n    }}\n}}\n"
            );
            assert!(
                reaches_relabelled_with(&class, &source),
                "{function}() may rewrite any class, uopz_set_property() a readonly property directly"
            );
        }
    }

    #[test]
    fn a_uopz_call_through_an_alias_a_string_or_a_first_class_callable_may_write_the_property() {
        for (class, call) in [
            (
                "UopzAliased",
                "use function uopz_set_property as overwrite;\n\nfinal class UopzAliased\n{\n    public function run(mixed $value): void\n    {\n        overwrite(\\App\\Clones\\RelabelledWrite::class, 'disk', $value);\n    }\n}\n",
            ),
            (
                "UopzString",
                "final class UopzString\n{\n    public function run(mixed $value): void\n    {\n        call_user_func('uopz_set_property', \\App\\Clones\\RelabelledWrite::class, 'disk', $value);\n    }\n}\n",
            ),
            (
                "UopzCallable",
                "final class UopzCallable\n{\n    public function run(mixed $value): void\n    {\n        $overwrite = uopz_set_property(...);\n        $overwrite(\\App\\Clones\\RelabelledWrite::class, 'disk', $value);\n    }\n}\n",
            ),
        ] {
            let source = format!("<?php\n\nnamespace App\\Disablers;\n\n{call}");
            assert!(
                reaches_relabelled_with(class, &source),
                "{class}: uopz_set_property() may write the disk however its name is written"
            );
        }
    }

    #[test]
    fn a_name_built_at_run_time_handed_to_a_vendor_function_callable_parameter_may_be_clone() {
        assert!(
            reaches_relabelled_over_vendor("RuntimeVendorFunction"),
            "Acme\\Kit\\retry() calls its callable, which 'clo' . $suffix may name as clone()"
        );
    }

    #[test]
    fn spelled_callables_and_other_parameters_of_native_functions_leave_the_property_exact() {
        assert!(
            !reaches_relabelled(Some("SpelledHandlers")),
            "a first-class callable, a closure, a literal name and null name nothing that may write the \
             disk, and usort() takes its array as an array, not as a callable"
        );
    }

    #[test]
    fn a_name_built_at_run_time_handed_to_a_project_function_calls_only_code_opcov_reads() {
        assert!(
            !reaches_relabelled(Some("OwnCallableFunction")),
            "remember() is a project function, so whatever it does with the callable is code opcov reads"
        );
    }

    #[test]
    fn a_literal_braced_method_name_on_a_project_class_calls_only_code_opcov_reads() {
        assert!(
            !reaches_relabelled(Some("LiteralMemberOnProject")),
            "$disk->{{'setValue'}}() is $disk->setValue(), and RemoteDisk and its hierarchy are project classes"
        );
    }

    #[test]
    fn a_literal_braced_method_name_on_a_vendor_class_may_be_a_rewriter() {
        assert!(
            reaches_relabelled(Some("LiteralMemberOnVendor")),
            "$copy->{{'setValue'}}() is $copy->setValue(), and DeepCopy is vendor code opcov does not read"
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
