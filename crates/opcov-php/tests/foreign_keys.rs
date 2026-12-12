#[cfg(test)]
mod foreign_keys {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Index, Iteration, Iterations, Project};

    const EXPORTER: &str = "app/Jobs/Exporter.php";

    fn root() -> &'static Path {
        static ROOT: OnceLock<PathBuf> = OnceLock::new();
        return ROOT.get_or_init(|| {
            return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/foreign_keys");
        });
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX.get_or_init(|| return Index::build(&Project::open(root()).unwrap()).unwrap());
    }

    fn offset(source: &str, target: &str) -> u32 {
        let end = source.find(&format!(" as {target})")).unwrap();
        let start = source.get(..end).unwrap().rfind("foreach (").unwrap();
        return u32::try_from(start).unwrap();
    }

    fn iterations(targets: &[&str]) -> BTreeMap<String, Iteration> {
        let source = std::fs::read_to_string(root().join(EXPORTER)).unwrap();
        let offsets: BTreeSet<u32> = targets
            .iter()
            .map(|target| return offset(&source, target))
            .collect();
        let Iterations::Analysed { loops } = index().iterations(EXPORTER, &offsets).unwrap() else {
            panic!("{EXPORTER} is indexed");
        };
        let typed: BTreeMap<u32, Iteration> = loops
            .into_iter()
            .map(|typed| return (typed.offset, typed.iteration))
            .collect();
        return targets
            .iter()
            .map(|target| {
                return (
                    (*target).to_owned(),
                    typed[&offset(&source, target)].clone(),
                );
            })
            .collect();
    }

    #[test]
    fn a_query_on_the_rows_a_foreign_key_of_the_chunk_points_at_is_held() {
        let targets = [
            "$client",
            "$owner",
            "$renamedOwner",
            "$batch",
            "$region",
            "$anyTeam",
            "$category",
            "$person",
            "$provenanceFile",
            "$folder",
            "$user",
            "$misread",
            "$reviewer",
            "$group",
            "$fixed",
        ];
        let found = iterations(&targets);
        let proven: Vec<&str> = targets
            .iter()
            .copied()
            .filter(|target| return !matches!(found[*target], Iteration::MaybeEmpty { .. }))
            .collect();
        assert_eq!(
            proven,
            Vec::<&str>::new(),
            "whether a whereIn over ids plucked from a non-empty chunk finds a row is a fact about the data, not a \
             type, so every such loop is held whatever the schema says"
        );
    }
}
