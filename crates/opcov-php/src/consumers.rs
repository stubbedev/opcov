use std::borrow::Cow;
use std::collections::{BTreeMap, BTreeSet, HashSet};
use std::sync::{Arc, OnceLock};

use aho_corasick::{AhoCorasick, MatchKind};
use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_syntax::cst::Program;
use mago_syntax::walker::Walker;
use rayon::prelude::{IntoParallelIterator, IntoParallelRefIterator, ParallelIterator};

use crate::analysis::with_analysis;
use crate::facts::{FileFacts, Reference, Resolved, Resolver, Sited, TraitCopy};
use crate::hierarchy::Hierarchy;
use crate::index::{Index, Source};
use crate::laravel::Action;
use crate::laravel::testing;
use crate::matching::Matcher;
use crate::members::Lines;
use crate::sites::{Collector, Dynamism, Sites};
use crate::target::{Request, Resolution};
use crate::triggers::Framework;
use crate::triggers::routed;
use crate::types::USING_CLASS;
use crate::views::{Prepared, ViewData, collect_data};

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, serde::Serialize)]
pub struct Use {
    pub path: String,
    pub line: u32,
    pub target: String,
    pub resolution: Resolution,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, serde::Serialize, serde::Deserialize)]
pub struct Untyped {
    pub path: String,
    pub error: String,
}

#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize)]
pub struct Search {
    pub uses: Vec<Use>,
    pub analysed: usize,
    pub untyped: Vec<Untyped>,
}

const fn is_name_byte(byte: u8) -> bool {
    return byte.is_ascii_alphanumeric() || byte == b'_' || byte >= 0x80;
}

fn is_variable(preceding: &[u8]) -> bool {
    let Some(sigil) = preceding.strip_suffix(b"$") else {
        return false;
    };
    return !sigil.trim_ascii_end().ends_with(b"::");
}

struct Bounded {
    start: bool,
    end: bool,
}

pub(crate) struct Mentions(Option<(AhoCorasick, Vec<Bounded>)>);

impl Mentions {
    pub(crate) fn new(needles: &BTreeSet<String>) -> Result<Self, aho_corasick::BuildError> {
        if needles.is_empty() {
            return Ok(Self(None));
        }
        let bounded = needles
            .iter()
            .map(|needle| {
                let bytes = needle.as_bytes();
                return Bounded {
                    start: bytes.first().is_some_and(|byte| return is_name_byte(*byte)),
                    end: bytes.last().is_some_and(|byte| return is_name_byte(*byte)),
                };
            })
            .collect();
        return AhoCorasick::builder()
            .ascii_case_insensitive(true)
            .match_kind(MatchKind::Standard)
            .build(needles)
            .map(|automaton| return Self(Some((automaton, bounded))));
    }

    pub(crate) fn in_source(&self, source: &[u8]) -> bool {
        let Some((automaton, bounded)) = &self.0 else {
            return false;
        };
        return automaton.find_overlapping_iter(source).any(|found| {
            let Some(bounds) = bounded.get(found.pattern().as_usize()) else {
                return false;
            };
            let preceding = source.get(..found.start()).unwrap_or_default();
            let after = source.get(found.end());
            return !(bounds.start
                && (preceding
                    .last()
                    .is_some_and(|byte| return is_name_byte(*byte))
                    || is_variable(preceding)))
                && !(bounds.end && after.is_some_and(|byte| return is_name_byte(*byte)));
        });
    }
}

impl Index {
    fn copies_for(&self, used: &str) -> Vec<TraitCopy> {
        let users = self
            .trait_users
            .get(&used.to_ascii_lowercase())
            .map_or(&[][..], Vec::as_slice);
        return users
            .iter()
            .map(|user| {
                let parent = self
                    .metadata
                    .get_class_like(user.as_bytes())
                    .and_then(|class| return class.direct_parent_class)
                    .and_then(|parent| return self.metadata.get_class_like(parent.as_bytes()))
                    .map(|parent| return parent.original_name.to_string());
                return TraitCopy {
                    user: user.clone(),
                    parent,
                };
            })
            .collect();
    }

    fn resolve_sites(
        &self,
        file: &File,
        program: &Program<'_>,
        names: &ResolvedNames<'_>,
        artifacts: Option<&AnalysisArtifacts>,
        template: Option<&Prepared<'_>>,
    ) -> Sited {
        let hierarchy = Hierarchy(&self.metadata);
        let mut sites = Sites::default();
        Collector {
            names,
            codebase: &self.metadata,
            file,
        }
        .walk_program(program, &mut sites);
        let case = testing::test_case(self, &String::from_utf8_lossy(file.name.as_ref()));
        sites.found.extend(testing::probes(names, program, &case));
        let lines = Lines::of(file.contents.as_ref());
        let mut collected = Sited::default();
        let mut slots: BTreeMap<String, Option<usize>> = BTreeMap::new();
        let mut scopes: BTreeMap<String, usize> = BTreeMap::new();
        for located in &sites.found {
            let line = template.map_or_else(
                || return lines.line(located.offset),
                |template| return template.line(located.offset),
            );
            let class = located
                .class
                .as_deref()
                .or_else(|| return template.and_then(Prepared::this));
            let scope = class.map(|class| {
                return *scopes.entry(class.to_owned()).or_insert_with(|| {
                    collected.scopes.push(class.to_owned());
                    return collected.scopes.len().saturating_sub(1);
                });
            });
            let used = class.filter(|_| return located.in_trait);
            let slot = used.and_then(|used| {
                return *slots.entry(used.to_owned()).or_insert_with(|| {
                    let users = self.copies_for(used);
                    if users.is_empty() {
                        return None;
                    }
                    collected.copies.push(users);
                    return Some(collected.copies.len().saturating_sub(1));
                });
            });
            let this = if slot.is_some() {
                Some(USING_CLASS)
            } else {
                class
            };
            let context = Resolver {
                hierarchy,
                artifacts,
                this,
                forwards: &self.forwards,
                users: slot
                    .and_then(|index| return collected.copies.get(index))
                    .map_or(&[], Vec::as_slice),
            };
            let routed = context.route_action(&located.site);
            for (reference, certainty) in context.resolve(&located.site) {
                collected.resolved.push(Resolved {
                    line,
                    scope,
                    copies: slot,
                    reference,
                    certainty,
                    routed: routed.clone(),
                });
            }
        }
        return collected;
    }

    fn entered(&self, entry: &Resolved, using: Option<&str>) -> Resolution {
        return entry.routed.as_ref().map_or(Resolution::Typed, |action| {
            let copied = using.map(|user| {
                return Action {
                    class: user.to_owned(),
                    method: action.method.clone(),
                };
            });
            let actions: Vec<&Action> = std::iter::once(action).chain(copied.as_ref()).collect();
            return routed(&self.routes, &actions);
        });
    }

    fn view_data(&self) -> &ViewData {
        return self.views.data(|| {
            if self.views.templates() == 0 {
                return ViewData::default();
            }
            let files: Vec<&File> = self
                .sources
                .iter()
                .filter(|other| return self.views.template(&other.path).is_none())
                .map(|other| return &other.file)
                .collect();
            return collect_data(&self.context(), &files, self.views.flows());
        });
    }

    fn analyse(&self, source: &Source, data: &ViewData) -> FileFacts {
        let Some(template) = self.views.template(&source.path) else {
            return self.analyse_file(&source.file, None);
        };
        let prepared = template.prepare(&source.file, &self.metadata, data);
        return self.analyse_file(&prepared.file, Some(&prepared));
    }

    fn analyse_file(&self, file: &File, template: Option<&Prepared<'_>>) -> FileFacts {
        return with_analysis(&self.context(), file, |program, names, analysed| {
            let (artifacts, untyped) = match analysed {
                Ok(artifacts) => (Some(artifacts), None),
                Err(error) => (None, Some(error.to_string())),
            };
            let mut sited = self.resolve_sites(file, program, names, artifacts, template);
            if let Some(template) = template {
                sited
                    .resolved
                    .extend(template.implied(program, &self.metadata).into_iter().map(
                        |(line, reference)| {
                            return Resolved {
                                line,
                                scope: None,
                                copies: None,
                                reference,
                                certainty: Resolution::Typed,
                                routed: None,
                            };
                        },
                    ));
            }
            return FileFacts::new(sited, untyped);
        });
    }

    fn facts_of<'s>(&self, source: &'s Source, data: &ViewData) -> &'s FileFacts {
        return source
            .facts
            .get_or_init(|| return self.analyse(source, data));
    }

    pub fn warm(&self) -> usize {
        let data = self.view_data();
        self.sources.par_iter().for_each(|source| {
            self.facts_of(source, data);
        });
        return self.sources.len();
    }

    pub(crate) fn analysed(&self) -> usize {
        return self
            .sources
            .iter()
            .filter(|source| return source.facts.get().is_some())
            .count();
    }

    pub(crate) const fn framework(&self) -> Framework<'_> {
        return Framework::new(
            &self.metadata,
            &self.hooks,
            &self.listeners,
            &self.views,
            &self.registrations,
            &self.routes,
            &self.packages,
        );
    }

    fn matcher<'s>(&'s self, request: &'s Request) -> Matcher<'s> {
        return Matcher::new(self.framework(), &self.forwards, request);
    }

    fn wanted<'s>(&'s self, request: &Request, needles: &BTreeSet<String>) -> Vec<&'s Source> {
        let matcher = self.matcher(request);
        let text = matcher.text_needles();
        let mentions = Mentions::new(&text);
        let everywhere = matcher.implied();
        let named_members = matcher.names_members();
        return self
            .sources
            .par_iter()
            .filter(|source| {
                if !request.searches(&source.path) {
                    return false;
                }
                return match (source.facts.get(), &mentions) {
                    (Some(facts), _) => {
                        facts.mentions(&text)
                            || matcher.gates(&source.record.references) && facts.mentions(needles)
                    }
                    (None, Ok(mentions)) => {
                        everywhere
                            || named_members
                                && match &source.record.dynamic {
                                    Dynamism::Absent => false,
                                    Dynamism::Open => true,
                                    Dynamism::Receivers(receivers) => {
                                        matcher.reached_through(receivers)
                                    }
                                }
                            || mentions.in_source(source.file.contents.as_ref())
                            || matcher.gates(&source.record.references)
                            || self.views.template(&source.path).is_some()
                    }
                    (None, Err(_)) => true,
                };
            })
            .collect();
    }

    pub(crate) fn analyse_wanted(indexes: &[&Self], request: &Request) {
        let mut claimed: HashSet<*const OnceLock<FileFacts>> = HashSet::new();
        let mut pending: Vec<(&Self, &ViewData, &Source)> = Vec::new();
        for index in indexes {
            let needles = index.matcher(request).needles();
            let data = index.view_data();
            for source in index.wanted(request, &needles) {
                if source.facts.get().is_none() && claimed.insert(Arc::as_ptr(&source.facts)) {
                    pending.push((index, data, source));
                }
            }
        }
        pending.par_iter().for_each(|(index, data, source)| {
            index.facts_of(source, data);
        });
    }

    #[must_use]
    pub fn uses(&self, request: &Request) -> Search {
        let matcher = &self.matcher(request);
        let needles = matcher.needles();
        let data = self.view_data();
        let analysed: Vec<(&Source, &FileFacts)> = self
            .wanted(request, &needles)
            .into_par_iter()
            .map(|source| return (source, self.facts_of(source, data)))
            .collect();
        let mut found: Vec<Use> = analysed
            .par_iter()
            .flat_map_iter(|(source, facts)| {
                return facts.named(&needles).flat_map(move |entry| {
                    let copies: Vec<(Option<&str>, Cow<'_, Reference>)> =
                        facts.copies_of(entry).map_or_else(
                            || return vec![(None, Cow::Borrowed(&entry.reference))],
                            |copies| {
                                return copies
                                    .iter()
                                    .map(|copy| {
                                        return (
                                            Some(copy.user.as_str()),
                                            Cow::Owned(
                                                entry
                                                    .reference
                                                    .for_copy(&copy.user, copy.parent.as_deref()),
                                            ),
                                        );
                                    })
                                    .collect();
                            },
                        );
                    return copies.into_iter().flat_map(move |(using, reference)| {
                        let scope = using.or_else(|| return facts.scope_of(entry));
                        let entered = self.entered(entry, using);
                        let unseen = entered == Resolution::ByName && reference.receivers_unknown();
                        return matcher
                            .matches(&reference, scope)
                            .into_iter()
                            .filter(move |_| return !unseen)
                            .map(move |found| {
                                return Use {
                                    target: matcher.attributed(found.target, using),
                                    path: source.path.clone(),
                                    line: entry.line,
                                    resolution: found.resolution.max(entry.certainty).max(entered),
                                };
                            });
                    });
                });
            })
            .collect();
        found.sort();
        found.dedup_by(|later, kept| {
            return (&later.path, later.line, &later.target)
                == (&kept.path, kept.line, &kept.target);
        });
        let mut untyped: Vec<Untyped> = self
            .untyped
            .iter()
            .chain(self.registrations.untyped())
            .cloned()
            .chain(analysed.iter().filter_map(|(source, facts)| {
                return facts.untyped.as_ref().map(|error| {
                    return Untyped {
                        path: source.path.clone(),
                        error: error.clone(),
                    };
                });
            }))
            .collect();
        untyped.sort();
        untyped.dedup();
        return Search {
            uses: found,
            analysed: analysed.len(),
            untyped,
        };
    }
}
