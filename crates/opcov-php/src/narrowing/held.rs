use std::collections::BTreeSet;

use mago_codex::metadata::CodebaseMetadata;
use mago_database::file::{FileId, HasFileId};

use super::{Bodies, Constructed, Held, Holder, keeps, narrow, reads};
use crate::analysis::with_analysis;
use crate::index::{Index, Source};

const CONSTRUCTOR: &[u8] = b"__construct";
const TRAVERSABLE: &str = "Traversable";

fn is(codebase: &CodebaseMetadata, child: &str, parent: &str) -> bool {
    return child.eq_ignore_ascii_case(parent)
        || codebase.is_instance_of(child.as_bytes(), parent.as_bytes());
}

struct Holders {
    classes: Vec<String>,
    delegating: Vec<String>,
}

fn holders(
    codebase: &CodebaseMetadata,
    bodies: &Bodies,
    class: &str,
    property: &str,
) -> Option<Holders> {
    let mut descendants: Vec<String> = codebase
        .get_all_descendants(class.as_bytes())
        .iter()
        .map(ToString::to_string)
        .collect();
    descendants.sort_by_key(|descendant| {
        return codebase
            .get_class_like(descendant.as_bytes())
            .map_or(0, |metadata| return metadata.all_parent_classes.len());
    });
    let mut running: Vec<String> = vec![class.to_ascii_lowercase()];
    let mut delegating = Vec::new();
    for descendant in &descendants {
        let declaring = codebase
            .get_declaring_method_class(descendant.as_bytes(), CONSTRUCTOR)?
            .to_string()
            .to_ascii_lowercase();
        if running.contains(&declaring) {
            continue;
        }
        if !declaring.eq_ignore_ascii_case(descendant) {
            return None;
        }
        let parent = codebase
            .get_class_like(descendant.as_bytes())?
            .direct_parent_class?;
        let inherited = codebase
            .get_declaring_method_class(parent.as_bytes(), CONSTRUCTOR)?
            .to_string()
            .to_ascii_lowercase();
        let transparent = bodies.holding(descendant).is_some_and(|holding| {
            return holding.delegates && !holding.configured.contains(property);
        });
        if !transparent || !running.contains(&inherited) {
            return None;
        }
        running.push(declaring);
        delegating.push(descendant.clone());
    }
    let mut classes = descendants;
    classes.push(class.to_owned());
    let traits: Vec<String> = classes
        .iter()
        .filter_map(|holder| return codebase.get_class_like(holder.as_bytes()))
        .flat_map(|holder| return holder.used_traits.iter())
        .map(ToString::to_string)
        .collect();
    classes.extend(traits);
    classes.sort();
    classes.dedup();
    return Some(Holders {
        classes,
        delegating,
    });
}

fn held_by(codebase: &CodebaseMetadata, class: &str, property: &str) -> Vec<String> {
    return codebase
        .get_property(class.as_bytes(), format!("${property}").as_bytes())
        .and_then(|declared| return declared.type_declaration_metadata.as_ref())
        .map_or_else(Vec::new, |declared| {
            return crate::types::classes_of(
                &declared.type_union,
                None,
                crate::types::Reading::Objects,
            )
            .known()
            .to_vec();
        });
}

fn kept_inside(
    codebase: &CodebaseMetadata,
    bodies: &Bodies,
    constructed: &Constructed,
    classes: &[String],
) -> bool {
    let receivers = held_by(codebase, &constructed.class, &constructed.property);
    if receivers.is_empty() {
        return false;
    }
    return classes.iter().all(|class| {
        let Some(holding) = bodies.holding(class) else {
            return true;
        };
        return !holding.dynamic
            && !holding.escapes.contains(&constructed.property)
            && holding
                .calls
                .get(&constructed.property)
                .into_iter()
                .flatten()
                .all(|method| {
                    return constructed.narrowed.keys().all(|slot| {
                        return receivers.iter().all(|receiver| {
                            return keeps(codebase, bodies, receiver, method, slot);
                        });
                    });
                });
    });
}

impl Index {
    pub(crate) fn held(&self) -> &Held {
        return self.held.get_or_init(|| return self.holding());
    }

    fn sources_of(&self, files: &BTreeSet<FileId>) -> Vec<&Source> {
        return self
            .sources
            .iter()
            .filter(|source| return files.contains(&source.file.file_id()))
            .collect();
    }

    fn read_outside(&self, constructed: &Constructed) -> bool {
        let needle = format!("->{}", constructed.property);
        let reading: Vec<&Source> = self
            .sources
            .iter()
            .filter(|source| {
                return source
                    .file
                    .contents
                    .windows(needle.len())
                    .any(|window| return window == needle.as_bytes());
            })
            .collect();
        let context = self.context();
        return reading.iter().any(|source| {
            return with_analysis(&context, &source.file, |program, _, analysed| {
                let Ok(artifacts) = analysed else {
                    return true;
                };
                let bodies = self.hooks.objects().bodies();
                let receivers = held_by(&self.metadata, &constructed.class, &constructed.property);
                return reads(program, artifacts, &constructed.property)
                    .iter()
                    .any(|read| {
                        let related = match &read.holder {
                            Holder::Unknown => true,
                            Holder::Objects(classes) => classes.iter().any(|class| {
                                return is(&self.metadata, class, &constructed.class)
                                    || is(&self.metadata, &constructed.class, class);
                            }),
                        };
                        let iterated_plainly = read.iterated
                            && receivers.iter().all(|receiver| {
                                return !is(&self.metadata, receiver, TRAVERSABLE);
                            });
                        let harmless = iterated_plainly
                            || read.called.as_ref().is_some_and(|method| {
                                return !receivers.is_empty()
                                    && constructed.narrowed.keys().all(|slot| {
                                        return receivers.iter().all(|receiver| {
                                            return keeps(
                                                &self.metadata,
                                                bodies,
                                                receiver,
                                                method,
                                                slot,
                                            );
                                        });
                                    });
                            });
                        return related && !harmless;
                    });
            });
        });
    }

    fn holding(&self) -> Held {
        let mut held = Held::default();
        if self.fresh.is_empty() {
            return held;
        }
        let bodies = self.hooks.objects().bodies();
        let files: BTreeSet<FileId> = self
            .fresh
            .iter()
            .filter_map(|(class, _)| return self.metadata.get_class_like(class.as_bytes()))
            .map(|class| return class.span.file_id)
            .collect();
        let context = self.context();
        let empty = Held::default();
        let constructed: Vec<Constructed> = self
            .sources_of(&files)
            .iter()
            .flat_map(|source| {
                return with_analysis(&context, &source.file, |program, names, analysed| {
                    return analysed.map_or_else(
                        |_| return Vec::new(),
                        |artifacts| {
                            return narrow(
                                names,
                                program,
                                &self.metadata,
                                artifacts,
                                bodies,
                                &empty,
                            )
                            .constructed();
                        },
                    );
                });
            })
            .collect();
        for constructed in constructed {
            let key = (
                constructed.class.to_ascii_lowercase(),
                constructed.property.clone(),
            );
            let Some(holders) = holders(
                &self.metadata,
                bodies,
                &constructed.class,
                &constructed.property,
            ) else {
                continue;
            };
            if self.fresh.contains(&key)
                && kept_inside(&self.metadata, bodies, &constructed, &holders.classes)
                && !self.read_outside(&constructed)
            {
                for delegating in holders.delegating {
                    held.hold(Constructed {
                        class: delegating,
                        ..constructed.clone()
                    });
                }
                held.hold(constructed);
            }
        }
        return held;
    }
}
