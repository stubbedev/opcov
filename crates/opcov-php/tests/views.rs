#[cfg(test)]
mod views {
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Refresh, Request};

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
        let request = Request {
            targets: vec![target.parse().unwrap()],
            within: Vec::new(),
        };
        return index()
            .uses(&request)
            .uses
            .into_iter()
            .filter(|found| return found.resolution == opcov_php::Resolution::Typed)
            .map(|found| return format!("{}:{}", found.path, found.line))
            .collect();
    }

    fn by_name(target: &str) -> Vec<String> {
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
            8,
            "templates under resources/views and the shop namespace"
        );
        assert_eq!(index().unresolved(), Vec::new(), "every template compiles");
    }

    #[test]
    fn uses_in_templates_report_the_template_line() {
        assert_eq!(
            by_name("method App\\Models\\Post::title"),
            vec![format!("{CART}:2 ByName")],
            "a namespaced view nobody renders with data keeps an untyped receiver"
        );
    }

    #[test]
    fn view_data_types_the_template_variables() {
        assert_eq!(
            typed("method App\\Models\\Post::title"),
            at(PROFILE, &[4]),
            "view('profile', ['post' => $post]) types $post in the template"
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
            at(PROFILE, &[5]),
            "<x-alert> resolves the component through the container"
        );
        assert_eq!(
            typed("method App\\View\\Components\\Alert::render"),
            at(PROFILE, &[5]),
            "resolveView() calls render()"
        );
    }

    #[test]
    fn custom_directives_compile_through_their_handler() {
        assert_eq!(
            typed("method App\\Support\\Money::format"),
            at(PROFILE, &[7]),
            "@money expands to the PHP its handler returns"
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
            [at(CONTROLLER, &[11]), at(PROFILE, &[1])].concat(),
            "View::composer('layouts.*') runs for views that extend a layout"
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
        assert!(
            all("method App\\Livewire\\Counter::mount").contains(&format!("{PROFILE}:10 ByName")),
            "@livewire($widget) may mount any component"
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
}
