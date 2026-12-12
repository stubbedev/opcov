use std::cell::OnceCell;
use std::collections::{BTreeMap, BTreeSet};

use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::visibility::Visibility;
use mago_database::file::{FileId, HasFileId};
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;

use super::bodies::{CONSTRUCTOR, Callee, Handed, Reached};
use super::takers::Takers;
use super::walks::{Reach, Storages, Through, Walk, Walked, Walks, walks};
use super::{Bodies, Constructed, Held, Holder, Read, Slot, keeps, narrow, reads, slot};
use crate::analysis::with_analysis;
use crate::eloquent::{BUILDER, MODEL};
use crate::index::{Index, Source};
use crate::types::{Reading, classes_of};

const TRAVERSABLE: &str = "Traversable";
const ELOQUENT_HYDRATE: &str = "hydrate";
const MODEL_HYDRATION: [&str; 8] = [
    "__call",
    "__callstatic",
    "newquery",
    "newquerywithoutscopes",
    "newmodelquery",
    "neweloquentbuilder",
    "newinstance",
    "newfrombuilder",
];
const BUILDER_HYDRATION: [&str; 2] = ["hydrate", "newmodelinstance"];

fn is(codebase: &CodebaseMetadata, child: &str, parent: &str) -> bool {
    return child.eq_ignore_ascii_case(parent)
        || codebase.is_instance_of(child.as_bytes(), parent.as_bytes());
}

fn can_hold(codebase: &CodebaseMetadata, receiver: &str, slot: &Slot) -> bool {
    return is(codebase, receiver, &slot.class) || is(codebase, &slot.class, receiver);
}

#[derive(Default)]
struct Walking<'s> {
    walked: Walked,
    through: Through,
    candidates: Vec<(&'s Source, Walks)>,
}

struct Holders {
    classes: Vec<String>,
    delegating: Vec<String>,
}

fn traits_of(codebase: &CodebaseMetadata, classes: &[String]) -> Vec<String> {
    return classes
        .iter()
        .filter_map(|holder| return codebase.get_class_like(holder.as_bytes()))
        .flat_map(|holder| return holder.used_traits.iter())
        .map(ToString::to_string)
        .collect();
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
            .get_declaring_method_class(descendant.as_bytes(), CONSTRUCTOR.as_bytes())?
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
            .get_declaring_method_class(parent.as_bytes(), CONSTRUCTOR.as_bytes())?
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
    let traits = traits_of(codebase, &classes);
    classes.extend(traits);
    classes.sort();
    classes.dedup();
    return Some(Holders {
        classes,
        delegating,
    });
}

fn lineage(codebase: &CodebaseMetadata, class: &str) -> Vec<String> {
    let mut classes: Vec<String> = std::iter::once(class.to_owned())
        .chain(
            codebase
                .get_class_like(class.as_bytes())
                .into_iter()
                .flat_map(|metadata| return metadata.all_parent_classes.iter())
                .map(ToString::to_string),
        )
        .chain(
            codebase
                .get_all_descendants(class.as_bytes())
                .iter()
                .map(ToString::to_string),
        )
        .collect();
    let traits = traits_of(codebase, &classes);
    classes.extend(traits);
    classes.sort();
    classes.dedup();
    return classes;
}

fn held_by(codebase: &CodebaseMetadata, class: &str, property: &str) -> Vec<String> {
    return codebase
        .get_declaring_property(class.as_bytes(), format!("${property}").as_bytes())
        .and_then(|declared| return declared.type_declaration_metadata.as_ref())
        .map_or_else(Vec::new, |declared| {
            return classes_of(&declared.type_union, None, Reading::Objects)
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
                        return !receivers
                            .iter()
                            .any(|receiver| return can_hold(codebase, receiver, slot))
                            || receivers.iter().all(|receiver| {
                                return keeps(codebase, bodies, receiver, method, slot);
                            });
                    });
                });
    });
}

fn related(codebase: &CodebaseMetadata, holder: &Holder, class: &str) -> bool {
    return match holder {
        Holder::Unknown => true,
        Holder::Objects(classes) => classes.iter().any(|held| {
            return is(codebase, held, class)
                || is(codebase, class, held)
                || codebase
                    .get_class_like(held.as_bytes())
                    .is_some_and(|metadata| return metadata.kind.is_trait());
        }),
    };
}

fn writable(codebase: &CodebaseMetadata, constructed: &Constructed) -> bool {
    return codebase
        .get_declaring_property(
            constructed.class.as_bytes(),
            format!("${}", constructed.property).as_bytes(),
        )
        .is_none_or(|declared| return !declared.flags.is_readonly());
}

fn reaches(codebase: &CodebaseMetadata, reach: &Reach, constructed: &Constructed) -> bool {
    let scope = match reach {
        Reach::Blind => return true,
        Reach::Global => None,
        Reach::Class(class) => Some(class.as_str()),
    };
    let runtime = family(codebase, &constructed.class);
    if runtime
        .iter()
        .any(|class| return is(codebase, class, TRAVERSABLE))
    {
        return true;
    }
    let property = format!("${}", constructed.property);
    let declaring: Vec<String> = lineage(codebase, &constructed.class)
        .into_iter()
        .filter(|class| {
            return codebase
                .get_property(class.as_bytes(), property.as_bytes())
                .is_some();
        })
        .collect();
    return runtime.iter().any(|class| {
        let Some(declared) =
            codebase.get_declaring_property_class(class.as_bytes(), property.as_bytes())
        else {
            return true;
        };
        let declared = declared.to_string();
        let Some(declaration) = codebase
            .get_class_like(declared.as_bytes())
            .filter(|metadata| return !metadata.kind.is_trait())
            .and_then(|_| return codebase.get_property(declared.as_bytes(), property.as_bytes()))
        else {
            return true;
        };
        return match declaration.read_visibility {
            Visibility::Public => true,
            Visibility::Protected => scope.is_some_and(|scope| {
                return declaring.iter().any(|declaring| {
                    return is(codebase, scope, declaring) || is(codebase, declaring, scope);
                });
            }),
            Visibility::Private => {
                scope.is_some_and(|scope| return scope.eq_ignore_ascii_case(&declared))
            }
        };
    });
}

fn walked_into(codebase: &CodebaseMetadata, constructed: &Constructed, walked: &[Walk]) -> bool {
    return writable(codebase, constructed)
        && walked.iter().any(|walk| {
            return related(codebase, &walk.holder, &constructed.class)
                && reaches(codebase, &walk.reach, constructed);
        });
}

fn disturbed(
    codebase: &CodebaseMetadata,
    bodies: &Bodies,
    constructed: &Constructed,
    outside: &[Read],
) -> bool {
    let receivers = held_by(codebase, &constructed.class, &constructed.property);
    return outside.iter().any(|read| {
        let related = related(codebase, &read.holder, &constructed.class);
        let iterated_plainly = read.iterated
            && receivers
                .iter()
                .all(|receiver| return !is(codebase, receiver, TRAVERSABLE));
        let harmless = iterated_plainly
            || read.called.as_ref().is_some_and(|method| {
                return !receivers.is_empty()
                    && constructed.narrowed.keys().all(|slot| {
                        return !receivers
                            .iter()
                            .any(|receiver| return can_hold(codebase, receiver, slot))
                            || receivers.iter().all(|receiver| {
                                return keeps(codebase, bodies, receiver, method, slot);
                            });
                    });
            });
        return related && !harmless;
    });
}

pub(crate) fn reassigned<'b>(
    codebase: &CodebaseMetadata,
    takers: &Takers,
    mut bodies: impl Iterator<Item = &'b Bodies> + Clone,
    class: &str,
    property: &str,
) -> bool {
    if bodies
        .clone()
        .any(|bodies| return bodies.rewritten().covers(property))
    {
        return true;
    }
    let declared = |class: &str| return bodies.clone().any(|bodies| return bodies.declares(class));
    let declared_function = |function: &str| {
        return bodies
            .clone()
            .any(|bodies| return bodies.declares_function(function));
    };
    let opened = bodies.clone().flat_map(Bodies::reached).any(|reached| {
        return !hydrates_through_constructor(codebase, &declared, reached)
            && lineage(codebase, &reached.class)
                .iter()
                .any(|class| return !declared(class));
    });
    if opened
        || bodies.clone().flat_map(Bodies::handed).any(|handed| {
            return handed_to_vendor(codebase, takers, &declared, &declared_function, handed);
        })
    {
        return true;
    }
    let holders = lineage(codebase, class);
    if holders.iter().any(|holder| {
        return bodies.clone().any(|bodies| return bodies.hydrates(holder))
            || (!declared(holder) && !outside_private_reach(codebase, holder, class, property));
    }) {
        return true;
    }
    return bodies.any(|bodies| {
        return holders.iter().any(|holder| {
            return bodies.holding(holder).is_some_and(|holding| {
                return holding.dynamic || holding.written.contains(property);
            });
        });
    });
}

fn hydrates_through_constructor(
    codebase: &CodebaseMetadata,
    declared: &impl Fn(&str) -> bool,
    reached: &Reached,
) -> bool {
    if reached.method.as_deref() != Some(ELOQUENT_HYDRATE) {
        return false;
    }
    let (models, builders) = if is(codebase, &reached.class, MODEL) {
        (&*reached.class, BUILDER)
    } else if is(codebase, &reached.class, BUILDER) {
        (MODEL, &*reached.class)
    } else {
        return false;
    };
    let runs = |class: &str, steps: &[&str], base: &str| {
        return steps.iter().all(|step| {
            return codebase
                .get_declaring_method_class(class.as_bytes(), step.as_bytes())
                .is_some_and(|declaring| {
                    let declaring = declaring.to_string();
                    return declaring.eq_ignore_ascii_case(base) || declared(&declaring);
                });
        });
    };
    let model_classes = family(codebase, models);
    return model_classes.iter().all(|model| {
        return runs(model, &MODEL_HYDRATION, MODEL)
            && codebase
                .get_declaring_method_class(model.as_bytes(), ELOQUENT_HYDRATE.as_bytes())
                .is_none_or(|declaring| return declared(&declaring.to_string()));
    }) && family(codebase, builders)
        .iter()
        .all(|builder| return runs(builder, &BUILDER_HYDRATION, BUILDER));
}

fn handed_to_vendor(
    codebase: &CodebaseMetadata,
    takers: &Takers,
    declared: &impl Fn(&str) -> bool,
    declared_function: &impl Fn(&str) -> bool,
    handed: &Handed,
) -> bool {
    let (class, method) = match &handed.callee {
        Callee::Function(function) => {
            return takers
                .taking_function(function, &handed.passed)
                .any(|taker| return !declared_function(taker));
        }
        Callee::Method { class, method } => (class, method),
    };
    let dispatched = class
        .as_deref()
        .filter(|class| {
            return codebase
                .get_declaring_method_class(class.as_bytes(), method.as_bytes())
                .is_some();
        })
        .map(|class| return lineage(codebase, class));
    return takers.taking_method(method, &handed.passed).any(|taker| {
        return !declared(taker)
            && dispatched.as_ref().is_none_or(|classes| {
                return classes
                    .iter()
                    .any(|class| return class.eq_ignore_ascii_case(taker));
            });
    });
}

fn family(codebase: &CodebaseMetadata, class: &str) -> Vec<String> {
    return std::iter::once(class.to_owned())
        .chain(
            codebase
                .get_all_descendants(class.as_bytes())
                .iter()
                .map(ToString::to_string),
        )
        .collect();
}

fn outside_private_reach(
    codebase: &CodebaseMetadata,
    holder: &str,
    class: &str,
    property: &str,
) -> bool {
    let private = codebase
        .get_property(class.as_bytes(), format!("${property}").as_bytes())
        .is_some_and(|declared| {
            return declared.read_visibility.is_private() || declared.write_visibility.is_private();
        });
    return private
        && codebase
            .get_class_like(holder.as_bytes())
            .is_some_and(|metadata| return metadata.kind.is_class());
}

fn assigned_from(
    codebase: &CodebaseMetadata,
    class: &str,
    property: &str,
    position: usize,
) -> Option<Vec<String>> {
    let parameter = codebase
        .get_method(class.as_bytes(), CONSTRUCTOR.as_bytes())?
        .parameters
        .get(position)?;
    let typed = parameter.get_type_metadata()?;
    let hinted = classes_of(&typed.type_union, None, Reading::Objects)
        .known()
        .to_vec();
    let receivers = held_by(codebase, class, property);
    let subtyped = hinted.iter().all(|given| {
        return receivers
            .iter()
            .any(|receiver| return is(codebase, given, receiver));
    });
    let narrower = !hinted.iter().all(|given| {
        return receivers
            .iter()
            .any(|receiver| return is(codebase, receiver, given));
    });
    if hinted.is_empty() || !subtyped || !narrower {
        return None;
    }
    return Some(hinted);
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

    fn outside(&self, properties: &BTreeSet<String>) -> BTreeMap<String, Vec<Read>> {
        let context = self.context();
        let needles: Vec<(&str, String)> = properties
            .iter()
            .map(|property| return (property.as_str(), format!("->{property}")))
            .collect();
        let mut found: BTreeMap<String, Vec<Read>> = BTreeMap::new();
        for source in &self.sources {
            let mentioned: Vec<&(&str, String)> = needles
                .iter()
                .filter(|(_, needle)| {
                    let needle = needle.as_bytes();
                    return source
                        .file
                        .contents
                        .windows(needle.len())
                        .any(|window| return window == needle);
                })
                .collect();
            if mentioned.is_empty() {
                continue;
            }
            with_analysis(&context, &source.file, |program, _, analysed| {
                for (property, _) in mentioned {
                    let reads = analysed.as_ref().map_or_else(
                        |_| {
                            return vec![Read {
                                holder: Holder::Unknown,
                                called: None,
                                iterated: false,
                            }];
                        },
                        |artifacts| return reads(program, artifacts, property),
                    );
                    found
                        .entry((*property).to_owned())
                        .or_default()
                        .extend(reads);
                }
            });
        }
        return found;
    }

    fn walked<'s>(&'s self, storages: &Storages<'_>) -> Walking<'s> {
        let context = self.context();
        let mut walking = Walking::default();
        for source in &self.sources {
            let found = {
                let arena = LocalArena::new();
                let program = parse_file(&arena, &source.file);
                let names = NameResolver::new(&arena).resolve(program);
                walks(storages, &names, program)
            };
            if found.is_empty() {
                if found.may_write_through() {
                    walking.candidates.push((source, found));
                }
                continue;
            }
            with_analysis(&context, &source.file, |_, _, analysed| {
                let Ok(artifacts) = analysed else {
                    walking.walked.holders.push(Walk {
                        holder: Holder::Unknown,
                        reach: Reach::Blind,
                    });
                    walking.through = Through::total();
                    return;
                };
                let walked = found.holders(artifacts, storages);
                walking.walked.holders.extend(walked.holders);
                walking.walked.untyped.extend(walked.untyped);
                walking.through.extend(found.through(artifacts, storages));
            });
        }
        return walking;
    }

    fn written_through(&self, storages: &Storages<'_>, walking: &Walking<'_>) -> Through {
        let context = self.context();
        let mut through = walking.through.clone();
        for (source, found) in &walking.candidates {
            if through.is_total() {
                break;
            }
            through.extend(with_analysis(&context, &source.file, |_, _, analysed| {
                return analysed.map_or_else(
                    |_| return Through::total(),
                    |artifacts| return found.through(artifacts, storages),
                );
            }));
        }
        return through;
    }

    fn anchored(&self, takers: &Takers, bodies: &Bodies) -> Vec<Constructed> {
        return bodies
            .assigned()
            .filter(|(class, property, _)| {
                return !reassigned(
                    &self.metadata,
                    takers,
                    std::iter::once(bodies),
                    class,
                    property,
                );
            })
            .filter_map(|(class, property, position)| {
                let classes = assigned_from(&self.metadata, class, property, position)?;
                let root = slot(&self.metadata, class, property)?;
                return Some(Constructed {
                    class: class.to_owned(),
                    property: property.to_owned(),
                    narrowed: BTreeMap::from([(root, classes)]),
                });
            })
            .collect();
    }

    fn constructed(&self, bodies: &Bodies) -> Vec<Constructed> {
        if self.fresh.is_empty() {
            return Vec::new();
        }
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
        return constructed
            .into_iter()
            .filter(|constructed| {
                return self.fresh.contains(&(
                    constructed.class.to_ascii_lowercase(),
                    constructed.property.clone(),
                ));
            })
            .collect();
    }

    fn holding(&self) -> Held {
        let bodies = self.hooks.objects().bodies();
        let mut held = Held::default();
        let mut kept: Vec<(Constructed, Holders)> = Vec::new();
        let takers = Takers::of(&self.metadata);
        for constructed in self
            .anchored(&takers, bodies)
            .into_iter()
            .chain(self.constructed(bodies))
        {
            let Some(holders) = holders(
                &self.metadata,
                bodies,
                &constructed.class,
                &constructed.property,
            ) else {
                continue;
            };
            if kept_inside(&self.metadata, bodies, &constructed, &holders.classes) {
                kept.push((constructed, holders));
            }
        }
        let properties: BTreeSet<String> = kept
            .iter()
            .map(|(constructed, _)| return constructed.property.clone())
            .collect();
        let outside = self.outside(&properties);
        let storages = Storages::of(&self.metadata);
        let walking = if kept
            .iter()
            .any(|(constructed, _)| return writable(&self.metadata, constructed))
        {
            self.walked(&storages)
        } else {
            Walking::default()
        };
        let written_through = OnceCell::new();
        for (constructed, holders) in kept {
            let reads = outside
                .get(&constructed.property)
                .map_or(&[][..], Vec::as_slice);
            if disturbed(&self.metadata, bodies, &constructed, reads)
                || walked_into(&self.metadata, &constructed, &walking.walked.holders)
                || walked_into(&self.metadata, &constructed, &walking.walked.untyped)
                    && written_through
                        .get_or_init(|| return self.written_through(&storages, &walking))
                        .covers(&constructed.property)
            {
                continue;
            }
            for delegating in holders.delegating {
                held.hold(Constructed {
                    class: delegating,
                    ..constructed.clone()
                });
            }
            held.hold(constructed);
        }
        return held;
    }
}
