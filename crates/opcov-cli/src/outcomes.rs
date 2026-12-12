use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

use opcov_core::report::{PathBase, SourcePath};
use opcov_php::{Always, Branch, Index, Iteration, Outcomes, Project, ProjectError, Sites};

use crate::failure::Failure;
use crate::{gate, index, serve};

pub(crate) type Files = BTreeMap<String, Sites>;
pub(crate) type Answers = BTreeMap<String, Outcomes>;
pub(crate) type Wanted = BTreeMap<SourcePath, Sites>;

#[derive(Debug, Default)]
pub(crate) struct Answered {
    pub(crate) loops: BTreeMap<u32, Iteration>,
    pub(crate) matches: BTreeMap<u32, String>,
    pub(crate) branches: BTreeMap<Branch, (Always, String)>,
    pub(crate) ends: BTreeMap<u32, String>,
}

#[derive(Debug, Default)]
pub(crate) struct Typed(BTreeMap<SourcePath, Answered>);

impl Typed {
    pub(crate) fn file(&self, path: &SourcePath) -> Option<&Answered> {
        return self.0.get(path);
    }
}

pub(crate) fn answer(index: &Index, files: &Files) -> Result<Answers, Failure> {
    return files
        .iter()
        .map(|(path, sites)| {
            return index
                .outcomes(path, sites)
                .map(|outcomes| return (path.clone(), outcomes))
                .map_err(|error| return Failure::failed(error.to_string()));
        })
        .collect();
}

fn project_root(paths: &PathBase, base: &Path) -> Result<PathBuf, Failure> {
    return match paths {
        PathBase::Relative(root) => Ok(PathBuf::from(root.as_str())),
        PathBase::Absolute => gate::canonical(base)?.ok_or_else(|| {
            return Failure::failed(format!(
                "cannot type the changed outcomes: the base {} does not exist",
                base.display()
            ));
        }),
    };
}

fn open(root: &Path) -> Result<Option<Project>, Failure> {
    return match Project::open(root) {
        Ok(project) => Ok(Some(project)),
        Err(ProjectError::NotComposer { .. }) => Ok(None),
        Err(error) => Err(Failure::failed(format!(
            "cannot type the changed outcomes in {}: {error}",
            root.display()
        ))),
    };
}

fn relative(paths: &PathBase, root: &Path, path: &SourcePath) -> Option<String> {
    let disk = paths.disk_path(path);
    let relative = disk.strip_prefix(root).ok()?;
    return Some(relative.to_string_lossy().into_owned());
}

pub(crate) fn resolve(paths: &PathBase, base: &Path, wanted: Wanted) -> Result<Typed, Failure> {
    if wanted.is_empty() {
        return Ok(Typed::default());
    }
    let root = project_root(paths, base)?;
    let mut named: BTreeMap<String, SourcePath> = BTreeMap::new();
    let mut files = Files::new();
    for (path, sites) in wanted {
        let Some(relative) = relative(paths, &root, &path) else {
            continue;
        };
        files.insert(relative.clone(), sites);
        named.insert(relative, path);
    }
    if files.is_empty() {
        return Ok(Typed::default());
    }
    let answers = if let Some(answers) = serve::outcomes(&root, &files)? {
        answers
    } else {
        let Some(project) = open(&root)? else {
            return Ok(Typed::default());
        };
        answer(&index::build(&project)?, &files)?
    };
    let mut typed = Typed::default();
    for (relative, outcomes) in answers {
        let Outcomes::Analysed {
            loops,
            matches,
            branches,
            ends,
        } = outcomes
        else {
            continue;
        };
        let Some(path) = named.remove(&relative) else {
            continue;
        };
        let proven = |found: Vec<opcov_php::Impossible>| {
            return found
                .into_iter()
                .map(|impossible| return (impossible.offset, impossible.r#type))
                .collect();
        };
        typed.0.insert(
            path,
            Answered {
                loops: loops
                    .into_iter()
                    .map(|typed| return (typed.offset, typed.iteration))
                    .collect(),
                matches: proven(matches),
                branches: branches
                    .into_iter()
                    .map(|decided| return (decided.branch, (decided.always, decided.r#type)))
                    .collect(),
                ends: proven(ends),
            },
        );
    }
    return Ok(typed);
}
