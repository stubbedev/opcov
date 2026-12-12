#[cfg(test)]
mod handed {
    use std::collections::BTreeMap;
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Always, Branch, Index, Outcomes, Project, Sites, Test};

    const PROVIDER: &str = "app/Providers/HandedServiceProvider.php";
    const SHELVED: &str = "app/Services/Shelved.php";
    const LISTENER: &str = "app/Listeners/TypesListener.php";
    const ELEMENT: &str = "$type?->value";

    type Asked<'a> = (&'a str, &'a str);

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/handed");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX
            .get_or_init(|| return Index::build(&Project::open(&root()).unwrap()).unwrap());
    }

    fn branch(source: &str, (after, operand): Asked<'_>) -> Branch {
        let start = source.find(after).unwrap();
        let at = start.saturating_add(source.get(start..).unwrap().find(operand).unwrap());
        let start = u32::try_from(at).unwrap();
        return Branch {
            start,
            end: start.saturating_add(u32::try_from(operand.len()).unwrap()),
            test: Test::Nullsafe,
        };
    }

    fn label((after, operand): Asked<'_>) -> String {
        return format!("{after} {operand}");
    }

    fn decided(path: &str, asked: &[Asked<'_>]) -> BTreeMap<String, Option<Always>> {
        let source = std::fs::read_to_string(root().join(path)).unwrap();
        let branches: Vec<Branch> = asked
            .iter()
            .map(|&asked| return branch(&source, asked))
            .collect();
        let sites = Sites {
            branches: branches.iter().copied().collect(),
            ..Sites::default()
        };
        let Outcomes::Analysed {
            branches: found, ..
        } = index().outcomes(path, &sites).unwrap()
        else {
            panic!("{path} is indexed");
        };
        let found: BTreeMap<Branch, Always> = found
            .into_iter()
            .map(|decided| return (decided.branch, decided.always))
            .collect();
        return asked
            .iter()
            .zip(branches)
            .map(|(&asked, branch)| return (label(asked), found.get(&branch).copied()))
            .collect();
    }

    fn unproven(asked: &[Asked<'_>]) -> BTreeMap<String, Option<Always>> {
        return asked
            .iter()
            .map(|&asked| return (label(asked), None))
            .collect();
    }

    #[test]
    fn what_the_container_hands_a_factory_or_a_consumer_proves_nothing_about_null() {
        let provider = [
            ("extend('types'", "$types?->push(CleanType::SHARED)"),
            (
                "resolving('types'",
                "$types?->each(fn ($type) => $type?->value)",
            ),
            ("bind('shelved'", "$app?->make(Shelved::class)"),
        ];
        let shelved = [("function held(", "$this->types?->each(fn ($type) => $type)")];
        assert_eq!(
            decided(PROVIDER, &provider)
                .into_iter()
                .chain(decided(SHELVED, &shelved))
                .collect::<BTreeMap<_, _>>(),
            unproven(&[provider.as_slice(), shelved.as_slice()].concat()),
            "the extender, resolving and factory closures receive what the container passes them, and Shelved \
             what the contextual binding gives only when the container builds it, so beyond their native types \
             they are as unchecked as a docblock's"
        );
    }

    #[test]
    fn a_vendor_callback_proves_nothing_about_the_elements_of_the_collection_it_is_handed() {
        let provider = [
            ("extend('types'", ELEMENT),
            ("resolving('types'", ELEMENT),
            ("listen('types', function", ELEMENT),
        ];
        let listener = [("function handle(", ELEMENT)];
        let shelved = [("function walked(", ELEMENT), ("function given(", ELEMENT)];
        assert_eq!(
            decided(PROVIDER, &provider)
                .into_iter()
                .chain(decided(LISTENER, &listener))
                .chain(decided(SHELVED, &shelved))
                .collect::<BTreeMap<_, _>>(),
            unproven(&[provider.as_slice(), listener.as_slice(), shelved.as_slice()].concat()),
            "a listener's or container callback's collection comes from vendor code, and its element types from a \
             docblock or a binding at most"
        );
    }
}
