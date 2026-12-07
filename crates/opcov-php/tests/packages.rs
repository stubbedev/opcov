#[cfg(test)]
mod packages {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{
        Changed, FileChange, Graph, Index, Project, Query, Request, Revision, RouteTable, Routes,
    };

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/packages");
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
            within: vec!["app".to_owned(), "routes".to_owned()],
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

    fn within(found: &[String], paths: &[&str]) -> Vec<String> {
        return found
            .iter()
            .filter(|found| return paths.iter().any(|path| return found.starts_with(path)))
            .cloned()
            .collect();
    }

    const USES: &str = "app/Uses/Data.php";
    const CONTROLLER: &str = "app/Http/Controllers/UserController.php";

    #[test]
    fn a_data_creation_runs_the_magic_creator_its_payload_type_selects() {
        let found = uses(&[
            "method App\\Data\\UserData::fromModel",
            "method App\\Data\\UserData::fromRequest",
            "method App\\Data\\UserData::fromName",
        ]);
        assert_eq!(
            within(&found, &[USES, CONTROLLER]),
            [
                "app/Http/Controllers/UserController.php:10 method App\\Data\\UserData::fromRequest Typed",
                "app/Uses/Data.php:13 method App\\Data\\UserData::fromModel Typed",
                "app/Uses/Data.php:23 method App\\Data\\UserData::fromName Typed",
                "app/Uses/Data.php:33 method App\\Data\\UserData::fromModel ByName",
                "app/Uses/Data.php:33 method App\\Data\\UserData::fromName ByName",
                "app/Uses/Data.php:33 method App\\Data\\UserData::fromRequest ByName",
                "app/Uses/Data.php:46 method App\\Data\\UserData::fromModel Typed",
                "app/Uses/Data.php:49 method App\\Data\\UserData::fromRequest ByName",
                "app/Uses/Data.php:54 method App\\Data\\UserData::fromRequest ByName",
                "app/Uses/Data.php:59 method App\\Data\\UserData::fromRequest ByName",
                "app/Uses/Data.php:66 method App\\Data\\UserData::fromModel ByName",
                "app/Uses/Data.php:66 method App\\Data\\UserData::fromName ByName",
                "app/Uses/Data.php:66 method App\\Data\\UserData::fromRequest ByName",
                "app/Uses/Data.php:71 method App\\Data\\UserData::fromModel ByName",
                "app/Uses/Data.php:71 method App\\Data\\UserData::fromName ByName",
                "app/Uses/Data.php:71 method App\\Data\\UserData::fromRequest ByName",
            ]
        );
    }

    #[test]
    fn the_pipeline_its_casts_and_the_constructor_run_only_without_a_sure_magic_creator() {
        let found = uses(&[
            "method App\\Data\\UserData::prepareForPipeline",
            "method App\\Data\\UserData::__construct",
            "method App\\Data\\Casts\\Upper::cast",
        ]);
        assert_eq!(
            within(&found, &[USES, CONTROLLER]),
            [
                "app/Http/Controllers/UserController.php:10 method App\\Data\\Casts\\Upper::cast Typed",
                "app/Http/Controllers/UserController.php:10 method App\\Data\\UserData::prepareForPipeline Typed",
                "app/Uses/Data.php:18 method App\\Data\\Casts\\Upper::cast Typed",
                "app/Uses/Data.php:18 method App\\Data\\UserData::__construct Typed",
                "app/Uses/Data.php:18 method App\\Data\\UserData::prepareForPipeline Typed",
                "app/Uses/Data.php:28 method App\\Data\\Casts\\Upper::cast Typed",
                "app/Uses/Data.php:28 method App\\Data\\UserData::__construct Typed",
                "app/Uses/Data.php:28 method App\\Data\\UserData::prepareForPipeline Typed",
                "app/Uses/Data.php:33 method App\\Data\\Casts\\Upper::cast ByName",
                "app/Uses/Data.php:33 method App\\Data\\UserData::__construct ByName",
                "app/Uses/Data.php:33 method App\\Data\\UserData::prepareForPipeline ByName",
                "app/Uses/Data.php:49 method App\\Data\\Casts\\Upper::cast ByName",
                "app/Uses/Data.php:49 method App\\Data\\UserData::prepareForPipeline ByName",
                "app/Uses/Data.php:54 method App\\Data\\Casts\\Upper::cast ByName",
                "app/Uses/Data.php:54 method App\\Data\\UserData::prepareForPipeline ByName",
                "app/Uses/Data.php:59 method App\\Data\\Casts\\Upper::cast ByName",
                "app/Uses/Data.php:59 method App\\Data\\UserData::prepareForPipeline ByName",
                "app/Uses/Data.php:66 method App\\Data\\Casts\\Upper::cast ByName",
                "app/Uses/Data.php:66 method App\\Data\\UserData::__construct ByName",
                "app/Uses/Data.php:66 method App\\Data\\UserData::prepareForPipeline ByName",
                "app/Uses/Data.php:71 method App\\Data\\Casts\\Upper::cast ByName",
                "app/Uses/Data.php:71 method App\\Data\\UserData::__construct ByName",
                "app/Uses/Data.php:71 method App\\Data\\UserData::prepareForPipeline ByName",
            ]
        );
    }

    #[test]
    fn validation_hooks_run_for_requests_validate_and_validate_and_create() {
        let found = uses(&[
            "method App\\Data\\UserData::authorize",
            "method App\\Data\\UserData::rules",
        ]);
        assert_eq!(
            within(&found, &[USES, CONTROLLER]),
            [
                "app/Http/Controllers/UserController.php:10 method App\\Data\\UserData::authorize Typed",
                "app/Http/Controllers/UserController.php:10 method App\\Data\\UserData::rules Typed",
                "app/Uses/Data.php:18 method App\\Data\\UserData::rules ByName",
                "app/Uses/Data.php:28 method App\\Data\\UserData::rules Typed",
                "app/Uses/Data.php:33 method App\\Data\\UserData::authorize ByName",
                "app/Uses/Data.php:33 method App\\Data\\UserData::rules ByName",
                "app/Uses/Data.php:38 method App\\Data\\UserData::rules Typed",
                "app/Uses/Data.php:49 method App\\Data\\UserData::authorize ByName",
                "app/Uses/Data.php:49 method App\\Data\\UserData::rules ByName",
                "app/Uses/Data.php:54 method App\\Data\\UserData::authorize ByName",
                "app/Uses/Data.php:54 method App\\Data\\UserData::rules ByName",
                "app/Uses/Data.php:59 method App\\Data\\UserData::authorize ByName",
                "app/Uses/Data.php:59 method App\\Data\\UserData::rules ByName",
                "app/Uses/Data.php:66 method App\\Data\\UserData::authorize ByName",
                "app/Uses/Data.php:66 method App\\Data\\UserData::rules ByName",
                "app/Uses/Data.php:71 method App\\Data\\UserData::authorize ByName",
                "app/Uses/Data.php:71 method App\\Data\\UserData::rules ByName",
            ]
        );
    }

    #[test]
    fn a_collection_runs_the_custom_collector_its_items_select() {
        assert_eq!(
            uses(&["method App\\Data\\UserData::collectUsers"]),
            ["app/Uses/Data.php:46 method App\\Data\\UserData::collectUsers Typed"]
        );
    }

    #[test]
    fn transformation_hooks_and_transformers_run_when_data_is_transformed_or_returned() {
        let found = uses(&[
            "method App\\Data\\UserData::with",
            "method App\\Data\\UserData::allowedRequestIncludes",
            "method App\\Data\\Transformers\\Shout::transform",
        ]);
        assert_eq!(
            within(&found, &[USES, CONTROLLER]),
            [
                "app/Http/Controllers/UserController.php:12 method App\\Data\\Transformers\\Shout::transform Typed",
                "app/Http/Controllers/UserController.php:12 method App\\Data\\UserData::allowedRequestIncludes Typed",
                "app/Http/Controllers/UserController.php:12 method App\\Data\\UserData::with Typed",
                "app/Uses/Data.php:51 method App\\Data\\Transformers\\Shout::transform Typed",
                "app/Uses/Data.php:51 method App\\Data\\UserData::with Typed",
                "app/Uses/Data.php:56 method App\\Data\\Transformers\\Shout::transform Typed",
                "app/Uses/Data.php:56 method App\\Data\\UserData::allowedRequestIncludes Typed",
                "app/Uses/Data.php:56 method App\\Data\\UserData::with Typed",
                "app/Uses/Data.php:61 method App\\Data\\Transformers\\Shout::transform Typed",
                "app/Uses/Data.php:61 method App\\Data\\UserData::with Typed",
            ]
        );
    }

    #[test]
    fn nested_data_runs_its_hooks_by_name_with_its_parent() {
        let found = uses(&[
            "method App\\Data\\AddressData::rules",
            "method App\\Data\\AddressData::authorize",
        ]);
        assert_eq!(
            within(
                &found,
                &[CONTROLLER, "app/Uses/Data.php:28", "app/Uses/Data.php:38"]
            ),
            [
                "app/Http/Controllers/UserController.php:10 method App\\Data\\AddressData::rules ByName",
                "app/Uses/Data.php:28 method App\\Data\\AddressData::rules ByName",
                "app/Uses/Data.php:38 method App\\Data\\AddressData::rules ByName",
            ]
        );
    }

    #[test]
    fn an_instance_call_to_from_on_an_unknown_receiver_is_no_data_creation() {
        let address = uses(&["method App\\Data\\AddressData::__construct"]);
        assert_eq!(
            within(&address, &[USES]),
            [
                "app/Uses/Data.php:18 method App\\Data\\AddressData::__construct ByName",
                "app/Uses/Data.php:28 method App\\Data\\AddressData::__construct ByName",
                "app/Uses/Data.php:33 method App\\Data\\AddressData::__construct ByName",
                "app/Uses/Data.php:66 method App\\Data\\AddressData::__construct ByName",
                "app/Uses/Data.php:71 method App\\Data\\AddressData::__construct ByName",
            ],
            "the nested creation a class-side from() runs is still reached, and a closure's untyped $message calling from() on line 87 is not"
        );
        let tree = index()
            .answer(&Query {
                changes: Vec::new(),
                request: Request {
                    targets: vec![
                        "method App\\Data\\AddressData::__construct"
                            .parse()
                            .unwrap(),
                    ],
                    within: vec!["app".to_owned()],
                },
                depth: 2,
            })
            .tree;
        assert!(
            tree.consumers.iter().all(|consumer| {
                return consumer.member.as_deref() != Some("App\\Uses\\Data::mailed");
            }),
            "the closure that only mails is no consumer: {:?}",
            tree.consumers
        );
        let users = uses(&["method App\\Data\\UserData::__construct"]);
        assert_eq!(
            within(&users, &["app/Uses/Data.php:33", "app/Uses/Data.php:87"]),
            ["app/Uses/Data.php:33 method App\\Data\\UserData::__construct ByName"],
            "a class-side from() on an unknown payload still reaches the constructor by name; the instance call on line 87 does not"
        );
    }

    #[test]
    fn an_instance_call_to_from_never_reaches_a_constructor_through_the_static_factory() {
        const QUERIES: &str = "app/Queries/FileQueryBuilder.php";
        let targets = [
            "method App\\Data\\AddressData::__construct",
            "method App\\Data\\UserData::__construct",
        ];
        let found = uses(&targets);
        assert_eq!(
            within(&found, &[QUERIES]),
            Vec::<String>::new(),
            "neither a query builder's ->from() on an untyped closure parameter nor ->from() on a Data-typed property runs Data::from()'s creation"
        );
        let tree = index()
            .answer(&Query {
                changes: Vec::new(),
                request: Request {
                    targets: targets
                        .iter()
                        .map(|target| return target.parse().unwrap())
                        .collect(),
                    within: vec!["app".to_owned()],
                },
                depth: 2,
            })
            .tree;
        let consumers: Vec<&str> = tree
            .consumers
            .iter()
            .filter_map(|consumer| return consumer.member.as_deref())
            .filter(|member| return member.starts_with("App\\Queries\\"))
            .collect();
        assert_eq!(
            consumers,
            Vec::<&str>::new(),
            "no method of the query builder consumes a Data constructor"
        );
    }

    #[test]
    fn a_lazy_closure_reaches_the_method_it_wraps() {
        assert_eq!(
            uses(&["method App\\Uses\\Data::expensive"]),
            ["app/Uses/Data.php:76 method App\\Uses\\Data::expensive Typed"]
        );
    }

    #[test]
    fn a_registered_mcp_server_runs_its_boot_and_its_listed_primitives() {
        let found = uses(&[
            "method App\\Mcp\\Servers\\WeatherServer::boot",
            "method App\\Mcp\\Servers\\IdleServer::boot",
            "method App\\Mcp\\Tools\\CurrentWeather::handle",
            "method App\\Mcp\\Tools\\CurrentWeather::schema",
            "method App\\Mcp\\Tools\\CurrentWeather::shouldRegister",
            "method App\\Mcp\\Tools\\Forecast::handle",
            "method App\\Mcp\\Resources\\Guide::handle",
            "method App\\Mcp\\Prompts\\Describe::handle",
            "method App\\Mcp\\Prompts\\Describe::arguments",
        ]);
        let mut expected: Vec<String> = Vec::new();
        for line in [6, 8] {
            for target in [
                "App\\Mcp\\Prompts\\Describe::arguments",
                "App\\Mcp\\Prompts\\Describe::handle",
                "App\\Mcp\\Resources\\Guide::handle",
                "App\\Mcp\\Servers\\WeatherServer::boot",
                "App\\Mcp\\Tools\\CurrentWeather::handle",
                "App\\Mcp\\Tools\\CurrentWeather::schema",
                "App\\Mcp\\Tools\\CurrentWeather::shouldRegister",
            ] {
                expected.push(format!("routes/ai.php:{line} method {target} Typed"));
            }
        }
        assert_eq!(found, expected);
    }

    #[test]
    fn constructing_data_with_new_runs_no_laravel_data_hook() {
        let found = uses(&[
            "method App\\Data\\UserData::with",
            "method App\\Data\\UserData::includeProperties",
            "method App\\Data\\UserData::allowedRequestIncludes",
            "method App\\Data\\UserData::rules",
            "method App\\Data\\UserData::prepareForPipeline",
            "method App\\Data\\Transformers\\Shout::transform",
            "method App\\Data\\AddressData::rules",
            "method App\\Data\\AddressData::authorize",
            "method App\\Data\\AddressData::with",
        ]);
        assert_eq!(within(&found, &["app/Data/"]), Vec::<String>::new());
    }

    #[test]
    fn configured_global_casts_and_transformers_run_for_properties_of_their_type() {
        assert_eq!(
            within(
                &uses(&[
                    "method App\\Data\\Casts\\AmountCast::cast",
                    "method App\\Data\\Transformers\\AmountText::transform",
                ]),
                &["app/Uses/Orders.php"]
            ),
            [
                "app/Uses/Orders.php:12 method App\\Data\\Casts\\AmountCast::cast Typed",
                "app/Uses/Orders.php:12 method App\\Data\\Transformers\\AmountText::transform ByName",
                "app/Uses/Orders.php:15 method App\\Data\\Casts\\AmountCast::cast ByName",
                "app/Uses/Orders.php:17 method App\\Data\\Transformers\\AmountText::transform Typed",
            ]
        );
    }

    #[test]
    fn primitives_a_server_adds_while_booting_run_with_it() {
        let found = uses(&[
            "method App\\Mcp\\Tools\\Radar::handle",
            "method App\\Mcp\\Tools\\Sonar::handle",
            "method App\\Mcp\\Resources\\Map::handle",
        ]);
        assert_eq!(
            found,
            [
                "routes/ai.php:10 method App\\Mcp\\Resources\\Map::handle Typed",
                "routes/ai.php:10 method App\\Mcp\\Tools\\Radar::handle Typed",
                "routes/ai.php:10 method App\\Mcp\\Tools\\Sonar::handle Typed",
            ]
        );
    }

    #[test]
    fn a_registered_mcp_server_enters_the_graph() {
        let project = Project::open(&root()).unwrap();
        let changes = [FileChange {
            path: "app/Mcp/Tools/CurrentWeather.php".to_owned(),
            changed: Changed::Whole,
        }];
        let routes = RouteTable::new(&Routes::parse(b"[]").unwrap(), &project, index()).unwrap();
        let revision = Revision {
            index: index(),
            changes: &changes,
        };
        let graph = Graph::walk(revision, revision, &routes, &[], 1).unwrap();
        let json = serde_json::to_value(&graph).unwrap();
        let entries: Vec<String> = json["nodes"]
            .as_array()
            .unwrap()
            .iter()
            .filter(|node| {
                return node["id"]
                    .as_str()
                    .unwrap()
                    .ends_with("CurrentWeather::handle");
            })
            .map(|node| return node["entries"].to_string())
            .collect();
        assert_eq!(
            entries,
            [
                r#"[{"kind":"mcp_server","transport":"web","handle":"/mcp/weather","server":"App\\Mcp\\Servers\\WeatherServer"},{"kind":"mcp_server","transport":"local","handle":"weather","server":"App\\Mcp\\Servers\\WeatherServer"}]"#
            ]
        );
        let mut markdown = Vec::new();
        graph.render_markdown(&mut markdown, None).unwrap();
        let markdown = String::from_utf8(markdown).unwrap();
        assert!(
            markdown.contains("MCP web server `/mcp/weather` (`App\\Mcp\\Servers\\WeatherServer`)"),
            "{markdown}"
        );
        assert!(
            markdown.contains("MCP local server `weather` (`App\\Mcp\\Servers\\WeatherServer`)"),
            "{markdown}"
        );
    }
}
