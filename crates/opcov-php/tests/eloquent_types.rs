#[cfg(test)]
mod eloquent_types {
    use std::path::Path;
    use std::sync::OnceLock;

    use opcov_php::{Index, Project, Request};

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| {
            let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/eloquent");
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
            .map(|found| return format!("{} {} {:?}", found.line, found.target, found.resolution))
            .collect();
    }

    #[test]
    fn a_model_attribute_cast_to_an_enum_names_its_enum_and_cases() {
        assert_eq!(
            index().property_enum("App\\Models\\Post", "status"),
            Some(("App\\Values\\Status".to_owned(), vec!["draft".to_owned()])),
            "the cast on `status` types the attribute as App\\Values\\Status"
        );
        assert_eq!(
            index().enum_cases("App\\Values\\Status"),
            Some(vec!["draft".to_owned()]),
            "the enum names its cases"
        );
        assert_eq!(
            index().property_enum("App\\Models\\Post", "missing"),
            None,
            "an attribute no cast types is no enum"
        );
    }

    #[test]
    fn every_way_laravel_picks_a_builder_types_the_models_queries() {
        let found = uses(&[
            "method App\\Models\\PostBuilder::published",
            "method App\\Models\\CommentBuilder::approved",
            "method App\\Models\\TagBuilder::popular",
            "method App\\Models\\AuthorBuilder::active",
        ]);
        assert_eq!(
            found,
            [
                "16 method App\\Models\\PostBuilder::published Typed",
                "17 method App\\Models\\CommentBuilder::approved Typed",
                "18 method App\\Models\\TagBuilder::popular Typed",
                "19 method App\\Models\\AuthorBuilder::active Typed",
            ],
            "#[UseEloquentBuilder], static $builder, @use HasBuilder<B> and a newEloquentBuilder override each pick the builder"
        );
    }

    #[test]
    fn every_way_laravel_picks_a_collection_types_queries_relations_and_static_reads() {
        let found = uses(&[
            "method App\\Models\\PostCollection::featured",
            "method App\\Models\\CommentCollection::pending",
            "method App\\Models\\TagCollection::trending",
            "method App\\Models\\AuthorCollection::ranked",
        ]);
        assert_eq!(
            found,
            [
                "24 method App\\Models\\PostCollection::featured Typed",
                "25 method App\\Models\\PostCollection::featured Typed",
                "26 method App\\Models\\CommentCollection::pending Typed",
                "27 method App\\Models\\CommentCollection::pending Typed",
                "28 method App\\Models\\TagCollection::trending Typed",
                "29 method App\\Models\\AuthorCollection::ranked Typed",
                "56 method App\\Models\\CommentCollection::pending Typed",
            ],
            "#[CollectedBy], static $collectionClass, @use HasCollection<C> and a newCollection override type a builder's get, Model::all, a to-many relation property and a relation's get"
        );
    }

    #[test]
    fn a_cast_types_the_attribute_read_as_laravel_returns_it() {
        let found = uses(&[
            "method Carbon\\Carbon::format",
            "method Carbon\\CarbonImmutable::format",
            "method App\\Values\\Status::label",
            "method Illuminate\\Support\\Collection::sort",
            "method App\\Values\\Label::tone",
            "method App\\Values\\Money::cents",
            "method App\\Values\\Address::city",
            "method App\\Values\\Secret::hash",
        ]);
        assert_eq!(
            found,
            [
                "34 method Carbon\\Carbon::format Typed",
                "35 method Carbon\\CarbonImmutable::format Typed",
                "36 method Carbon\\Carbon::format Typed",
                "37 method Carbon\\Carbon::format Typed",
                "38 method App\\Values\\Status::label Typed",
                "39 method Illuminate\\Support\\Collection::sort Typed",
                "40 method App\\Values\\Label::tone Typed",
                "41 method App\\Values\\Money::cents Typed",
                "42 method App\\Values\\Address::city Typed",
                "46 method App\\Values\\Secret::hash Unresolved(Receiver)",
                "48 method Carbon\\Carbon::format Unresolved(Receiver)",
                "48 method Carbon\\CarbonImmutable::format Unresolved(Receiver)",
                "49 method Carbon\\Carbon::format Typed",
                "54 method Carbon\\CarbonImmutable::format Typed",
                "55 method Carbon\\CarbonImmutable::format Typed",
                "57 method App\\Values\\Status::label Unresolved(Receiver)",
            ],
            "datetime, immutable_datetime, date, the timestamps, an enum, AsCollection, AsEnumCollection with its enum, a cast class and a Castable type the read; an evaluated casts() method types its keys; an inbound cast and disabled timestamps stay untyped; a subclass's $casts replaces its parent's"
        );
    }

    #[test]
    fn an_accessor_wins_over_a_cast_and_a_property_docblock_wins_over_both() {
        let found = uses(&[
            "method App\\Values\\Headline::shout",
            "method App\\Values\\Slug::value",
            "method App\\Values\\Excerpt::text",
        ]);
        assert_eq!(
            found,
            [
                "43 method App\\Values\\Headline::shout Typed",
                "44 method App\\Values\\Slug::value Typed",
                "45 method App\\Values\\Excerpt::text Typed",
                "47 method App\\Values\\Headline::shout Typed",
            ],
            "getXAttribute beats the string cast, Attribute<TGet> types the read, an Attribute without a docblock is typed by its getter closure, and @property beats the enum cast"
        );
    }
}
