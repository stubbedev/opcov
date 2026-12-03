#[cfg(test)]
mod unknown_receivers {
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Query, Request, Unknown, UnresolvedUse};

    const MODEL_UPDATE: &str = "method Illuminate\\Database\\Eloquent\\Model::update";
    const LEDGER_UPDATE: &str = "method App\\Services\\Ledger::update";
    const CONTROLLER_UPDATE: &str = "method App\\Http\\Controllers\\TaskController::update";
    const DTO_ACCOUNT: &str = "property App\\Data\\AccountData::account";
    const JOB_FILE: &str = "property App\\Jobs\\ImportFile::fileId";
    const OWNER_RELATION: &str = "method App\\Models\\Task::owner";
    const ACCOUNT_RELATION: &str = "method App\\Models\\Owner::account";
    const FOLDER_TO_ARRAY: &str = "method App\\Models\\SavedDownloadSourceFolder::toArray";
    const GUIDE_TO_ARRAY: &str = "method App\\Resources\\GuideResource::toArray";
    const ENTRA_LOGIN: &str = "method App\\Logins\\EntraIDLoginService::handleLogin";
    const GOOGLE_LOGIN: &str = "method App\\Logins\\GoogleLoginService::handleLogin";

    const UNRELATED: [&str; 4] = [LEDGER_UPDATE, CONTROLLER_UPDATE, DTO_ACCOUNT, JOB_FILE];

    const TASK_META: &str = "method App\\Uses\\TaskMeta::__construct";
    const BARE_META: &str = "method App\\Uses\\BareMeta::__construct";
    const DEEP_META: &str = "method App\\Uses\\DeepMeta::__construct";
    const RECEIPT_META: &str = "method App\\Receipts\\TaskMeta::__construct";

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root =
                Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/unknown_receivers");
            return Index::build(&Project::open(&root).unwrap()).unwrap();
        });
    }

    fn request(targets: &[&str], within: &[&str]) -> Request {
        return Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: within
                .iter()
                .map(|path| return (*path).to_owned())
                .collect(),
        };
    }

    fn uses(targets: &[&str], within: &[&str]) -> Vec<String> {
        return index()
            .uses(&request(targets, within))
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

    fn every_target() -> Vec<&'static str> {
        let mut targets = vec![MODEL_UPDATE, OWNER_RELATION, ACCOUNT_RELATION];
        targets.extend(UNRELATED);
        return targets;
    }

    #[test]
    fn collection_elements_keep_the_type_their_typed_source_gives_them() {
        assert_eq!(
            uses(&every_target(), &["app/Uses/Reorder.php"]),
            [
                format!("app/Uses/Reorder.php:13 {MODEL_UPDATE} Typed"),
                format!("app/Uses/Reorder.php:20 {MODEL_UPDATE} Typed"),
                format!("app/Uses/Reorder.php:28 {MODEL_UPDATE} Typed"),
            ],
            "Model::get(), a relation property and a relation query keep TValue through sortBy, values, filter and map, so update is the model's and no unrelated update matches"
        );
    }

    #[test]
    fn a_chunk_callback_parameter_hinted_with_a_bare_collection_takes_the_builder_rows() {
        assert_eq!(
            uses(&every_target(), &["app/Uses/Owners.php"]),
            [
                format!("app/Uses/Owners.php:15 {ACCOUNT_RELATION} Typed"),
                format!("app/Uses/Owners.php:15 {OWNER_RELATION} Typed"),
                format!("app/Uses/Owners.php:22 {MODEL_UPDATE} Typed"),
                format!("app/Uses/Owners.php:29 {MODEL_UPDATE} Typed"),
            ],
            "`function (Collection $tasks)` and `fn (Collection $tasks)` given to a relation's chunk take Collection<int, Task>, so `$task->owner?->account` reads typed relations and no DTO property"
        );
    }

    #[test]
    fn an_arrow_parameter_hint_wins_over_the_collection_element_type() {
        assert_eq!(
            uses(
                &[FOLDER_TO_ARRAY, GUIDE_TO_ARRAY],
                &["app/Uses/DownloadTemplates.php"]
            ),
            [
                format!("app/Uses/DownloadTemplates.php:17 {FOLDER_TO_ARRAY} Typed"),
                format!("app/Uses/DownloadTemplates.php:18 {FOLDER_TO_ARRAY} Typed"),
            ],
            "a receiver whose hint declares SavedDownloadSourceFolder, with or without an unknown remainder, is the folder's toArray and never the resource's unrelated toArray"
        );
        let answer = index().answer(&Query {
            changes: Vec::new(),
            request: request(
                &[FOLDER_TO_ARRAY, GUIDE_TO_ARRAY],
                &["app/Uses/DownloadTemplates.php"],
            ),
            depth: 2,
        });
        assert_eq!(
            answer
                .tree
                .consumers
                .iter()
                .map(|consumer| return (consumer.first, consumer.uses.clone()))
                .collect::<Vec<_>>(),
            [(15, [FOLDER_TO_ARRAY.to_owned()].into())],
            "only the folder's toArray reaches the consumer, so the resource's toArray is no consumer"
        );
        assert!(
            answer.tree.unresolved_uses.is_empty(),
            "{:?}",
            answer.tree.unresolved_uses
        );
    }

    #[test]
    fn query_builder_rows_and_object_shapes_match_no_declared_member() {
        assert_eq!(
            uses(&every_target(), &["app/Uses/Rows.php"]),
            Vec::<String>::new(),
            "first(), get() items and chunk rows of a query builder are stdClass, and an object{{...}} shape declares no class, so their property reads use no declared property"
        );
    }

    #[test]
    fn a_class_name_built_from_the_namespace_constructs_only_classes_in_that_namespace() {
        assert_eq!(
            uses(&[TASK_META, RECEIPT_META], &["app/Uses/Dynamic.php"]),
            [
                format!("app/Uses/Dynamic.php:18 {RECEIPT_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:18 {TASK_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:23 {RECEIPT_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:23 {TASK_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:28 {RECEIPT_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:28 {TASK_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:33 {RECEIPT_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:33 {TASK_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:39 {TASK_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:51 {TASK_META} Unresolved(Receiver)"),
            ],
            "a class name an sprintf of __NAMESPACE__ or a concatenation of __NAMESPACE__ builds starts with \
             App\\Uses\\, so App\\Receipts\\TaskMeta is no use of the new at line 39 or 51 while the App\\Uses \
             constructor is: a class name that is a plain parameter derives no prefix, so there both stay possible"
        );
    }

    #[test]
    fn a_namespace_prefix_leaves_the_constructor_arity_admission_as_it_was() {
        assert_eq!(
            uses(&[BARE_META, DEEP_META], &["app/Uses/Dynamic.php"]),
            [
                format!("app/Uses/Dynamic.php:18 {BARE_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:18 {DEEP_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:23 {BARE_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:23 {DEEP_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:28 {BARE_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:28 {DEEP_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:33 {BARE_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:33 {DEEP_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:39 {BARE_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:45 {BARE_META} Unresolved(Receiver)"),
                format!("app/Uses/Dynamic.php:51 {BARE_META} Unresolved(Receiver)"),
            ],
            "a namespaced class name still cannot fill two required parameters with no argument or with one, \
             so App\\Uses\\DeepMeta is no use at line 39, 45 or 51 while the constructor that takes none is"
        );
    }

    #[test]
    fn an_unknown_receiver_or_member_name_is_an_unresolved_use() {
        assert_eq!(
            uses(&every_target(), &["app/Uses/Unknown.php"]),
            [
                format!("app/Uses/Unknown.php:11 {CONTROLLER_UPDATE} Unresolved(Receiver)"),
                format!("app/Uses/Unknown.php:11 {LEDGER_UPDATE} Unresolved(Receiver)"),
                format!("app/Uses/Unknown.php:11 {MODEL_UPDATE} Unresolved(Receiver)"),
                format!("app/Uses/Unknown.php:16 {JOB_FILE} Unresolved(Receiver)"),
                format!("app/Uses/Unknown.php:21 {LEDGER_UPDATE} Unresolved(Name)"),
            ],
            "a mixed receiver matches by name only, and so does a dynamic method name on a typed receiver"
        );
    }

    #[test]
    fn unresolved_uses_are_reported_apart_from_the_consumers() {
        let answer = index().answer(&Query {
            changes: Vec::new(),
            request: request(&every_target(), &["app/Uses"]),
            depth: 2,
        });
        let consumers: Vec<(String, Option<String>)> = answer
            .tree
            .consumers
            .iter()
            .map(|consumer| {
                return (
                    format!("{}:{}-{}", consumer.path, consumer.first, consumer.last),
                    consumer.member.clone(),
                );
            })
            .collect();
        assert!(
            consumers
                .iter()
                .all(|(path, _)| return !path.starts_with("app/Uses/Unknown.php")),
            "no use on an unknown receiver makes a consumer: {consumers:?}"
        );
        assert!(
            answer
                .tree
                .consumers
                .iter()
                .all(|consumer| return !consumer.resolution.is_by_name()),
            "every consumer left is typed: {consumers:?}"
        );
        let unresolved = |line: u32, member: &str, target: &str, reason: Unknown| {
            return UnresolvedUse {
                path: "app/Uses/Unknown.php".to_owned(),
                line,
                member: Some(format!("method App\\Uses\\Unknown::{member}")),
                target: target.to_owned(),
                reason,
            };
        };
        assert_eq!(
            answer.tree.unresolved_uses,
            [
                unresolved(11, "call", CONTROLLER_UPDATE, Unknown::Receiver),
                unresolved(11, "call", LEDGER_UPDATE, Unknown::Receiver),
                unresolved(11, "call", MODEL_UPDATE, Unknown::Receiver),
                unresolved(16, "read", JOB_FILE, Unknown::Receiver),
                unresolved(21, "named", LEDGER_UPDATE, Unknown::Name),
            ],
            "the unresolved uses carry where they are, who makes them, what they name and why"
        );
    }

    #[test]
    fn a_constructor_a_dynamic_new_cannot_call_is_no_use_of_it() {
        assert_eq!(
            uses(
                &["method App\\Auth\\Keycloak::__construct"],
                &["app/Uses/Dynamic.php"]
            ),
            [
                "app/Uses/Dynamic.php:18 method App\\Auth\\Keycloak::__construct Unresolved(Receiver)",
                "app/Uses/Dynamic.php:28 method App\\Auth\\Keycloak::__construct Unresolved(Receiver)",
                "app/Uses/Dynamic.php:33 method App\\Auth\\Keycloak::__construct Unresolved(Receiver)",
            ],
            "one argument cannot fill three required parameters, and a PartyAgreement cannot fill string $serverUrl; four \
             arguments, a Stringable Label for a string and a spread may construct it, so those stay unresolved uses"
        );
    }

    #[test]
    fn untyped_object_typed_and_magic_receivers_make_no_consumer_of_a_dto_property() {
        let answer = index().answer(&Query {
            changes: Vec::new(),
            request: request(
                &["property App\\Data\\Handoff::id"],
                &["app/Uses/Ids.php", "app/Http/Requests/HostRequest.php"],
            ),
            depth: 2,
        });
        assert!(
            answer.tree.consumers.is_empty(),
            "{:?}: an untyped iterated value, an object-typed row, a relation property typed as its model and a \
             FormRequest route property cannot hold the DTO",
            answer.tree.consumers
        );
        let typed: Vec<String> = uses(
            &["property App\\Data\\Handoff::id"],
            &["app/Uses/Ids.php", "app/Http/Requests/HostRequest.php"],
        )
        .into_iter()
        .filter(|found| return !found.contains("Unresolved"))
        .collect();
        assert_eq!(
            typed,
            Vec::<String>::new(),
            "no use is matched by type or by name"
        );
    }

    #[test]
    fn a_constructor_stored_login_service_narrows_the_subclass_that_stores_it() {
        assert_eq!(
            uses(&[GOOGLE_LOGIN], &["app/Logins/EntraIDController.php"]),
            Vec::<String>::new(),
            "a protected base property typed as the abstract service and assigned from a parameter \
             in each final subclass's constructor, written nowhere else, is that parameter's class in \
             the subclass, so the EntraID controller's call cannot reach the Google service"
        );
        assert_eq!(
            uses(&[ENTRA_LOGIN], &["app/Logins/GoogleController.php"]),
            Vec::<String>::new(),
            "and the Google controller's call cannot reach the EntraID service"
        );
    }

    #[test]
    fn a_base_property_each_subclass_constructor_fills_makes_no_sibling_a_consumer() {
        let consumers = |target: &str| -> Vec<(String, Option<String>)> {
            let answer = index().answer(&Query {
                changes: Vec::new(),
                request: request(&[target], &["app/Logins"]),
                depth: 2,
            });
            return answer
                .tree
                .consumers
                .iter()
                .map(|consumer| {
                    return (
                        format!("{}-{}", consumer.path, consumer.first),
                        consumer.member.clone(),
                    );
                })
                .collect();
        };
        assert_eq!(
            consumers(ENTRA_LOGIN),
            [(
                "app/Logins/EntraIDController.php-12".to_owned(),
                Some("method App\\Logins\\EntraIDController::validateProviderLogin".to_owned()),
            ),],
            "the change is consumed by the controller that stores the EntraID service in the base \
             property, and no longer by the Google controller whose constructor stores its own"
        );
        assert_eq!(
            consumers(GOOGLE_LOGIN),
            [(
                "app/Logins/GoogleController.php-12".to_owned(),
                Some("method App\\Logins\\GoogleController::validateProviderLogin".to_owned()),
            ),],
            "and the other way round"
        );
    }
}
