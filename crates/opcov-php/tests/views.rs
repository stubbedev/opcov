#[cfg(test)]
mod views {
    use std::path::{Path, PathBuf};
    use std::sync::{Barrier, OnceLock};
    use std::thread;

    use opcov_php::{Changed, FileChange, Index, Project, Query, Refresh, Request, Untyped};

    const PROFILE: &str = "resources/views/profile.blade.php";
    const ALERT: &str = "resources/views/components/alert.blade.php";
    const COUNTER: &str = "resources/views/livewire/counter.blade.php";
    const SEARCH: &str = "resources/views/livewire/search.blade.php";
    const CART: &str = "modules/shop/views/cart.blade.php";
    const CONTROLLER: &str = "app/Http/Controllers/ProfileController.php";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/views");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            return Index::build(&Project::open(&root()).unwrap()).unwrap();
        });
    }

    fn typed(target: &str) -> Vec<String> {
        return typed_in(index(), target);
    }

    fn typed_in(index: &Index, target: &str) -> Vec<String> {
        let request = Request {
            targets: vec![target.parse().unwrap()],
            within: Vec::new(),
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .filter(|found| return found.resolution == opcov_php::Resolution::Typed)
            .map(|found| return format!("{}:{}", found.path, found.line))
            .collect();
    }

    fn module_uses(target: &str) -> Vec<String> {
        let request = Request {
            targets: vec![target.parse().unwrap()],
            within: vec!["modules".to_owned()],
        };
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{} {:?}", found.path, found.line, found.resolution))
            .collect();
    }

    fn at(path: &str, lines: &[u32]) -> Vec<String> {
        return lines
            .iter()
            .map(|line| return format!("{path}:{line}"))
            .collect();
    }

    #[test]
    fn every_template_under_the_view_paths_is_indexed() {
        assert_eq!(
            index().templates(),
            26,
            "templates under resources/views, the shop and legacy namespaces and the runtime location"
        );
        assert_eq!(
            index().unresolved(),
            vec![Untyped {
                path: "app/Providers/AppServiceProvider.php".to_owned(),
                error: "Laravel rejects the Blade directive this file registers: the directive name [not-a-name] is not valid: directive names must only contain alphanumeric characters and underscores".to_owned(),
            }],
            "every template compiles, and the rejected directive names the file that registers it"
        );
    }

    #[test]
    fn runtime_finder_registrations_add_view_paths() {
        let request = Request {
            targets: vec!["method App\\Models\\Post::title".parse().unwrap()],
            within: vec![
                "runtime".to_owned(),
                "legacy".to_owned(),
                "resources/views/vendor".to_owned(),
            ],
        };
        let found: Vec<String> = index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{} {:?}", found.path, found.line, found.resolution))
            .collect();
        assert_eq!(
            found,
            vec![
                "legacy/views/page.blade.php:1 Typed".to_owned(),
                "resources/views/vendor/legacy/page.blade.php:1 Unresolved(Receiver)".to_owned(),
                "runtime/views/report.blade.php:1 Unresolved(Receiver)".to_owned(),
            ],
            "app('view')->addNamespace names legacy::page without the published override loadViewsFrom adds, and View::getFinder()->addLocation adds a location"
        );
    }

    #[test]
    fn concurrent_searches_on_a_cold_index_agree_with_a_warm_one() {
        const ROUNDS: usize = 2;
        const TARGETS: [&str; 4] = [
            "method App\\Models\\Post::title",
            "method App\\Models\\Post::excerpt",
            "method App\\View\\Components\\Alert::isUrgent",
            "method App\\View\\Components\\Alert::render",
        ];
        let expected: Vec<Vec<String>> =
            TARGETS.iter().map(|target| return typed(target)).collect();
        let searchers = thread::available_parallelism()
            .unwrap()
            .get()
            .saturating_mul(2);
        for _ in 0..ROUNDS {
            let cold = Index::build(&Project::open(&root()).unwrap()).unwrap();
            let barrier = Barrier::new(searchers);
            let found: Vec<Vec<String>> = thread::scope(|scope| {
                let handles: Vec<_> = (0..searchers)
                    .map(|searcher| {
                        let (cold, barrier) = (&cold, &barrier);
                        return scope.spawn(move || {
                            barrier.wait();
                            return typed_in(cold, TARGETS[searcher % TARGETS.len()]);
                        });
                    })
                    .collect();
                return handles
                    .into_iter()
                    .map(|handle| return handle.join().unwrap())
                    .collect();
            });
            for (searcher, uses) in found.iter().enumerate() {
                assert_eq!(
                    uses,
                    &expected[searcher % TARGETS.len()],
                    "searches racing to analyse a cold index on the shared pool finish with the answer of a warm one"
                );
            }
        }
    }

    #[test]
    fn uses_in_templates_report_the_template_line() {
        assert_eq!(
            module_uses("method App\\Models\\Post::title"),
            vec![format!("{CART}:2 Unresolved(Receiver)")],
            "a namespaced view nobody renders with data keeps an untyped receiver"
        );
    }

    #[test]
    fn view_data_types_the_template_variables() {
        assert_eq!(
            typed("method App\\Models\\Post::title"),
            vec![
                "legacy/views/page.blade.php:1".to_owned(),
                "resources/views/components/byline.blade.php:2".to_owned(),
                "resources/views/components/⚡poll.blade.php:11".to_owned(),
                "resources/views/components/⚡poll.blade.php:17".to_owned(),
                "resources/views/emails/digest.blade.php:1".to_owned(),
                "resources/views/emails/published.blade.php:1".to_owned(),
                "resources/views/emails/welcome.blade.php:1".to_owned(),
                "resources/views/livewire/⚡tally/tally.blade.php:1".to_owned(),
                "resources/views/partials/item.blade.php:1".to_owned(),
                "resources/views/partials/post.blade.php:1".to_owned(),
                "resources/views/preview.blade.php:1".to_owned(),
                format!("{PROFILE}:4"),
            ],
            "view() data, ->with(), Content(with:), @include inheritance and component attributes type $post"
        );
    }

    #[test]
    fn component_properties_type_the_component_view() {
        assert_eq!(
            typed("method App\\Models\\Post::excerpt"),
            [at(ALERT, &[3]), at(COUNTER, &[6])].concat(),
            "Alert::$post and Counter::$post type $post in their views"
        );
    }

    #[test]
    fn component_public_methods_are_used_by_their_view() {
        assert_eq!(
            typed("method App\\View\\Components\\Alert::isUrgent"),
            at(ALERT, &[2]),
            "$isUrgent() in the component view invokes the public method"
        );
    }

    #[test]
    fn component_tags_construct_and_render_the_class() {
        assert_eq!(
            typed("method App\\View\\Components\\Alert::__construct"),
            [
                at(PROFILE, &[5]),
                at("resources/views/stamped.blade.php", &[2])
            ]
            .concat(),
            "<x-alert> resolves the component through the container"
        );
        assert_eq!(
            typed("method App\\View\\Components\\Alert::render"),
            [
                at(PROFILE, &[5]),
                at("resources/views/stamped.blade.php", &[2])
            ]
            .concat(),
            "resolveView() calls render()"
        );
    }

    #[test]
    fn custom_directives_compile_through_their_handler() {
        assert_eq!(
            typed("method App\\Support\\Money::format")
                .into_iter()
                .filter(|found| return found.starts_with("resources/"))
                .collect::<Vec<_>>(),
            at(PROFILE, &[7]),
            "@money expands to the PHP its handler returns"
        );
    }

    #[test]
    fn registrations_in_after_resolving_callbacks_count_like_the_facade() {
        assert_eq!(
            typed("method App\\Support\\Money::stamp"),
            at("resources/views/stamped.blade.php", &[1]),
            "callAfterResolving(BladeCompiler::class, fn (BladeCompiler $blade) => $blade->directive(...))"
        );
    }

    #[test]
    fn path_registrations_in_after_resolving_callbacks_add_view_paths() {
        let request = Request {
            targets: vec!["method App\\Models\\Post::title".parse().unwrap()],
            within: vec!["kit".to_owned(), "archive".to_owned()],
        };
        let found: Vec<String> = index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{}", found.path, found.line))
            .collect();
        assert_eq!(
            found,
            vec![
                "archive/views/entry.blade.php:1".to_owned(),
                "kit/components/badge.blade.php:1".to_owned(),
            ],
            "$blade->anonymousComponentPath and $view->addNamespace inside resolving callbacks register view paths"
        );
    }

    #[test]
    fn wire_directives_reach_the_component_members() {
        assert_eq!(
            typed("method App\\Livewire\\Counter::increment"),
            at(COUNTER, &[2]),
            "wire:click calls the action"
        );
        assert_eq!(
            typed("property App\\Livewire\\Counter::count"),
            [
                vec![
                    "app/Livewire/Counter.php:18".to_owned(),
                    "app/Livewire/Counter.php:31".to_owned(),
                    "app/Livewire/Counter.php:42".to_owned(),
                ],
                at(COUNTER, &[3, 4]),
            ]
            .concat(),
            "the public property is view data and the wire:model binding"
        );
        assert_eq!(
            typed("method App\\Livewire\\Counter::updatingCount"),
            at(COUNTER, &[4]),
            "wire:model runs the updating hook of its property"
        );
        assert_eq!(
            typed("method App\\Livewire\\Search::updatedQuery"),
            at(SEARCH, &[2]),
            "a component without render() renders its conventional view"
        );
    }

    #[test]
    fn livewire_lifecycle_hooks_run_where_the_component_mounts_or_requests() {
        assert_eq!(
            typed("method App\\Livewire\\Counter::mount"),
            at(PROFILE, &[9]),
            "<livewire:counter /> mounts the component"
        );
        assert_eq!(
            typed("method App\\Livewire\\Counter::hydrate"),
            at(COUNTER, &[2, 4, 5]),
            "every request from the view hydrates the component"
        );
    }

    #[test]
    fn livewire_events_and_computed_properties_reach_their_methods() {
        assert_eq!(
            typed("method App\\Livewire\\Counter::refresh"),
            [
                "app/Livewire/Search.php:13".to_owned(),
                format!("{COUNTER}:5")
            ]
            .to_vec(),
            "#[On('saved')] hears $this->dispatch('saved') and $dispatch('saved')"
        );
        assert_eq!(
            typed("method App\\Livewire\\Search::reload"),
            [
                "app/Livewire/Search.php:13".to_owned(),
                format!("{COUNTER}:5")
            ]
            .to_vec(),
            "the legacy $listeners property maps the event to its handler"
        );
        assert_eq!(
            typed("method App\\Livewire\\Inbox::reload"),
            [
                "app/Livewire/Search.php:13".to_owned(),
                format!("{COUNTER}:5")
            ]
            .to_vec(),
            "an overridden getListeners() is evaluated for its event map"
        );
        let request = Request {
            targets: vec!["method App\\Livewire\\Ticker::ping".parse().unwrap()],
            within: vec!["app/Livewire/Search.php".to_owned()],
        };
        let pinged: Vec<String> = index()
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| return format!("{}:{} {:?}", found.path, found.line, found.resolution))
            .collect();
        assert_eq!(
            pinged,
            vec!["app/Livewire/Search.php:13 ByName".to_owned()],
            "a getListeners() opcov cannot evaluate hears every event by name"
        );
        assert_eq!(
            typed("method App\\Livewire\\Counter::total"),
            at(COUNTER, &[3]),
            "#[Computed] runs when the view reads $this->total"
        );
    }

    #[test]
    fn view_composers_run_where_their_views_render() {
        assert_eq!(
            typed("method App\\View\\Composers\\ProfileComposer::compose"),
            at(CONTROLLER, &[11]),
            "View::composer('profile') runs for view('profile')"
        );
        assert_eq!(
            typed("method App\\View\\Composers\\NavigationComposer::compose"),
            [
                at(CONTROLLER, &[11]),
                at("resources/views/about.blade.php", &[1]),
                at(PROFILE, &[1]),
                at("routes/web.php", &[7]),
            ]
            .concat(),
            "View::composer('layouts.*') runs for views that extend a layout, Route::view included"
        );
        assert_eq!(
            typed("method Illuminate\\View\\Factory::make")
                .into_iter()
                .filter(|found| return found.starts_with("app/Mail"))
                .collect::<Vec<_>>(),
            at("app/Mail/Welcome.php", &[17]),
            "a mailable's Content(view:) renders its view"
        );
    }

    #[test]
    fn undecidable_names_reach_their_candidates_by_name() {
        let all = |target: &str| {
            let request = Request {
                targets: vec![target.parse().unwrap()],
                within: Vec::new(),
            };
            return index()
                .uses(&request)
                .uses
                .into_iter()
                .filter(|found| return found.path == PROFILE || found.path == CONTROLLER)
                .map(|found| return format!("{}:{} {:?}", found.path, found.line, found.resolution))
                .collect::<Vec<_>>();
        };
        let mounted = all("method App\\Livewire\\Counter::mount");
        assert!(
            mounted.contains(&format!("{PROFILE}:10 Unresolved(Receiver)")),
            "@livewire($widget) may mount any component: {mounted:?}"
        );
        let composed = all("method App\\View\\Composers\\CartComposer::compose");
        for expected in [
            format!("{CONTROLLER}:11 ByName"),
            format!("{CONTROLLER}:16 ByName"),
            format!("{PROFILE}:1 ByName"),
            format!("{PROFILE}:5 ByName"),
            format!("{PROFILE}:6 ByName"),
            format!("{PROFILE}:8 ByName"),
        ] {
            assert!(
                composed.contains(&expected),
                "a composer for views opcov cannot evaluate runs wherever a view renders: {expected} in {composed:?}"
            );
        }
        assert!(
            composed
                .iter()
                .all(|found| return found.ends_with("ByName")),
            "an unevaluated composer is never typed"
        );
    }

    #[test]
    fn a_changed_template_rebuilds_the_index() {
        let project = Project::open(&root()).unwrap();
        let mut index = Index::build(&project).unwrap();
        let template = root().join(COUNTER);
        let added = root().join("resources/views/livewire/added.blade.php");
        assert_eq!(
            index.refresh(&project, &[template.as_path()]).unwrap(),
            Refresh::Rebuild(format!(
                "{COUNTER} is a Blade template, which compiles against every view registration"
            )),
            "a template compiles against the whole view environment"
        );
        assert!(
            matches!(
                index.refresh(&project, &[added.as_path()]).unwrap(),
                Refresh::Rebuild(_)
            ),
            "a new template under a view path is indexed by a rebuild"
        );
        assert!(
            index
                .script_directories(&project)
                .unwrap()
                .contains(&(root().join("resources/views"), true)),
            "opcov serve watches the view paths recursively"
        );
    }

    #[test]
    fn invoking_a_closure_held_in_a_variable_runs_its_body_only() {
        let within = |target: &str| {
            let request = Request {
                targets: vec![target.parse().unwrap()],
                within: vec!["app/Support/Invoker.php".to_owned(), PROFILE.to_owned()],
            };
            return index()
                .uses(&request)
                .uses
                .into_iter()
                .map(|found| return format!("{}:{} {:?}", found.path, found.line, found.resolution))
                .collect::<Vec<_>>();
        };
        assert_eq!(
            within("method App\\Models\\Post::excerpt"),
            Vec::<String>::new(),
            "a closure literal or a Livewire tag's $__split(...) names no member"
        );
        assert_eq!(
            within("method App\\Support\\Money::format"),
            vec![
                "app/Support/Invoker.php:13 Typed".to_owned(),
                "app/Support/Invoker.php:14 Typed".to_owned(),
                format!("{PROFILE}:7 Typed"),
            ],
            "a first-class callable invokes the method it was made from"
        );
    }

    #[test]
    fn templates_are_view_targets_reached_where_they_render() {
        let rendered = |target: &str| {
            let request = Request {
                targets: vec![target.parse().unwrap()],
                within: Vec::new(),
            };
            return index()
                .uses(&request)
                .uses
                .into_iter()
                .map(|found| return format!("{}:{} {:?}", found.path, found.line, found.resolution))
                .collect::<Vec<_>>();
        };
        assert_eq!(
            rendered("view partials.post"),
            vec![format!("{PROFILE}:11 Typed")],
            "@include renders the partial"
        );
        assert_eq!(
            rendered("view profile"),
            vec![format!("{CONTROLLER}:11 Typed")],
            "view('profile') renders the template"
        );
        assert_eq!(
            rendered("view components.alert"),
            vec![
                "app/View/Components/Alert.php:21 Typed".to_owned(),
                format!("{PROFILE}:5 Typed"),
                "resources/views/stamped.blade.php:2 Typed".to_owned(),
            ],
            "render() makes the view and <x-alert> renders it through the class"
        );
    }

    #[test]
    fn a_changed_template_is_a_member_whose_renderers_are_consumers() {
        let answer = index().answer(&Query {
            changes: vec![FileChange {
                path: "resources/views/partials/post.blade.php".to_owned(),
                changed: Changed::Whole,
            }],
            request: Request::default(),
            depth: 2,
        });
        let changed: Vec<String> = answer
            .tree
            .changed
            .iter()
            .map(|member| return member.target.to_string())
            .collect();
        assert_eq!(changed, vec!["view partials.post".to_owned()]);
        let consumers: Vec<(u32, String, Option<String>)> = answer
            .tree
            .consumers
            .iter()
            .map(|consumer| {
                return (
                    consumer.depth,
                    consumer.path.clone(),
                    consumer.member.clone(),
                );
            })
            .collect();
        assert_eq!(
            consumers,
            vec![
                (1, PROFILE.to_owned(), Some("view profile".to_owned())),
                (
                    2,
                    CONTROLLER.to_owned(),
                    Some("method App\\Http\\Controllers\\ProfileController::show".to_owned())
                ),
            ],
            "the search continues from the including template to the code that renders it"
        );
    }

    #[test]
    fn anonymous_classes_are_targets_named_by_file_and_line() {
        const POLL: &str = "resources/views/components/⚡poll.blade.php";
        let vote = format!("method {{anonymous-class:{POLL}:6:1}}::vote");
        assert_eq!(
            typed(&vote),
            at(POLL, &[17]),
            "wire:click reaches the single-file component's method"
        );
        let answer = index().answer(&Query {
            changes: vec![FileChange {
                path: POLL.to_owned(),
                changed: Changed::Parts {
                    ranges: vec![(11, 11)],
                    deletions: Vec::new(),
                },
            }],
            request: Request::default(),
            depth: 1,
        });
        let changed: Vec<String> = answer
            .tree
            .changed
            .iter()
            .map(|member| return member.target.to_string())
            .collect();
        assert_eq!(
            changed,
            vec!["view components.⚡poll".to_owned(), vote],
            "a change inside the class portion changes its method and the template"
        );
    }
}
