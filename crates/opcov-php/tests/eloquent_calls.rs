#[cfg(test)]
mod eloquent_calls {
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/eloquent_calls");
            return Index::build(&Project::open(&root).unwrap()).unwrap();
        });
    }

    fn uses(targets: &[&str]) -> Vec<String> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec!["app/Uses".to_owned()],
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

    fn in_file(found: &[String], path: &str) -> Vec<String> {
        return found
            .iter()
            .filter(|found| return found.starts_with(path))
            .cloned()
            .collect();
    }

    #[test]
    fn reading_writing_and_filling_an_attribute_calls_its_accessor_mutator_and_cast() {
        let found = uses(&[
            "method App\\Models\\Post::getTitleAttribute",
            "method App\\Models\\Post::setTitleAttribute",
            "method App\\Models\\Post::summary",
            "method App\\Casts\\MoneyCast::get",
            "method App\\Casts\\MoneyCast::set",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Attributes.php:1"),
            [
                "app/Uses/Attributes.php:11 method App\\Models\\Post::getTitleAttribute Typed",
                "app/Uses/Attributes.php:12 method App\\Models\\Post::setTitleAttribute Typed",
                "app/Uses/Attributes.php:13 method App\\Models\\Post::summary Typed",
                "app/Uses/Attributes.php:14 method App\\Casts\\MoneyCast::get Typed",
                "app/Uses/Attributes.php:15 method App\\Casts\\MoneyCast::set Typed",
                "app/Uses/Attributes.php:16 method App\\Models\\Post::setTitleAttribute Typed",
                "app/Uses/Attributes.php:17 method App\\Casts\\MoneyCast::set Typed",
                "app/Uses/Attributes.php:18 method App\\Models\\Post::setTitleAttribute Typed",
            ],
            "a read reaches the get mutator and the Attribute method, a write and fill(), create() and setAttribute() keys reach the set mutator and the caster; a differently named key and unset() reach nothing"
        );
    }

    #[test]
    fn serialising_a_model_calls_appended_accessors_and_its_to_array() {
        let found = uses(&[
            "method App\\Models\\Post::getTitleAttribute",
            "method App\\Models\\Post::summary",
            "method App\\Casts\\MoneyCast::get",
            "method App\\Models\\Post::toArray",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Attributes.php:2"),
            [
                "app/Uses/Attributes.php:24 method App\\Casts\\MoneyCast::get ByName",
                "app/Uses/Attributes.php:24 method App\\Models\\Post::getTitleAttribute ByName",
                "app/Uses/Attributes.php:24 method App\\Models\\Post::summary Typed",
                "app/Uses/Attributes.php:24 method App\\Models\\Post::toArray Typed",
                "app/Uses/Attributes.php:25 method App\\Casts\\MoneyCast::get ByName",
                "app/Uses/Attributes.php:25 method App\\Models\\Post::getTitleAttribute ByName",
                "app/Uses/Attributes.php:25 method App\\Models\\Post::summary Typed",
                "app/Uses/Attributes.php:25 method App\\Models\\Post::toArray Typed",
            ],
            "toArray() and json_encode() call the appended accessor and the toArray override; mutated and cast attributes depend on which columns were loaded"
        );
    }

    #[test]
    fn relation_properties_and_relation_strings_call_the_relation_on_each_step_model() {
        let found = uses(&[
            "method App\\Models\\Post::comments",
            "method App\\Models\\Post::author",
            "method App\\Models\\Author::posts",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Relations.php"),
            [
                "app/Uses/Relations.php:12 method App\\Models\\Post::comments Typed",
                "app/Uses/Relations.php:13 method App\\Models\\Post::comments Typed",
                "app/Uses/Relations.php:14 method App\\Models\\Author::posts Typed",
                "app/Uses/Relations.php:14 method App\\Models\\Post::author Typed",
                "app/Uses/Relations.php:15 method App\\Models\\Post::comments Typed",
                "app/Uses/Relations.php:16 method App\\Models\\Author::posts Typed",
                "app/Uses/Relations.php:16 method App\\Models\\Post::comments Typed",
                "app/Uses/Relations.php:17 method App\\Models\\Post::author Typed",
                "app/Uses/Relations.php:18 method App\\Models\\Post::author Unresolved(Name)",
                "app/Uses/Relations.php:18 method App\\Models\\Post::comments Unresolved(Name)",
                "app/Uses/Relations.php:19 method App\\Models\\Post::comments Typed",
            ],
            "a property read, with(), a nested 'a.b' key with a closure, whereHas(), withCount() with an alias on a relation query, load() with columns and an unknown load() each reach the named relation of the model at that step"
        );
    }

    #[test]
    fn first_use_and_every_instance_run_boot_and_initialize_methods() {
        let found = uses(&[
            "method App\\Models\\Post::booted",
            "method App\\Models\\Sluggable::bootSluggable",
            "method App\\Models\\Sluggable::initializeSluggable",
        ]);
        let booted: Vec<String> = in_file(&found, "app/Uses/Lifecycle.php")
            .into_iter()
            .filter(|found| return found.contains("Post::booted"))
            .collect();
        assert_eq!(
            booted,
            [
                "app/Uses/Lifecycle.php:13 method App\\Models\\Post::booted Typed",
                "app/Uses/Lifecycle.php:14 method App\\Models\\Post::booted Typed",
                "app/Uses/Lifecycle.php:18 method App\\Models\\Post::booted Typed",
                "app/Uses/Lifecycle.php:19 method App\\Models\\Post::booted Typed",
            ],
            "new, a static call and fetching the model through a relation boot it; other models do not"
        );
        assert_eq!(
            found
                .iter()
                .filter(|found| return found.contains("bootSluggable"))
                .count(),
            found
                .iter()
                .filter(|found| return found.contains("initializeSluggable"))
                .count(),
            "the trait's boot and initialize methods run wherever the using model is instantiated"
        );
    }

    #[test]
    fn global_scopes_apply_to_every_query_of_the_scoped_model() {
        let found = uses(&[
            "method App\\Scopes\\PublishedScope::apply",
            "method App\\Scopes\\VisibleScope::apply",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Lifecycle.php"),
            [
                "app/Uses/Lifecycle.php:18 method App\\Scopes\\PublishedScope::apply Typed",
                "app/Uses/Lifecycle.php:18 method App\\Scopes\\VisibleScope::apply Typed",
                "app/Uses/Lifecycle.php:19 method App\\Scopes\\PublishedScope::apply Typed",
                "app/Uses/Lifecycle.php:19 method App\\Scopes\\VisibleScope::apply Typed",
            ],
            "#[ScopedBy] and addGlobalScope() in booted() apply when a relation fetches the model and when its query runs, not when it is only built"
        );
    }

    #[test]
    fn model_events_reach_retrieved_touched_parents_and_external_registrations() {
        let found = uses(&[
            "method App\\Observers\\CommentObserver::retrieved",
            "method App\\Models\\Comment::post",
            "method App\\Observers\\PostObserver::updated",
            "method App\\Providers\\AppServiceProvider::boot",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Lifecycle.php"),
            [
                "app/Uses/Lifecycle.php:15 method App\\Observers\\CommentObserver::retrieved Typed",
                "app/Uses/Lifecycle.php:16 method App\\Models\\Comment::post Typed",
                "app/Uses/Lifecycle.php:16 method App\\Observers\\PostObserver::updated Typed",
                "app/Uses/Lifecycle.php:17 method App\\Providers\\AppServiceProvider::boot Typed",
            ],
            "fetching fires retrieved, saving a model with $touches calls the touched relation and fires the parent's update events, and Author::creating(fn) in a provider fires on Author::create()"
        );
    }

    #[test]
    fn factories_type_the_model_factory_and_run_definition_and_configure() {
        let found = uses(&[
            "method Database\\Factories\\PostFactory::definition",
            "method Database\\Factories\\PostFactory::configure",
            "method Database\\Factories\\PostFactory::drafted",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Factories.php"),
            [
                "app/Uses/Factories.php:11 method Database\\Factories\\PostFactory::configure Typed",
                "app/Uses/Factories.php:11 method Database\\Factories\\PostFactory::definition Typed",
                "app/Uses/Factories.php:11 method Database\\Factories\\PostFactory::drafted Typed",
            ],
            "Post::factory() resolves PostFactory by convention, types its states and reaches definition() and configure()"
        );
    }

    #[test]
    fn model_prune_runs_prunable_and_pruning() {
        let found = uses(&[
            "method App\\Models\\Post::prunable",
            "method App\\Models\\Post::pruning",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Prune.php"),
            [
                "app/Uses/Prune.php:11 method App\\Models\\Post::prunable Typed",
                "app/Uses/Prune.php:11 method App\\Models\\Post::pruning Typed",
            ],
            "the model:prune command calls prunable() and, for Prunable models, pruning()"
        );
    }

    #[test]
    fn event_service_provider_observers_register_like_observe() {
        let found = uses(&[
            "method App\\Observers\\CommentObserver::created",
            "method App\\Observers\\PostObserver::updated",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Lifecycle.php"),
            [
                "app/Uses/Lifecycle.php:16 method App\\Observers\\CommentObserver::created Typed",
                "app/Uses/Lifecycle.php:16 method App\\Observers\\PostObserver::updated Typed",
            ],
            "a list and a single class in $observers both register the observer's event methods on the model"
        );
    }

    #[test]
    fn casts_method_bodies_and_attribute_getter_closures_type_the_attributes() {
        let found = uses(&[
            "method App\\Values\\Tone::label",
            "method Illuminate\\Support\\Collection::toArray",
            "method App\\Values\\Badge::shine",
            "method App\\Casts\\MoneyCast::get",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Typed.php"),
            [
                "app/Uses/Typed.php:11 method App\\Values\\Tone::label Typed",
                "app/Uses/Typed.php:12 method App\\Values\\Tone::label Typed",
                "app/Uses/Typed.php:13 method Illuminate\\Support\\Collection::toArray Typed",
                "app/Uses/Typed.php:14 method App\\Values\\Badge::shine Typed",
                "app/Uses/Typed.php:15 method App\\Values\\Badge::shine Typed",
                "app/Uses/Typed.php:16 method App\\Casts\\MoneyCast::get Typed",
            ],
            "casts() evaluates AsEnumCollection::of() and a class.':'.class concatenation, overrides $casts for the same key, AsCollection::using() through its is_array() guard, which the class-string argument decides, and both a declared and an inferred getter closure type an Attribute"
        );
    }

    #[test]
    fn unknown_keys_collections_derived_names_morph_maps_and_factory_relations() {
        let found = uses(&[
            "method App\\Models\\Post::setTitleAttribute",
            "method App\\Models\\Post::summary",
            "method App\\Models\\Post::toArray",
            "method App\\Models\\Comment::post",
            "method App\\Models\\Post::comments",
            "method App\\Models\\Post::author",
            "method App\\Models\\Comment::registerThings",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/More.php"),
            [
                "app/Uses/More.php:12 method App\\Models\\Post::setTitleAttribute Unresolved(Name)",
                "app/Uses/More.php:12 method App\\Models\\Post::summary Unresolved(Name)",
                "app/Uses/More.php:13 method App\\Models\\Post::summary Typed",
                "app/Uses/More.php:13 method App\\Models\\Post::toArray Typed",
                "app/Uses/More.php:14 method App\\Models\\Comment::post Typed",
                "app/Uses/More.php:14 method App\\Models\\Comment::registerThings Typed",
                "app/Uses/More.php:15 method App\\Models\\Comment::post Typed",
                "app/Uses/More.php:15 method App\\Models\\Comment::registerThings Typed",
                "app/Uses/More.php:15 method App\\Models\\Post::comments Typed",
                "app/Uses/More.php:16 method App\\Models\\Comment::registerThings Typed",
                "app/Uses/More.php:16 method App\\Models\\Post::comments Typed",
                "app/Uses/More.php:17 method App\\Models\\Post::author Typed",
            ],
            "fill() with unknown keys reaches every mutator by name, a collection's toArray() serialises its models, whereBelongsTo() derives the relation from the related model, loadMorph() follows its morph map, a factory's hasComments() and has(..., 'author') name relations, and a #[Boot] method runs on instantiation, and the factory returned by a magic hasX() call keeps its type"
        );
    }

    #[test]
    fn a_relation_without_generics_is_still_called_by_its_property() {
        let found = uses(&[
            "method App\\Models\\Comment::editor",
            "method App\\Models\\Author::posts",
        ]);
        assert_eq!(
            in_file(&found, "app/Uses/Untyped.php"),
            [
                "app/Uses/Untyped.php:11 method App\\Models\\Comment::editor Typed",
                "app/Uses/Untyped.php:12 method App\\Models\\Author::posts Typed",
                "app/Uses/Untyped.php:12 method App\\Models\\Comment::editor Typed",
                "app/Uses/Untyped.php:13 method App\\Models\\Author::posts Typed",
                "app/Uses/Untyped.php:13 method App\\Models\\Comment::editor Typed",
                "app/Uses/Untyped.php:14 method App\\Models\\Author::posts Typed",
                "app/Uses/Untyped.php:14 method App\\Models\\Comment::editor Typed",
            ],
            "a relation declared as a bare BelongsTo is typed from its body's belongsTo(Author::class), so nested strings, chained calls and property reads through it reach the related model"
        );
    }

    #[test]
    fn only_files_that_can_reach_the_model_are_analysed_for_its_implicit_calls() {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/eloquent_calls");
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request = Request {
            targets: vec![
                "method App\\Models\\Post::getTitleAttribute"
                    .parse()
                    .unwrap(),
            ],
            within: vec!["app/Uses".to_owned()],
        };
        assert_eq!(
            index.uses(&request).analysed,
            6,
            "of the eight use files, the two that reference neither Post nor a class that yields it (a related model, its factory) are not analysed"
        );
    }
}
