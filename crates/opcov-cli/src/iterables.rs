use std::collections::{BTreeMap, BTreeSet};
use std::path::{Path, PathBuf};

use opcov_core::report::{PathBase, SourcePath};
use opcov_php::{Index, Iteration, Iterations, Project, ProjectError};

use crate::failure::Failure;
use crate::{gate, index, serve};

pub(crate) type Files = BTreeMap<String, BTreeSet<u32>>;
pub(crate) type Answers = BTreeMap<String, Iterations>;
pub(crate) type EnumAnswers = BTreeMap<String, EnumAnswer>;
pub(crate) type EnumAnswer = BTreeMap<u32, Option<(String, Vec<String>)>>;
pub(crate) type EnumQuestions = BTreeMap<u32, (String, String)>;

#[derive(Default)]
pub(crate) struct Wanted {
    pub(crate) loops: BTreeMap<SourcePath, BTreeSet<u32>>,
    pub(crate) enums: BTreeMap<SourcePath, EnumQuestions>,
    pub(crate) cases: BTreeSet<String>,
}

#[derive(Default)]
pub(crate) struct Typed {
    loops: BTreeMap<SourcePath, BTreeMap<u32, Iteration>>,
    enums: BTreeMap<SourcePath, EnumAnswer>,
    cases: BTreeMap<String, Vec<String>>,
}

impl Typed {
    pub(crate) fn loops(&self, path: &SourcePath) -> Option<&BTreeMap<u32, Iteration>> {
        return self.loops.get(path);
    }

    pub(crate) fn enums(&self, path: &SourcePath) -> Option<&EnumAnswer> {
        return self.enums.get(path);
    }

    pub(crate) const fn cases(&self) -> &BTreeMap<String, Vec<String>> {
        return &self.cases;
    }
}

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

fn enums(index: &Index, wanted: &BTreeMap<String, EnumQuestions>) -> EnumAnswers {
    return wanted
        .iter()
        .map(|(path, questions)| {
            let answers = questions
                .iter()
                .map(|(offset, (class, property))| {
                    return (*offset, index.property_enum(class, property));
                })
                .collect();
            return (path.clone(), answers);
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

fn open(root: &Path) -> Result<Option<Project>, Failure> {
    return match Project::open(root) {
        Ok(project) => Ok(Some(project)),
        Err(ProjectError::NotComposer { .. }) => Ok(None),
        Err(error) => Err(Failure::failed(format!(
            "cannot type the changed loops in {}: {error}",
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
    if wanted.loops.is_empty() && wanted.enums.is_empty() && wanted.cases.is_empty() {
        return Ok(Typed::default());
    }
    let root = project_root(paths, base)?;
    let mut named: BTreeMap<String, SourcePath> = BTreeMap::new();
    let mut files = Files::new();
    for (path, offsets) in wanted.loops {
        let Some(relative) = relative(paths, &root, &path) else {
            continue;
        };
        files.insert(relative.clone(), offsets);
        named.insert(relative, path);
    }
    let mut questions: BTreeMap<String, EnumQuestions> = BTreeMap::new();
    for (path, offsets) in wanted.enums {
        let Some(relative) = relative(paths, &root, &path) else {
            continue;
        };
        questions.insert(relative.clone(), offsets);
        named.entry(relative).or_insert(path);
    }
    if named.is_empty() && wanted.cases.is_empty() {
        return Ok(Typed::default());
    }
    let mut loops = Answers::new();
    let mut resolved = EnumAnswers::new();
    let mut cases = BTreeMap::new();
    if questions.is_empty()
        && wanted.cases.is_empty()
        && let Some(answers) = serve::iterations(&root, &files)?
    {
        loops = answers;
    }
    if loops.is_empty() || !questions.is_empty() {
        let Some(project) = open(&root)? else {
            return Ok(Typed::default());
        };
        let index = index::build(&project)?;
        loops = answer(&index, &files)?;
        resolved = enums(&index, &questions);
        for name in &wanted.cases {
            if let Some(found) = index.enum_cases(name) {
                cases.insert(name.to_ascii_lowercase(), found);
            }
        }
    }
    let mut typed = Typed::default();
    for (relative, iterations) in loops {
        let Iterations::Analysed { loops } = iterations else {
            continue;
        };
        let Some(path) = named.remove(&relative) else {
            continue;
        };
        let answers = loops
            .into_iter()
            .map(|typed| return (typed.offset, typed.iteration))
            .collect();
        typed.loops.insert(path, answers);
    }
    for (relative, answers) in resolved {
        let Some(path) = named.remove(&relative) else {
            continue;
        };
        typed.enums.insert(path, answers);
    }
    typed.cases = cases;
    return Ok(typed);
}
