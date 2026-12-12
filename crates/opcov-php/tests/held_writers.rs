#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod held_writers {
    use std::fs;
    use std::path::Path;

    use opcov_php::{Index, Project, Request};

    use crate::fixture::fixture_copy;

    const GOOGLE_LOGIN: &str = "method App\\Logins\\GoogleLoginService::handleLogin";
    const ENTRA: &str = "app/Logins/EntraIDController.php";
    const BASE: &str = "app/Logins/ProviderController.php";
    const REACHED: &str = "app/Logins/EntraIDController.php:14 method App\\Logins\\GoogleLoginService::handleLogin Dispatched";

    fn amend(root: &Path, path: &str, from: &str, to: &str) {
        let file = root.join(path);
        let source = fs::read_to_string(&file).unwrap();
        assert!(source.contains(from), "{path} holds {from:?}");
        fs::write(&file, source.replacen(from, to, 1)).unwrap();
    }

    #[derive(Clone, Copy)]
    enum Declared {
        Protected,
        ProtectedReadonly,
        Public,
        Private,
    }

    fn reaches_google(
        name: &str,
        methods: &str,
        files: &[(&str, &str)],
        declared: Declared,
    ) -> bool {
        let root = fixture_copy("unknown_receivers", &format!("held-writers-{name}"));
        amend(
            &root,
            ENTRA,
            "        $this->loginService->handleLogin();\n    }\n",
            &format!("        $this->loginService->handleLogin();\n    }}\n{methods}"),
        );
        match declared {
            Declared::Protected => {}
            Declared::ProtectedReadonly => amend(
                &root,
                BASE,
                "protected LoginService",
                "protected readonly LoginService",
            ),
            Declared::Public => amend(&root, BASE, "protected LoginService", "public LoginService"),
            Declared::Private => {
                amend(
                    &root,
                    BASE,
                    "    protected LoginService $loginService;\n",
                    "",
                );
                amend(
                    &root,
                    ENTRA,
                    "{\n    public function __construct",
                    "{\n    private LoginService $loginService; public function __construct",
                );
            }
        }
        for (path, source) in files {
            fs::write(root.join(path), source).unwrap();
        }
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request: Request = serde_json::from_str(&format!(
            r#"{{"targets": ["{}"], "within": ["{ENTRA}"]}}"#,
            GOOGLE_LOGIN.replace('\\', "\\\\")
        ))
        .unwrap();
        let found: Vec<String> = index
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
        return found == [REACHED];
    }

    fn outside(name: &str, body: &str) -> (String, String) {
        return (
            format!("app/Logins/{name}.php"),
            format!(
                "<?php\n\nnamespace App\\Logins;\n\nfinal class {name}\n{{\n    public function run(EntraIDController $controller): void\n    {{\n{body}    }}\n}}\n"
            ),
        );
    }

    fn reached_from_outside(name: &str, body: &str) -> bool {
        let (path, source) = outside(name, body);
        return reaches_google(name, "", &[(&path, &source)], Declared::Protected);
    }

    #[test]
    fn nothing_writing_the_property_keeps_it_narrowed() {
        assert!(!reaches_google("none", "", &[], Declared::Protected));
    }

    #[test]
    fn a_by_reference_foreach_over_this_writes_the_property() {
        assert!(reaches_google(
            "foreach-this",
            "\n    public function swap(GoogleLoginService $google): void\n    {\n        foreach ($this as &$service) {\n            $service = $google;\n        }\n    }\n",
            &[],
            Declared::Protected,
        ));
    }

    #[test]
    fn a_by_reference_foreach_over_this_cannot_write_a_readonly_property() {
        assert!(!reaches_google(
            "foreach-this-readonly",
            "\n    public function swap(GoogleLoginService $google): void\n    {\n        foreach ($this as &$service) {\n            $service = $google;\n        }\n    }\n",
            &[],
            Declared::ProtectedReadonly,
        ));
    }

    #[test]
    fn array_walk_over_this_writes_the_property() {
        assert!(reaches_google(
            "array-walk-this",
            "\n    public function swap(GoogleLoginService $google): void\n    {\n        array_walk($this, function (&$service) use ($google): void {\n            $service = $google;\n        });\n    }\n",
            &[],
            Declared::Protected,
        ));
    }

    #[test]
    fn an_array_object_over_this_writes_the_property() {
        assert!(reaches_google(
            "array-object-this",
            "\n    public function swap(GoogleLoginService $google): void\n    {\n        $properties = new \\ArrayObject($this);\n        $properties['loginService'] = $google;\n    }\n",
            &[],
            Declared::Protected,
        ));
    }

    #[test]
    fn an_array_iterator_over_this_writes_the_property() {
        assert!(reaches_google(
            "array-iterator-this",
            "\n    public function swap(GoogleLoginService $google): void\n    {\n        (new \\ArrayIterator($this))->offsetSet('loginService', $google);\n    }\n",
            &[],
            Declared::Protected,
        ));
    }

    #[test]
    fn array_walk_over_a_holder_from_outside_writes_the_property() {
        assert!(reached_from_outside(
            "Walker",
            "        array_walk($controller, function (&$service): void {\n            $service = new GoogleLoginService();\n        });\n",
        ));
    }

    #[test]
    fn exchanging_an_array_object_for_a_holder_writes_the_property() {
        assert!(reached_from_outside(
            "Exchanged",
            "        $properties = new \\ArrayObject([]);\n        $properties->exchangeArray($controller);\n        $properties['loginService'] = new GoogleLoginService();\n",
        ));
    }

    #[test]
    fn array_walk_named_as_a_string_may_write_the_property() {
        assert!(reached_from_outside(
            "Named",
            "        call_user_func_array('array_walk', [$controller, function (&$service): void {\n            $service = new GoogleLoginService();\n        }]);\n",
        ));
    }

    #[test]
    fn an_array_object_subclass_over_this_writes_the_property() {
        assert!(reaches_google(
            "array-object-subclass-this",
            "\n    public function swap(GoogleLoginService $google): void\n    {\n        $properties = new Bag($this);\n        $properties['loginService'] = $google;\n    }\n",
            &[(
                "app/Logins/Bag.php",
                "<?php\n\nnamespace App\\Logins;\n\nfinal class Bag extends \\ArrayObject\n{\n}\n",
            )],
            Declared::Protected,
        ));
    }

    fn rebound(name: &str, closure: &str) -> bool {
        return reaches_google(
            name,
            "",
            &[
                (
                    "app/Logins/Bag.php",
                    "<?php\n\nnamespace App\\Logins;\n\nfinal class Bag extends \\ArrayObject\n{\n}\n",
                ),
                (
                    "app/Logins/Maker.php",
                    &format!(
                        "<?php\n\nnamespace App\\Logins;\n\nfinal class Maker\n{{\n    public function make(EntraIDController $controller): \\Closure\n    {{\n        return \\Closure::bind({closure}, null, Bag::class);\n    }}\n}}\n"
                    ),
                ),
            ],
            Declared::Protected,
        );
    }

    #[test]
    fn a_late_static_construction_in_a_closure_bound_into_a_storage_writes_the_property() {
        assert!(rebound(
            "rebound-closure",
            "static function () use ($controller): \\ArrayObject {\n            return new static($controller);\n        }",
        ));
    }

    #[test]
    fn a_self_construction_in_an_arrow_function_bound_into_a_storage_writes_the_property() {
        assert!(rebound(
            "rebound-arrow",
            "static fn (): \\ArrayObject => new self($controller)",
        ));
    }

    #[test]
    fn a_construction_of_a_class_that_is_no_storage_in_a_bound_closure_leaves_the_property_narrowed()
     {
        assert!(!rebound(
            "rebound-unrelated",
            "static fn (): GoogleLoginService => new GoogleLoginService($controller)",
        ));
    }

    #[test]
    fn a_spread_late_static_construction_in_an_unrelated_trait_leaves_the_property_narrowed() {
        assert!(!reaches_google(
            "spread-static-trait",
            "",
            &[
                (
                    "app/Logins/Makes.php",
                    "<?php\n\nnamespace App\\Logins;\n\ntrait Makes\n{\n    public static function make(...$arguments): static\n    {\n        return new static(...$arguments);\n    }\n}\n",
                ),
                (
                    "app/Logins/Job.php",
                    "<?php\n\nnamespace App\\Logins;\n\nfinal class Job\n{\n    use Makes;\n}\n",
                ),
            ],
            Declared::Protected,
        ));
    }

    #[test]
    fn array_walk_over_an_unknown_value_may_write_the_property() {
        let (path, source) = (
            "app/Logins/Blind.php",
            "<?php\n\nnamespace App\\Logins;\n\nfinal class Blind\n{\n    public function run($anything): void\n    {\n        array_walk($anything, function (&$service): void {\n            $service = new GoogleLoginService();\n        });\n    }\n}\n",
        );
        assert!(reaches_google(
            "blind",
            "",
            &[(path, source)],
            Declared::Protected
        ));
    }

    #[test]
    fn array_walk_over_an_array_leaves_the_property_narrowed() {
        assert!(!reached_from_outside(
            "Lister",
            "        $names = ['a', 'b'];\n        array_walk($names, function (&$name): void {\n            $name = strtoupper($name);\n        });\n        foreach ($names as &$name) {\n            $name = trim($name);\n        }\n",
        ));
    }

    #[test]
    fn a_by_reference_return_of_the_property_lets_a_caller_write_it() {
        let (path, source) = outside(
            "Rebinder",
            "        $service = &$controller->service();\n        $service = new GoogleLoginService();\n",
        );
        assert!(reaches_google(
            "by-reference-return",
            "\n    public function &service(): LoginService\n    {\n        return $this->loginService;\n    }\n",
            &[(&path, &source)],
            Declared::Protected,
        ));
    }

    #[test]
    fn a_reflection_write_on_an_existing_holder_writes_the_property() {
        assert!(reached_from_outside(
            "Reflected",
            "        (new \\ReflectionProperty(ProviderController::class, 'loginService'))->setValue($controller, new GoogleLoginService());\n",
        ));
    }

    #[test]
    fn a_bound_closure_writes_the_property() {
        assert!(reached_from_outside(
            "Bound",
            "        \\Closure::bind(function (): void {\n            $this->loginService = new GoogleLoginService();\n        }, $controller, ProviderController::class)();\n",
        ));
    }

    #[test]
    fn a_vendor_hydrator_on_an_existing_holder_writes_the_property() {
        assert!(reached_from_outside(
            "Hydrated",
            "        \\Symfony\\Component\\VarExporter\\Hydrator::hydrate($controller, ['loginService' => new GoogleLoginService()]);\n",
        ));
    }

    fn reached_through_dynamic(name: &str, body: &str) -> bool {
        let source = format!(
            "<?php\n\nnamespace App\\Logins;\n\nfinal class {name}\n{{\n    public function run(EntraIDController $controller, string $class, array $arguments): void\n    {{\n{body}    }}\n}}\n"
        );
        return reaches_google(
            name,
            "",
            &[(&format!("app/Logins/{name}.php"), &source)],
            Declared::Protected,
        );
    }

    #[test]
    fn a_spread_construction_of_an_unknown_class_written_through_writes_the_property() {
        assert!(reached_through_dynamic(
            "SpreadWritten",
            "        $storage = new $class(...$arguments);\n        $storage['loginService'] = new GoogleLoginService();\n",
        ));
    }

    #[test]
    fn a_spread_construction_of_an_unknown_class_written_at_another_key_leaves_the_property_narrowed()
     {
        assert!(!reached_through_dynamic(
            "SpreadElsewhere",
            "        $storage = new $class(...$arguments);\n        $storage['other'] = new GoogleLoginService();\n",
        ));
    }

    #[test]
    fn an_offset_set_through_an_unknown_value_writes_the_property_of_a_spread_construction() {
        assert!(reached_through_dynamic(
            "SpreadOffsetSet",
            "        $storage = new $class(...$arguments);\n        $storage->offsetSet('loginService', new GoogleLoginService());\n",
        ));
    }

    #[test]
    fn a_reflected_array_object_over_a_holder_writes_the_property() {
        assert!(reached_through_dynamic(
            "ReflectedInstance",
            "        $storage = (new \\ReflectionClass(\\ArrayObject::class))->newInstance($controller);\n        $storage['loginService'] = new GoogleLoginService();\n",
        ));
    }

    #[test]
    fn a_reflected_array_object_built_from_an_argument_array_writes_the_property() {
        assert!(reached_through_dynamic(
            "ReflectedArguments",
            "        $storage = (new \\ReflectionClass(\\ArrayObject::class))->newInstanceArgs([$controller]);\n        $storage['loginService'] = new GoogleLoginService();\n",
        ));
    }

    #[test]
    fn a_reflected_unknown_class_built_from_untyped_arguments_and_written_through_writes_the_property()
     {
        assert!(reached_through_dynamic(
            "ReflectedUnknown",
            "        $storage = (new \\ReflectionClass($class))->newInstanceArgs($arguments);\n        $storage['loginService'] = new GoogleLoginService();\n",
        ));
    }

    #[test]
    fn a_reflected_class_that_is_no_storage_leaves_the_property_narrowed() {
        assert!(!reached_through_dynamic(
            "ReflectedPlain",
            "        $built = (new \\ReflectionClass(GoogleLoginService::class))->newInstanceArgs([$controller]);\n        $built['loginService'] = new GoogleLoginService();\n",
        ));
    }

    const BARE_STORAGE: &str = "        $storage = new \\ArrayObject();\n";
    fn reconstructed(name: &str, constructing: &str) -> bool {
        return reached_through_dynamic(name, &format!("{BARE_STORAGE}{constructing}"));
    }

    #[test]
    fn a_storage_constructor_invoked_through_reflection_over_a_holder_writes_the_property() {
        assert!(reconstructed(
            "ReflectedConstructor",
            "        (new \\ReflectionMethod(\\ArrayObject::class, '__construct'))->invoke($storage, $controller);\n",
        ));
    }

    #[test]
    fn a_reflected_constructor_invoked_with_an_argument_array_over_a_holder_writes_the_property() {
        assert!(reconstructed(
            "ReflectedConstructorArguments",
            "        (new \\ReflectionClass(\\ArrayObject::class))->getConstructor()?->invokeArgs($storage, [$controller]);\n",
        ));
    }

    #[test]
    fn a_reflected_constructor_taken_as_a_closure_over_a_holder_writes_the_property() {
        assert!(reconstructed(
            "ReflectedConstructorClosure",
            "        $construct = (new \\ReflectionClass(\\ArrayObject::class))->getConstructor()?->getClosure($storage);\n        $construct->__invoke($controller);\n",
        ));
    }

    #[test]
    fn a_storage_constructor_called_as_a_callable_over_a_holder_writes_the_property() {
        assert!(reconstructed(
            "CalledConstructor",
            "        call_user_func([$storage, '__construct'], $controller);\n",
        ));
    }

    #[test]
    fn a_storage_constructor_called_through_an_array_callable_over_a_holder_writes_the_property() {
        assert!(reconstructed(
            "ArrayCalledConstructor",
            "        [$storage, '__construct']($controller);\n",
        ));
    }

    #[test]
    fn an_invoke_on_an_object_that_is_no_reflection_leaves_the_property_narrowed() {
        assert!(!reaches_google(
            "plain-invoke",
            "",
            &[
                (
                    "app/Logins/Invoker.php",
                    "<?php\n\nnamespace App\\Logins;\n\nfinal class Invoker\n{\n    public function invoke(object $target, mixed ...$arguments): void\n    {\n    }\n\n    public function invokeArgs(object $target, array $arguments): void\n    {\n    }\n}\n",
                ),
                (
                    "app/Logins/Runner.php",
                    "<?php\n\nnamespace App\\Logins;\n\nfinal class Runner\n{\n    public function run(EntraIDController $controller, Invoker $invoker): void\n    {\n        $storage = new \\ArrayObject();\n        $invoker->invoke($storage, $controller);\n        $invoker->invokeArgs($storage, [$controller]);\n    }\n}\n",
                ),
            ],
            Declared::Protected,
        ));
    }

    #[test]
    fn a_reference_into_a_spread_construction_of_an_unknown_class_writes_the_property() {
        assert!(reached_through_dynamic(
            "SpreadReferenced",
            "        $storage = new $class(...$arguments);\n        $slot = &$storage['loginService'];\n        $slot = new GoogleLoginService();\n",
        ));
    }

    #[test]
    fn a_write_through_an_untyped_object_in_another_file_counts_for_a_spread_construction() {
        assert!(reaches_google(
            "spread-written-elsewhere",
            "",
            &[
                (
                    "app/Logins/Maker.php",
                    "<?php\n\nnamespace App\\Logins;\n\nfinal class Maker\n{\n    public function make(string $class, array $arguments): object\n    {\n        return new $class(...$arguments);\n    }\n}\n",
                ),
                (
                    "app/Logins/Writer.php",
                    "<?php\n\nnamespace App\\Logins;\n\nfinal class Writer\n{\n    public function write(object $storage): void\n    {\n        $storage['loginService'] = new GoogleLoginService();\n    }\n}\n",
                ),
            ],
            Declared::Protected,
        ));
    }

    #[test]
    fn a_mangled_key_into_a_spread_construction_of_an_unknown_class_writes_the_property() {
        assert!(reached_through_dynamic(
            "SpreadMangled",
            "        $storage = new $class(...$arguments);\n        $storage[\"\\0*\\0loginService\"] = new GoogleLoginService();\n",
        ));
    }

    const SWAPPED: &str = "        foreach ($controller as &$service) {\n            $service = new GoogleLoginService();\n        }\n";

    fn reached_by(name: &str, header: &str, body: &str, declared: Declared) -> bool {
        let source = format!(
            "<?php\n\nnamespace App\\Logins;\n\n{header}\n{{\n    public function run(EntraIDController $controller): void\n    {{\n{body}    }}\n}}\n"
        );
        return reaches_google(
            name,
            "",
            &[(&format!("app/Logins/{name}.php"), &source)],
            declared,
        );
    }

    #[test]
    fn a_by_reference_foreach_from_outside_the_hierarchy_cannot_reach_a_protected_property() {
        assert!(!reached_by(
            "OutsideProtected",
            "final class OutsideProtected",
            SWAPPED,
            Declared::Protected,
        ));
    }

    #[test]
    fn a_by_reference_foreach_from_outside_the_hierarchy_cannot_reach_a_private_property() {
        assert!(!reached_by(
            "OutsidePrivate",
            "final class OutsidePrivate",
            SWAPPED,
            Declared::Private,
        ));
    }

    #[test]
    fn a_by_reference_foreach_from_outside_the_hierarchy_writes_a_public_property() {
        assert!(reached_by(
            "OutsidePublic",
            "final class OutsidePublic",
            SWAPPED,
            Declared::Public,
        ));
    }

    #[test]
    fn a_by_reference_foreach_in_a_function_writes_only_a_public_property() {
        let source = format!(
            "<?php\n\nnamespace App\\Logins;\n\nfunction swap(EntraIDController $controller): void\n{{\n{SWAPPED}}}\n"
        );
        let files = [("app/Logins/swap.php", source.as_str())];
        assert!(!reaches_google(
            "function-protected",
            "",
            &files,
            Declared::Protected
        ));
        assert!(reaches_google(
            "function-public",
            "",
            &files,
            Declared::Public
        ));
    }

    #[test]
    fn a_by_reference_foreach_inside_the_class_writes_a_private_property() {
        assert!(reaches_google(
            "foreach-this-private",
            "\n    public function swap(GoogleLoginService $google): void\n    {\n        foreach ($this as &$service) {\n            $service = $google;\n        }\n    }\n",
            &[],
            Declared::Private,
        ));
    }

    #[test]
    fn a_by_reference_foreach_from_a_sibling_class_writes_a_protected_property() {
        assert!(reached_by(
            "SiblingController",
            "abstract class SiblingController extends ProviderController",
            SWAPPED,
            Declared::Protected,
        ));
    }

    #[test]
    fn a_by_reference_foreach_in_a_closure_may_write_a_private_property() {
        assert!(reached_by(
            "Rebound",
            "final class Rebound",
            "        \\Closure::bind(function () use ($controller): void {\n            foreach ($controller as &$service) {\n                $service = new GoogleLoginService();\n            }\n        }, null, EntraIDController::class)();\n",
            Declared::Private,
        ));
    }

    #[test]
    fn array_walk_from_outside_the_hierarchy_writes_a_private_property() {
        assert!(reached_by(
            "WalkerPrivate",
            "final class WalkerPrivate",
            "        array_walk($controller, function (&$service): void {\n            $service = new GoogleLoginService();\n        });\n",
            Declared::Private,
        ));
    }

    #[test]
    fn a_by_reference_foreach_in_top_level_code_may_write_a_private_property() {
        let source = format!(
            "<?php\n\nnamespace App\\Logins;\n\n$controller = new EntraIDController(new EntraIDLoginService());\n{SWAPPED}"
        );
        assert!(reaches_google(
            "top-level-private",
            "",
            &[("app/Logins/included.php", source.as_str())],
            Declared::Private,
        ));
    }
}
