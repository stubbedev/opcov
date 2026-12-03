#[cfg(test)]
mod requests {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    const MODERN: &str = "app/Http/Controllers/Modern/";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/requests");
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
            within: vec!["app".to_owned()],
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

    #[test]
    fn a_form_request_runs_its_hooks_wherever_the_container_resolves_it() {
        let found = uses(&[
            "method App\\Http\\Requests\\StoreUser::authorize",
            "method App\\Http\\Requests\\StoreUser::rules",
            "method App\\Http\\Requests\\StoreUser::prepareForValidation",
            "method App\\Http\\Requests\\StoreUser::messages",
            "method App\\Http\\Requests\\StoreUser::withValidator",
            "method App\\Http\\Requests\\BaseRequest::authorize",
            "method App\\Validation\\Checked::validateResolved",
        ])
        .into_iter()
        .filter(|found| return !found.starts_with(MODERN))
        .collect::<Vec<String>>();
        let hooks = |path: &str, resolution: &str| {
            return ["authorize", "messages", "prepareForValidation", "rules"].map(|hook| {
                return format!(
                    "{path} method App\\Http\\Requests\\StoreUser::{hook} {resolution}"
                );
            });
        };
        let mut expected: Vec<String> = Vec::new();
        expected.push(
            "app/Console/Sync.php:10 method App\\Http\\Requests\\BaseRequest::authorize Typed"
                .to_owned(),
        );
        expected.extend(hooks("app/Http/Controllers/UserController.php:12", "Typed"));
        expected.push(
            "app/Http/Controllers/UserController.php:12 method App\\Validation\\Checked::validateResolved Typed"
                .to_owned(),
        );
        expected.extend([
            "app/Http/Controllers/UserController.php:17 method App\\Http\\Requests\\BaseRequest::authorize Typed".to_owned(),
            "app/Http/Controllers/UserController.php:27 method App\\Http\\Requests\\BaseRequest::authorize Typed".to_owned(),
        ]);
        expected.extend(hooks("app/Jobs/Process.php:12", "Typed"));
        expected.extend(hooks("app/Routing/Routes.php:14", "Typed"));
        expected.extend(hooks("app/Routing/Routes.php:18", "Typed"));
        expected.extend(hooks("app/Routing/Routes.php:24", "ByName"));
        expected.extend(hooks("app/Routing/Routes.php:26", "Typed"));
        expected.push(
            "app/Routing/Routes.php:27 method App\\Http\\Requests\\BaseRequest::authorize Typed"
                .to_owned(),
        );
        expected.extend(hooks("app/Routing/Routes.php:28", "Typed"));
        expected.extend(hooks("app/Services/Plain.php:10", "ByName"));
        assert_eq!(
            found, expected,
            "a parameter of a routed controller action or its controller's constructor, a command or job handle, route closure or Container::call closure, and app(), resolve() and make() resolve the request; an inherited hook is reached through a subclass; a private hook, a private method, a closure handed to a declared non-container callee and a non-hook method are not; a closure kept for later and a public method of an unproven class resolve it by name"
        );
    }

    #[test]
    fn a_rule_object_in_a_rules_array_runs_its_validation_hooks() {
        let found = uses(&[
            "method App\\Rules\\Uppercase::validate",
            "method App\\Rules\\Uppercase::setData",
            "method App\\Rules\\Uppercase::helper",
            "method App\\Rules\\Legacy::passes",
            "method App\\Rules\\Legacy::message",
        ]);
        assert_eq!(
            found,
            [
                "app/Http/Requests/StoreUser.php:18 method App\\Rules\\Legacy::message Typed",
                "app/Http/Requests/StoreUser.php:18 method App\\Rules\\Legacy::passes Typed",
                "app/Http/Requests/StoreUser.php:18 method App\\Rules\\Uppercase::setData Typed",
                "app/Http/Requests/StoreUser.php:18 method App\\Rules\\Uppercase::validate Typed",
            ],
            "constructing a ValidationRule, DataAwareRule or Rule reaches the methods the validator calls, and no other method"
        );
    }

    #[test]
    fn throwing_or_reporting_an_exception_reaches_its_hooks_and_the_application_handler() {
        let found = uses(&[
            "method App\\Exceptions\\Failed::report",
            "method App\\Exceptions\\Failed::context",
            "method App\\Exceptions\\Failed::render",
            "method App\\Exceptions\\Handler::report",
            "method App\\Exceptions\\Handler::render",
            "method App\\Exceptions\\Handler::register",
        ]);
        let thrown = |line: u32, resolution: &str| {
            return ["context", "render", "report"].map(|hook| {
                return format!(
                    "app/Uses/Errors.php:{line} method App\\Exceptions\\Failed::{hook} {resolution}"
                );
            });
        };
        let handled = |line: u32| {
            return ["render", "report"].map(|hook| {
                return format!(
                    "app/Uses/Errors.php:{line} method App\\Exceptions\\Handler::{hook} Typed"
                );
            });
        };
        let mut expected: Vec<String> = ["render", "report"]
            .map(|hook| return format!("{TABLES}20 method App\\Exceptions\\Handler::{hook} Typed"))
            .to_vec();
        expected.extend(thrown(12, "Typed"));
        expected.extend(handled(12));
        expected.extend(thrown(17, "Typed"));
        expected.extend(handled(17));
        expected.extend([
            "app/Uses/Errors.php:18 method App\\Exceptions\\Failed::context Typed".to_owned(),
            "app/Uses/Errors.php:18 method App\\Exceptions\\Failed::report Typed".to_owned(),
            "app/Uses/Errors.php:18 method App\\Exceptions\\Handler::report Typed".to_owned(),
        ]);
        expected.extend(handled(19));
        expected.extend(handled(20));
        expected.extend(thrown(25, "Unresolved(Receiver)"));
        expected.extend(handled(25));
        expected.extend(handled(30));
        assert_eq!(
            found, expected,
            "throw and throw_if reach the exception's report, context and render and the handler's; report() reaches only the reporting hooks; abort and any other throw reach the handler; an exception of unknown type reaches the exception's hooks unresolved; the handler's register is not reached"
        );
    }

    #[test]
    fn a_responsable_returned_from_a_route_or_passed_to_abort_builds_the_response() {
        let found = uses(&["method App\\Http\\Responses\\Download::toResponse"]);
        assert_eq!(
            found,
            [
                "app/Http/Controllers/UserController.php:19 method App\\Http\\Responses\\Download::toResponse Typed",
                "app/Routing/Routes.php:15 method App\\Http\\Responses\\Download::toResponse Typed",
                "app/Routing/Routes.php:17 method App\\Http\\Responses\\Download::toResponse Typed",
                "app/Services/Plain.php:12 method App\\Http\\Responses\\Download::toResponse ByName",
                "app/Uses/Errors.php:20 method App\\Http\\Responses\\Download::toResponse Typed",
                "app/Uses/Errors.php:25 method App\\Http\\Responses\\Download::toResponse Unresolved(Receiver)",
            ],
            "a controller action and a route closure or arrow function return it, abort() renders it and an unknown throwable may be it; a public method of an unproven class returns it by name; a private method, a Container::call closure and a closure handed to a collection do not"
        );
    }

    #[test]
    fn constructing_a_resource_without_returning_it_reaches_nothing() {
        let found = uses(&[
            "method App\\Http\\Resources\\UserResource::toArray",
            "method App\\Http\\Resources\\UserResource::with",
            "method App\\Http\\Resources\\ProfileResource::toArray",
            "method App\\Http\\Resources\\TagResource::toArray",
        ])
        .into_iter()
        .filter(|found| return found.starts_with("app/Uses/Resources.php:"))
        .collect::<Vec<String>>();
        assert_eq!(
            found,
            Vec::<String>::new(),
            "constructing, making, collecting or transforming a resource without returning it reaches none of its render hooks or its collected items' hooks"
        );
    }

    #[test]
    fn returning_a_resource_reaches_the_hooks_that_render_it_and_its_collected_items() {
        let found = uses(&[
            "method App\\Http\\Resources\\UserResource::toArray",
            "method App\\Http\\Resources\\UserResource::with",
            "method App\\Http\\Resources\\ProfileResource::toArray",
            "method App\\Http\\Resources\\TagResource::toArray",
        ])
        .into_iter()
        .filter(|found| return !found.starts_with(TABLES))
        .collect::<Vec<String>>();
        let table = |line: u32, hooks: &[&str]| -> Vec<String> {
            return hooks
                .iter()
                .map(|hook| {
                    return format!(
                        "app/Http/Controllers/Tables/TableController.php:{line} method App\\Http\\Resources\\UserResource::{hook} Typed"
                    );
                })
                .collect();
        };
        let mut expected: Vec<String> = table(17, &["toArray"]);
        expected.extend(table(32, &["toArray"]));
        expected.extend(table(37, &["toArray", "with"]));
        expected.extend(table(42, &["toArray"]));
        expected.extend(table(47, &["toArray"]));
        expected.extend(table(52, &["toArray", "with"]));
        expected.extend(table(60, &["toArray"]));
        expected.push(profile_to_array(68));
        expected.extend(table(73, &["toArray"]));
        expected.push(profile_to_array(91));
        expected.push(profile_to_array(100));
        expected.push(profile_to_array(105));
        assert_eq!(
            found, expected,
            "a resource returned from a route action, made or transformed with toResource, reaches its hooks; a collection returned from a route action, built or transformed with toResourceCollection, or serialised by the response it returns reaches its collected items' hooks; the same calls in a method that returns nothing reach nothing"
        );
    }

    const TABLE_CONTROLLER: &str = "app/Http/Controllers/Tables/TableController.php:";

    fn at_line(found: &str, prefix: &str) -> Option<u32> {
        return found
            .strip_prefix(prefix)
            .and_then(|rest| return rest.split_once(' '))
            .and_then(|(line, _)| return line.parse::<u32>().ok());
    }

    fn profile_to_array(line: u32) -> String {
        return format!(
            "{TABLE_CONTROLLER}{line} method App\\Http\\Resources\\ProfileResource::toArray Typed"
        );
    }

    fn profile_constructor(line: u32) -> String {
        return format!(
            "{TABLE_CONTROLLER}{line} method App\\Http\\Resources\\ProfileResource::__construct Typed"
        );
    }

    fn table_controller_at(targets: &[&str], lines: &[u32]) -> Vec<String> {
        return uses(targets)
            .into_iter()
            .filter(|found| {
                return at_line(found, TABLE_CONTROLLER)
                    .is_some_and(|line| return lines.contains(&line));
            })
            .collect();
    }

    fn table_controller_uses(lines: &[u32]) -> Vec<String> {
        return table_controller_at(
            &[
                "method App\\Http\\Resources\\UserResource::toArray",
                "method App\\Http\\Resources\\UserResource::with",
                "method App\\Http\\Resources\\ProfileResource::toArray",
            ],
            lines,
        );
    }

    fn table_controller_constructors(lines: &[u32]) -> Vec<String> {
        return table_controller_at(
            &["method App\\Http\\Resources\\ProfileResource::__construct"],
            lines,
        );
    }

    #[test]
    fn a_call_the_closure_or_arrow_does_not_return_is_not_a_response() {
        assert_eq!(
            table_controller_uses(&[89, 100]),
            [profile_to_array(100)],
            "a resource made inside a closure a returned call carries is not the closure's return, and a resource made in the argument of an arrow function's returned call is not the arrow's response"
        );
    }

    #[test]
    fn a_closures_return_and_an_arrows_expression_are_responses() {
        assert_eq!(
            table_controller_uses(&[91, 100]),
            [profile_to_array(91), profile_to_array(100)],
            "the value a closure returns and the outermost call an arrow function returns are responses"
        );
    }

    #[test]
    fn returning_a_model_transformed_to_its_resource_reaches_the_guessed_resource_hooks() {
        assert_eq!(
            table_controller_uses(&[52]),
            [
                "app/Http/Controllers/Tables/TableController.php:52 method App\\Http\\Resources\\UserResource::toArray Typed",
                "app/Http/Controllers/Tables/TableController.php:52 method App\\Http\\Resources\\UserResource::with Typed",
            ],
            "a route action returning $user->toResource() renders the guessed resource, like returning UserResource::make($user)"
        );
    }

    #[test]
    fn returning_models_transformed_to_their_resource_collection_reaches_the_collected_items_hooks()
    {
        assert_eq!(
            table_controller_uses(&[60, 68, 73]),
            [
                "app/Http/Controllers/Tables/TableController.php:60 method App\\Http\\Resources\\UserResource::toArray Typed",
                "app/Http/Controllers/Tables/TableController.php:68 method App\\Http\\Resources\\ProfileResource::toArray Typed",
                "app/Http/Controllers/Tables/TableController.php:73 method App\\Http\\Resources\\UserResource::toArray Typed",
            ],
            "a route action returning toResourceCollection() renders the guessed collection's items, the #[UseResource] resource's items or the named resource's items, and none of the item resource's own response hooks"
        );
    }

    #[test]
    fn a_guessed_resource_collection_reaches_the_constructor_of_its_items() {
        assert_eq!(
            table_controller_constructors(&[68, 105]),
            [profile_constructor(68), profile_constructor(105)],
            "a returned toResourceCollection() whose resource is guessed constructs that resource for every item, like ProfileResource::collection()"
        );
    }

    #[test]
    fn a_guessed_resource_collection_reaches_the_item_hooks_an_explicit_collection_does() {
        let hooks = |line: u32| -> Vec<String> {
            return table_controller_at(
                &[
                    "method App\\Http\\Resources\\ProfileResource::__construct",
                    "method App\\Http\\Resources\\ProfileResource::toArray",
                ],
                &[line],
            )
            .into_iter()
            .filter_map(|found| {
                let (_, hook) = found.split_once(' ')?;
                return Some(hook.to_owned());
            })
            .collect();
        };
        assert_eq!(
            hooks(68),
            hooks(105),
            "a returned toResourceCollection() whose resource is guessed reaches the same item hooks as ProfileResource::collection()"
        );
    }

    #[test]
    fn transforming_a_model_to_its_resource_without_returning_it_reaches_nothing() {
        assert_eq!(
            table_controller_uses(&[78, 80]),
            Vec::<String>::new(),
            "a route action that calls $user->toResource() but returns something else renders no resource"
        );
    }

    #[test]
    fn a_resource_collecting_through_its_parent_collects_only_itself() {
        let found = uses(&[
            "method App\\Http\\Resources\\DownloadResource::toArray",
            "method App\\Http\\Resources\\TagResource::toArray",
        ])
        .into_iter()
        .filter(|found| return found.starts_with("app/Http/Resources/"))
        .collect::<Vec<_>>();
        assert_eq!(
            found,
            [
                "app/Http/Resources/DownloadResource.php:11 method App\\Http\\Resources\\DownloadResource::toArray Typed"
            ],
            "parent::collection() in a resource's own collection() collects that resource, not every JsonResource"
        );
    }

    const TABLES: &str = "app/Providers/TableResponseProvider.php:";

    fn table_uses(lines: std::ops::RangeInclusive<u32>) -> Vec<String> {
        return uses(&[
            "method App\\Http\\Resources\\TagResource::toArray",
            "method Illuminate\\Http\\Resources\\Json\\ResourceCollection::toArray",
            "method Illuminate\\Pagination\\LengthAwarePaginator::toArray",
        ])
        .into_iter()
        .filter(|found| {
            return at_line(found, TABLES).is_some_and(|line| return lines.contains(&line));
        })
        .collect();
    }

    #[test]
    fn an_untyped_macro_parameter_is_only_what_the_macro_calls_pass() {
        assert_eq!(
            table_uses(15..=24),
            [
                "app/Providers/TableResponseProvider.php:17 method App\\Http\\Resources\\TagResource::toArray Unresolved(Receiver)",
                "app/Providers/TableResponseProvider.php:17 method Illuminate\\Http\\Resources\\Json\\ResourceCollection::toArray Unresolved(Receiver)",
                "app/Providers/TableResponseProvider.php:17 method Illuminate\\Pagination\\LengthAwarePaginator::toArray Unresolved(Receiver)",
                "app/Providers/TableResponseProvider.php:18 method Illuminate\\Http\\Resources\\Json\\ResourceCollection::toArray Typed",
            ],
            "every tableFrontend call passes a resource collection, so the JsonResource arm reaches only ResourceCollection::toArray and the paginator arm nothing; ->resource stays untyped"
        );
    }

    #[test]
    fn a_macro_parameter_an_untyped_value_is_passed_to_keeps_its_narrowed_type() {
        assert_eq!(
            table_uses(26..=30),
            [
                "app/Providers/TableResponseProvider.php:27 method App\\Http\\Resources\\TagResource::toArray Typed",
                "app/Providers/TableResponseProvider.php:27 method Illuminate\\Http\\Resources\\Json\\ResourceCollection::toArray Typed",
            ],
            "a tableLoose call passes an untyped value, so the JsonResource narrowing still reaches every resource"
        );
    }

    #[test]
    fn a_reassigned_macro_parameter_keeps_its_narrowed_type() {
        assert_eq!(
            table_uses(32..=37),
            [
                "app/Providers/TableResponseProvider.php:34 method App\\Http\\Resources\\TagResource::toArray Typed",
                "app/Providers/TableResponseProvider.php:34 method Illuminate\\Http\\Resources\\Json\\ResourceCollection::toArray Typed",
            ],
            "tableUnwrapped reassigns $data, so what its callers pass no longer limits it"
        );
    }

    #[test]
    fn a_method_the_route_scripts_register_is_a_route_action_without_a_controller_parent() {
        let found: Vec<String> = uses(&["method App\\Http\\Requests\\StoreUser::rules"])
            .into_iter()
            .filter(|found| return found.starts_with(MODERN))
            .collect();
        let line = |controller: &str, line: u32, resolution: &str| {
            return format!(
                "{MODERN}{controller}Controller.php:{line} method App\\Http\\Requests\\StoreUser::rules {resolution}"
            );
        };
        let mut expected = Vec::new();
        for controller in [
            "Article", "Grouped", "Invoked", "Photo", "Profile", "String", "Tagged",
        ] {
            expected.push(line(controller, 9, "Typed"));
            expected.push(line(controller, 13, "ByName"));
        }
        assert_eq!(
            found, expected,
            "an array action, an invokable class, a Class@method string, a string method in a controller group, resource, apiSingleton and apiResources method sets with only and except make a method a route action; a method none of them registers stays by name"
        );
    }

    #[test]
    fn a_rule_string_reaches_the_validator_extension_registered_for_it() {
        let found = uses(&[
            "method App\\Validation\\NameRule::check",
            "method App\\Validation\\NameRule::replace",
            "method App\\Validation\\NameRule::validate",
            "method App\\Validation\\FlagRule::present",
            "method App\\Validation\\DependentRule::validate",
        ]);
        assert_eq!(
            found,
            [
                "app/Http/Requests/StoreUser.php:18 method App\\Validation\\NameRule::check Typed",
                "app/Http/Requests/StoreUser.php:18 method App\\Validation\\NameRule::replace Typed",
                "app/Providers/ValidationProvider.php:14 method App\\Validation\\NameRule::check Typed",
                "app/Providers/ValidationProvider.php:15 method App\\Validation\\FlagRule::present Typed",
                "app/Services/Plain.php:22 method App\\Validation\\FlagRule::present ByName",
                "app/Uses/Validates.php:13 method App\\Validation\\NameRule::check Typed",
                "app/Uses/Validates.php:13 method App\\Validation\\NameRule::replace Typed",
                "app/Uses/Validates.php:14 method App\\Validation\\FlagRule::present Typed",
                "app/Uses/Validates.php:15 method App\\Validation\\DependentRule::validate Typed",
                "app/Uses/Validates.php:16 method App\\Validation\\NameRule::check Typed",
                "app/Uses/Validates.php:16 method App\\Validation\\NameRule::replace Typed",
            ],
            "a rule string in a form request's rules(), Request::validate, Validator::make, validator() or Factory::make reaches the extend, extendImplicit, extendDependent and replacer callables registered under its snake-cased name, a Class@method string, a callable pair or a class's validate/replace; rules() of another class reaches them by name; an array passed to any other method does not; the registrations name their callables"
        );
    }
}
