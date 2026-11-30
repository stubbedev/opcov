use std::collections::{BTreeMap, BTreeSet};
use std::path::{Path, PathBuf};

use opcov_core::report::{PathBase, SourcePath};
use opcov_php::{Index, Iteration, Iterations, Project, ProjectError};

use crate::failure::Failure;
use crate::{gate, index, serve};

pub(crate) type Files = BTreeMap<String, BTreeSet<u32>>;
pub(crate) type Answers = BTreeMap<String, Iterations>;
pub(crate) type Typed = BTreeMap<SourcePath, BTreeMap<u32, Iteration>>;

pub(crate) fn answer(index: &Index, files: &Files) -> Result<Answers, Failure> {
    return files
        .iter()
        .map(|(path, offsets)| {
            return index
                .iterations(path, offsets)
                .map(|iterations| return (path.clone(), iterations))
                .map_err(|error| return Failure::failed(error.to_string()));
        })
        .collect();
}

fn project_root(paths: &PathBase, base: &Path) -> Result<PathBuf, Failure> {
    return match paths {
        PathBase::Relative(root) => Ok(PathBuf::from(root.as_str())),
        PathBase::Absolute => gate::canonical(base)?.ok_or_else(|| {
            return Failure::failed(format!(
                "cannot type the changed loops: the base {} does not exist",
                base.display()
            ));
        }),
    };
}

fn local(root: &Path, files: &Files) -> Result<Option<Answers>, Failure> {
    let project = match Project::open(root) {
        Ok(project) => project,
        Err(ProjectError::NotComposer { .. }) => return Ok(None),
        Err(error) => {
            return Err(Failure::failed(format!(
                "cannot type the changed loops in {}: {error}",
                root.display()
            )));
        }
    };
    let index = index::build(&project)?;
    return answer(&index, files).map(Some);
}

pub(crate) fn resolve(
    paths: &PathBase,
    base: &Path,
    wanted: BTreeMap<SourcePath, BTreeSet<u32>>,
) -> Result<Typed, Failure> {
    if wanted.is_empty() {
        return Ok(Typed::new());
    }
    let root = project_root(paths, base)?;
    let mut named: BTreeMap<String, SourcePath> = BTreeMap::new();
    let mut files = Files::new();
    for (path, offsets) in wanted {
        let disk = paths.disk_path(&path);
        let Ok(relative) = disk.strip_prefix(&root) else {
            continue;
        };
        let relative = relative.to_string_lossy().into_owned();
        files.insert(relative.clone(), offsets);
        named.insert(relative, path);
    }
    if files.is_empty() {
        return Ok(Typed::new());
    }
    let answers = match serve::iterations(&root, &files)? {
        Some(answers) => answers,
        None => match local(&root, &files)? {
            Some(answers) => answers,
            None => return Ok(Typed::new()),
        },
    };
    return Ok(answers
        .into_iter()
        .filter_map(|(relative, iterations)| {
            let Iterations::Analysed { loops } = iterations else {
                return None;
            };
            let loops = loops
                .into_iter()
                .map(|typed| return (typed.offset, typed.iteration))
                .collect();
            return named.remove(&relative).map(|path| return (path, loops));
        })
        .collect());
}
