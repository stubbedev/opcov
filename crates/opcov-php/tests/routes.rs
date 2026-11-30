#[cfg(test)]
mod routes {
    use std::fs;
    use std::path::{Path, PathBuf};

    use opcov_php::{
        Changed, FileChange, Graph, Index, Project, Revision, RouteTable, Routes, Target,
    };

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/routes");
    }

    fn table(json: &[u8], project: &Project, index: &Index) -> RouteTable {
        return RouteTable::new(&Routes::parse(json).unwrap(), project, index).unwrap();
    }

    fn listed() -> Vec<u8> {
        return fs::read(root().join("routes.json")).unwrap();
    }

    #[test]
    fn each_route_reaches_its_action_its_controllers_constructor_and_its_middleware() {
        let project = Project::open(&root()).unwrap();
        let index = Index::build(&project).unwrap();
        let table = table(&listed(), &project, &index);
        let entered: Vec<String> = [
            "method App\\Http\\Controllers\\PostController::show",
            "method App\\Http\\Controllers\\PostController::update",
            "method App\\Http\\Controllers\\BaseController::__construct",
            "method App\\Http\\Controllers\\Feed::__invoke",
            "method App\\Http\\Middleware\\Authenticate::__construct",
            "method App\\Http\\Middleware\\Authenticate::handle",
            "method App\\Http\\Middleware\\Authenticate::terminate",
            "method App\\Http\\Middleware\\Measures::handle",
            "method App\\Http\\Middleware\\Timing::handle",
            "method App\\Http\\Middleware\\Locale::__invoke",
            "method App\\Http\\Middleware\\Hollow::handle",
            "method Illuminate\\Auth\\Middleware\\Authorize::handle",
        ]
        .into_iter()
        .map(|target| {
            let entries = table.entering(&target.parse::<Target>().unwrap());
            return format!("{target} {}", serde_json::to_string(entries).unwrap());
        })
        .collect();
        let get =
            r#"{"methods":["GET","HEAD"],"uri":"posts/{post}","name":"posts.show","domain":null"#;
        let put = r#"{"methods":["PUT"],"uri":"posts/{post}","name":"posts.update","domain":null"#;
        let feed = r#"{"methods":["GET","HEAD"],"uri":"feed","name":null,"domain":null"#;
        let up = r#"{"methods":["GET","HEAD"],"uri":"up","name":null,"domain":null"#;
        let authenticated = format!(
            r#"[{get},"as":"middleware","parameters":[]}},{put},"as":"middleware","parameters":["sanctum"]}}]"#
        );
        assert_eq!(
            entered,
            [
                format!(
                    r#"method App\Http\Controllers\PostController::show [{get},"as":"action"}}]"#
                ),
                format!(
                    r#"method App\Http\Controllers\PostController::update [{put},"as":"action"}}]"#
                ),
                format!(
                    r#"method App\Http\Controllers\BaseController::__construct [{get},"as":"controller"}},{put},"as":"controller"}}]"#
                ),
                format!(r#"method App\Http\Controllers\Feed::__invoke [{feed},"as":"action"}}]"#),
                format!(r"method App\Http\Middleware\Authenticate::__construct {authenticated}"),
                format!(r"method App\Http\Middleware\Authenticate::handle {authenticated}"),
                format!(r"method App\Http\Middleware\Authenticate::terminate {authenticated}"),
                format!(
                    r#"method App\Http\Middleware\Measures::handle [{get},"as":"middleware","parameters":[]}},{up},"as":"middleware","parameters":[]}}]"#
                ),
                r"method App\Http\Middleware\Timing::handle []".to_owned(),
                format!(
                    r#"method App\Http\Middleware\Locale::__invoke [{feed},"as":"middleware","parameters":[]}}]"#
                ),
                r"method App\Http\Middleware\Hollow::handle []".to_owned(),
                r"method Illuminate\Auth\Middleware\Authorize::handle []".to_owned(),
            ],
            "the router constructs the controller (BaseController's constructor, which PostController inherits) \
             and runs its action; each middleware is constructed, handled (Timing by the handle it inherits, \
             Locale, which has no handle, by __invoke) and terminated where it defines terminate, with its \
             parameters; a closure route still runs its middleware; Feed has no constructor; the vendor \
             Authorize is not indexed, and a closure middleware has no class"
        );
    }

    #[test]
    fn a_route_whose_middleware_cannot_run_is_broken() {
        let project = Project::open(&root()).unwrap();
        let index = Index::build(&project).unwrap();
        let table = table(&listed(), &project, &index);
        let graph = serde_json::to_value(
            Graph::walk(
                Revision {
                    index: &index,
                    changes: &[],
                },
                Revision {
                    index: &index,
                    changes: &[],
                },
                &table,
                &[],
                1,
            )
            .unwrap(),
        )
        .unwrap();
        assert_eq!(
            graph["risks"]["broken_routes"].to_string(),
            r#"[{"route":{"methods":["GET","HEAD"],"uri":"feed","name":null,"domain":null},"as":"middleware","parameters":[],"method":"App\\Http\\Middleware\\Hollow@handle"},{"route":{"methods":["GET","HEAD"],"uri":"feed","name":null,"domain":null},"as":"middleware","parameters":[],"method":"App\\Http\\Middleware\\Missing@handle"}]"#,
            "Hollow has neither handle nor __invoke, and the autoload maps put the missing Missing in app/"
        );
    }

    #[test]
    fn a_middleware_group_left_unexpanded_stops_the_table() {
        let project = Project::open(&root()).unwrap();
        let index = Index::build(&project).unwrap();
        let unexpanded = br#"[{"domain": null, "method": "GET|HEAD", "uri": "posts/{post}", "name": "posts.show", "action": "App\\Http\\Controllers\\PostController@show", "middleware": ["web", "App\\Http\\Middleware\\Authenticate"]}]"#;
        let error = RouteTable::new(&Routes::parse(unexpanded).unwrap(), &project, &index)
            .unwrap_err()
            .to_string();
        assert_eq!(
            error,
            "the route GET|HEAD posts/{post} runs the middleware \"web\", which names no class: `php artisan route:list` leaves a middleware group unexpanded unless it is given `-vv`, and an alias the application does not define stays a bare name"
        );
    }

    #[test]
    fn a_route_table_without_middleware_is_not_route_list_json() {
        let error = Routes::parse(br#"[{"domain": null, "method": "GET|HEAD", "uri": "up", "name": null, "action": "Closure"}]"#)
            .unwrap_err()
            .to_string();
        assert!(
            error.starts_with("the routes are not the JSON array `php artisan route:list --json` writes: missing field `middleware`"),
            "{error}"
        );
    }

    fn whole(path: &str) -> FileChange {
        return FileChange {
            path: path.to_owned(),
            changed: Changed::Whole,
        };
    }

    #[test]
    fn graph_nodes_list_the_routes_that_construct_handle_and_terminate_them() {
        let project = Project::open(&root()).unwrap();
        let index = Index::build(&project).unwrap();
        let table = table(&listed(), &project, &index);
        let changes = [
            whole("app/Services/Audit.php"),
            whole("app/Http/Controllers/BaseController.php"),
        ];
        let graph = serde_json::to_value(
            Graph::walk(
                Revision {
                    index: &index,
                    changes: &changes,
                },
                Revision {
                    index: &index,
                    changes: &changes,
                },
                &table,
                &[],
                1,
            )
            .unwrap(),
        )
        .unwrap();
        let entered: Vec<String> = graph["nodes"]
            .as_array()
            .unwrap()
            .iter()
            .map(|node| {
                let kinds: Vec<String> = node["entries"]
                    .as_array()
                    .unwrap()
                    .iter()
                    .map(|entry| {
                        return format!(
                            "{} {} as {}",
                            entry["methods"][0].as_str().unwrap(),
                            entry["uri"].as_str().unwrap(),
                            entry["as"].as_str().unwrap()
                        );
                    })
                    .collect();
                return format!("{} {kinds:?}", node["id"].as_str().unwrap());
            })
            .collect();
        assert_eq!(
            entered,
            [
                r#"method App\Http\Controllers\BaseController::__construct ["GET posts/{post} as controller", "PUT posts/{post} as controller"]"#,
                r"method App\Services\Audit::record []",
                r"property App\Http\Controllers\BaseController::audit []",
                r#"method App\Http\Controllers\PostController::update ["PUT posts/{post} as action"]"#,
                r#"method App\Http\Middleware\Authenticate::terminate ["GET posts/{post} as middleware", "PUT posts/{post} as middleware"]"#,
            ],
            "a changed constructor is entered by every route to its controllers, and a changed service by the \
             routes whose action or middleware calls it"
        );
    }
}
