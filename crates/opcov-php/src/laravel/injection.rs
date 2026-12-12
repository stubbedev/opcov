use std::collections::{BTreeMap, BTreeSet, HashMap};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::attribute::AttributeMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::ttype::combine_union_types;
use mago_codex::ttype::combiner::CombinerOptions;
use mago_codex::ttype::union::TUnion;
use mago_database::file::{File, FileId, HasFileId};
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Position, Span};
use mago_syntax::cst::{ArrowFunction, Class, Closure, Method, Return};
use mago_syntax::walker::Walker;
use mago_word::Word;

use super::bindings::{Returned, Table, contained, known};
use super::container::{attribute_strings, union_of};
use super::members::{declared_return, key, named_objects};
use crate::analysis::{Context, with_analysis};
use crate::consumers::Untyped;
use crate::index::{IndexError, load};
use crate::inferred::{fed_by_constructor, inferred_metadata};
use crate::narrowing::{
    Built, Exact, Filled, Forwarded, Injected, Objects, Takers, Typing, Unshared, reassigned,
    required_parameters, slot,
};
use crate::project::Project;
use crate::types::{Classes, Reading, classes_of};
use rayon::prelude::{IntoParallelRefIterator, ParallelIterator};

pub(super) const CONTEXTUAL_ATTRIBUTE: &[u8] =
    b"Illuminate\\Contracts\\Container\\ContextualAttribute";
const GIVE: &[u8] = b"Illuminate\\Container\\Attributes\\Give";
const TAG: &[u8] = b"Illuminate\\Container\\Attributes\\Tag";
const CONSTRUCTOR: &[u8] = b"__construct";
const RESOLVE: &[u8] = b"resolve";
const PRIMITIVE: &str = "$";

#[derive(Debug, Clone, PartialEq, Eq)]
enum Contextual {
    Give,
    Tag,
    Resolved(String),
}

fn contextual_attribute<'m>(
    codebase: &CodebaseMetadata,
    parameter: &'m FunctionLikeParameterMetadata,
) -> Option<(&'m AttributeMetadata, Contextual)> {
    return parameter.attributes.iter().find_map(|attribute| {
        let name = attribute.name.as_bytes();
        if !codebase.is_instance_of(name, CONTEXTUAL_ATTRIBUTE) {
            return None;
        }
        let kind = if name.eq_ignore_ascii_case(GIVE) {
            Contextual::Give
        } else if name.eq_ignore_ascii_case(TAG) {
            Contextual::Tag
        } else {
            Contextual::Resolved(attribute.name.to_string())
        };
        return Some((attribute, kind));
    });
}

fn returned_union(codebase: &CodebaseMetadata, returns: &[Returned]) -> Option<TUnion> {
    return union_of(
        codebase,
        returns
            .iter()
            .map(|returned| {
                return match returned {
                    Returned::Type(union) => Some(union.clone()),
                    Returned::Input | Returned::Unknown => None,
                };
            })
            .collect(),
    );
}

#[derive(Default)]
struct Returns {
    spans: Vec<Span>,
    bare: bool,
    inside: bool,
    class: bool,
    nested: usize,
}

struct ReturnCollector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
    class: &'n str,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Returns> for ReturnCollector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, returns: &mut Returns) {
        returns.class = self
            .names
            .resolve(&class.name)
            .unwrap_or(class.name.value)
            .eq_ignore_ascii_case(self.class.as_bytes());
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, returns: &mut Returns) {
        returns.class = false;
    }

    fn walk_in_method(&self, method: &'ast Method<'arena>, returns: &mut Returns) {
        returns.inside = returns.class && method.name.value.eq_ignore_ascii_case(RESOLVE);
    }

    fn walk_out_method(&self, _: &'ast Method<'arena>, returns: &mut Returns) {
        returns.inside = false;
    }

    fn walk_in_closure(&self, _: &'ast Closure<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_add(1);
    }

    fn walk_out_closure(&self, _: &'ast Closure<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_sub(1);
    }

    fn walk_in_arrow_function(&self, _: &'ast ArrowFunction<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_add(1);
    }

    fn walk_out_arrow_function(&self, _: &'ast ArrowFunction<'arena>, returns: &mut Returns) {
        returns.nested = returns.nested.saturating_sub(1);
    }

    fn walk_in_return(&self, statement: &'ast Return<'arena>, returns: &mut Returns) {
        if returns.inside && returns.nested == 0 {
            match statement.value {
                Some(value) => returns.spans.push(value.span()),
                None => returns.bare = true,
            }
        }
    }
}

fn used_attributes(codebase: &CodebaseMetadata, table: &Table) -> BTreeSet<String> {
    return codebase
        .function_likes
        .values()
        .flat_map(|function| return function.parameters.iter())
        .filter_map(|parameter| return contextual_attribute(codebase, parameter))
        .filter_map(|(_, kind)| {
            return match kind {
                Contextual::Resolved(name) if table.handled(&name).is_none() => Some(name),
                Contextual::Resolved(_) | Contextual::Give | Contextual::Tag => None,
            };
        })
        .collect();
}

pub(super) struct Resolving<'r> {
    pub(super) context: &'r Context<'r>,
    pub(super) project: &'r Project,
    pub(super) sources: &'r HashMap<FileId, &'r File>,
}

impl Resolving<'_> {
    fn analysed(&self, declaring: &str, file: &File, untyped: &mut Vec<Untyped>) -> Option<TUnion> {
        let codebase = self.context.metadata;
        return with_analysis(self.context, file, |program, names, analysed| {
            let artifacts = match analysed {
                Ok(artifacts) => artifacts,
                Err(error) => {
                    untyped.push(Untyped {
                        path: String::from_utf8_lossy(file.name.as_ref()).into_owned(),
                        error: error.to_string(),
                    });
                    return None;
                }
            };
            let mut returns = Returns::default();
            ReturnCollector {
                names,
                class: declaring,
            }
            .walk_program(program, &mut returns);
            if returns.spans.is_empty() || returns.bare {
                return None;
            }
            return union_of(
                codebase,
                returns
                    .spans
                    .iter()
                    .map(|span| {
                        return artifacts.get_expression_type(span).and_then(known);
                    })
                    .collect(),
            );
        });
    }

    fn resolved(
        &self,
        attribute: &str,
        untyped: &mut Vec<Untyped>,
    ) -> Result<Option<TUnion>, IndexError> {
        let codebase = self.context.metadata;
        let Some(declaring) = codebase.get_declaring_method_class(attribute.as_bytes(), RESOLVE)
        else {
            return Ok(None);
        };
        let Some(method) = codebase.get_method(declaring.as_bytes(), RESOLVE) else {
            return Ok(None);
        };
        if let Some(declared) = declared_return(method).and_then(known) {
            return Ok(Some(declared));
        }
        let declaring = codebase.get_class_like(declaring.as_bytes()).map_or_else(
            || return declaring.to_string(),
            |class| return class.original_name.to_string(),
        );
        if let Some(file) = self.sources.get(&method.span.file_id) {
            return Ok(self.analysed(&declaring, file, untyped));
        }
        let Some(path) = self.project.class_file(&declaring) else {
            return Ok(None);
        };
        let file = load(self.project, &path)?;
        return Ok(self.analysed(&declaring, &file, untyped));
    }

    pub(super) fn attributes(
        &self,
        table: &Table,
        untyped: &mut Vec<Untyped>,
    ) -> Result<BTreeMap<String, TUnion>, IndexError> {
        let mut resolved = BTreeMap::new();
        for attribute in used_attributes(self.context.metadata, table) {
            if let Some(union) = self.resolved(&attribute, untyped)? {
                resolved.insert(attribute.to_ascii_lowercase(), union);
            }
        }
        return Ok(resolved);
    }
}

fn parameter_class(parameter: &FunctionLikeParameterMetadata) -> Option<String> {
    let declared = &parameter.get_type_declaration_metadata()?.type_union;
    let mut objects = named_objects(declared);
    let object = objects.next()?;
    return (declared.types.len() == 1).then(|| return object.name.to_string());
}

struct Container<'c> {
    codebase: &'c CodebaseMetadata,
    table: &'c Table,
    resolved: &'c BTreeMap<String, TUnion>,
    built: &'c Built,
}

struct Consumer<'c> {
    class: &'c str,
    constructor: &'c FunctionLikeMetadata,
}

impl Consumer<'_> {
    fn required(&self) -> usize {
        return required_parameters(self.constructor);
    }
}

fn parameter_named(parameter: &FunctionLikeParameterMetadata) -> String {
    return String::from_utf8_lossy(parameter.name.0.as_bytes())
        .trim_start_matches('$')
        .to_owned();
}

fn forwarded_fits(container: &Container<'_>, forwarded: &Forwarded<'_>, union: &TUnion) -> bool {
    let codebase = container.codebase;
    let Some(constructor) = codebase.get_method(forwarded.child.as_bytes(), CONSTRUCTOR) else {
        return false;
    };
    let Some((position, parameter)) = constructor
        .parameters
        .iter()
        .enumerate()
        .find(|(_, parameter)| return parameter_named(parameter) == forwarded.parameter)
    else {
        return false;
    };
    let consumer = Consumer {
        class: forwarded.child,
        constructor,
    };
    let received = narrowed(container, Some((&consumer, position)), parameter).or_else(|| {
        return parameter
            .get_type_metadata()
            .map(|declared| return declared.type_union.clone());
    });
    return received.is_some_and(|received| return contained(codebase, &received, union));
}

fn narrowed(
    container: &Container<'_>,
    consumer: Option<(&Consumer<'_>, usize)>,
    parameter: &FunctionLikeParameterMetadata,
) -> Option<TUnion> {
    let Container {
        codebase,
        table,
        resolved,
        built,
    } = *container;
    let declared = &parameter.get_type_metadata()?.type_union;
    let narrows = |union: &TUnion| {
        return union != declared && contained(codebase, union, declared);
    };
    if let Some((attribute, kind)) = contextual_attribute(codebase, parameter) {
        let union = match kind {
            Contextual::Give => match attribute_strings(attribute, 0, b"class").as_slice() {
                [class] => table.made(codebase, class),
                _ => None,
            },
            Contextual::Tag => match attribute_strings(attribute, 0, b"tag").as_slice() {
                [tag] => table.tagged(codebase, tag),
                _ => None,
            },
            Contextual::Resolved(name) => table.handled(&name).map_or_else(
                || return resolved.get(&name.to_ascii_lowercase()).cloned(),
                |returns| return returned_union(codebase, returns),
            ),
        }?;
        return narrows(&union).then_some(union);
    }
    let (consumer, position) = consumer?;
    let named = parameter_named(parameter);
    let needs = parameter_class(parameter).unwrap_or_else(|| return format!("{PRIMITIVE}{named}"));
    if !table.binds(&needs) && !table.binds_for(consumer.class, &needs) {
        return None;
    }
    let union = table
        .received(codebase, consumer.class, &needs)
        .or_else(|| {
            return (!parameter.flags.is_variadic())
                .then(|| return table.made(codebase, &needs))
                .flatten();
        })?;
    if !narrows(&union) {
        return None;
    }
    let injected = Injected {
        class: consumer.class,
        parameter: &named,
        position,
        required: consumer.required(),
    };
    return match built.fills(codebase, &injected) {
        Filled::Explicitly => None,
        Filled::ByContainer(forwarded) => forwarded
            .iter()
            .all(|forwarded| return forwarded_fits(container, forwarded, &union))
            .then_some(union),
    };
}

struct Narrowed {
    function: (Word, Word),
    position: usize,
    union: TUnion,
}

fn narrowed_parameters(
    container: &Container<'_>,
    function: (Word, Word),
    metadata: &FunctionLikeMetadata,
) -> Vec<Narrowed> {
    let codebase = container.codebase;
    let class = (function.1.as_bytes().eq_ignore_ascii_case(CONSTRUCTOR))
        .then(|| return codebase.get_class_like(function.0.as_bytes()))
        .flatten()
        .map(|class| return class.original_name.to_string());
    let consumer = class.as_deref().map(|class| {
        return Consumer {
            class,
            constructor: metadata,
        };
    });
    return metadata
        .parameters
        .iter()
        .enumerate()
        .filter_map(|(position, parameter)| {
            let union = narrowed(
                container,
                consumer
                    .as_ref()
                    .map(|consumer| return (consumer, position)),
                parameter,
            )?;
            return Some(Narrowed {
                function,
                position,
                union,
            });
        })
        .collect();
}

struct Inherited {
    consumer: Word,
    declaring: Word,
    property: Word,
    span: Span,
    union: TUnion,
}

fn inherited_parameters(container: &Container<'_>) -> Vec<Inherited> {
    let Container {
        codebase, table, ..
    } = *container;
    let unresolved = Container {
        resolved: &BTreeMap::new(),
        ..*container
    };
    let consumers: BTreeSet<&str> = table
        .contextual
        .keys()
        .map(|(consumer, _)| return consumer.as_str())
        .collect();
    let mut planned = Vec::new();
    for consumer in consumers {
        let Some(class) = codebase.get_class_like(consumer.as_bytes()) else {
            continue;
        };
        if codebase
            .function_likes
            .contains_key(&(class.name, key(CONSTRUCTOR)))
        {
            continue;
        }
        let Some(declaring) = codebase.get_declaring_method_class(consumer.as_bytes(), CONSTRUCTOR)
        else {
            continue;
        };
        let Some(constructor) = codebase.get_method(declaring.as_bytes(), CONSTRUCTOR) else {
            continue;
        };
        for (position, parameter) in constructor.parameters.iter().enumerate() {
            let property = parameter.name.0;
            let readonly = codebase
                .get_property(declaring.as_bytes(), property.as_bytes())
                .is_some_and(|declared| return declared.flags.is_readonly());
            if !parameter.flags.is_promoted_property() || !readonly {
                continue;
            }
            let class_name = class.original_name.to_string();
            let consumer = Consumer {
                class: &class_name,
                constructor,
            };
            if let Some(union) = narrowed(&unresolved, Some((&consumer, position)), parameter) {
                planned.push(Inherited {
                    consumer: class.name,
                    declaring: key(declaring.as_bytes()),
                    property,
                    span: parameter.span,
                    union,
                });
            }
        }
    }
    return planned;
}

pub(super) fn constructions(
    context: &Context<'_>,
    table: &Table,
    objects: &[(&File, &Objects)],
) -> Built {
    let codebase = context.metadata;
    let container = |class: &str| return table.is_container(codebase, class);
    let resolved: Vec<Built> = objects
        .par_iter()
        .map(|(file, objects)| {
            let built = objects.built();
            if !built.needs_types() {
                let typing = Typing {
                    class_names: &|_, _| return None,
                    objects: &|_, _| return None,
                    container: &container,
                };
                return built.resolved(&typing);
            }
            return with_analysis(context, file, |_, _, analysed| {
                let classes = |start: u32, end: u32, reading: Reading| {
                    let artifacts = analysed.as_ref().ok()?;
                    let span = Span::new(file.file_id(), Position::new(start), Position::new(end));
                    return match classes_of(artifacts.get_expression_type(&span)?, None, reading) {
                        Classes::Known(classes) => Some(classes),
                        Classes::Open(_) => None,
                    };
                };
                let typing = Typing {
                    class_names: &|start, end| return classes(start, end, Reading::ClassNames),
                    objects: &|start, end| return classes(start, end, Reading::Objects),
                    container: &container,
                };
                return built.resolved(&typing);
            });
        })
        .collect();
    let mut merged = Built::default();
    for built in resolved {
        merged.extend(built);
    }
    return merged;
}

const SHARED_ATTRIBUTES: [&[u8]; 2] = [
    b"Illuminate\\Container\\Attributes\\Singleton",
    b"Illuminate\\Container\\Attributes\\Scoped",
];

fn shared(codebase: &CodebaseMetadata, class: &str) -> bool {
    return codebase
        .get_class_like(class.as_bytes())
        .is_none_or(|metadata| {
            return metadata.attributes.iter().any(|attribute| {
                return SHARED_ATTRIBUTES
                    .iter()
                    .any(|shared| return attribute.name.as_bytes().eq_ignore_ascii_case(shared));
            });
        });
}

struct ConstructorParameter<'c> {
    class: String,
    constructor: &'c FunctionLikeMetadata,
    position: usize,
    parameter: &'c FunctionLikeParameterMetadata,
}

impl ConstructorParameter<'_> {
    fn injected<'i>(&'i self, property: &'i str) -> Injected<'i> {
        return Injected {
            class: &self.class,
            parameter: property,
            position: self.position,
            required: required_parameters(self.constructor),
        };
    }
}

fn constructor_parameter<'c>(
    codebase: &'c CodebaseMetadata,
    class: &str,
    property: &str,
) -> Option<ConstructorParameter<'c>> {
    let constructor = codebase.get_method(class.as_bytes(), CONSTRUCTOR)?;
    let (position, parameter) = constructor
        .parameters
        .iter()
        .enumerate()
        .find(|(_, parameter)| return parameter_named(parameter) == property)?;
    let original = codebase.get_class_like(class.as_bytes())?;
    return Some(ConstructorParameter {
        class: original.original_name.to_string(),
        constructor,
        position,
        parameter,
    });
}

fn fresh_parameter(
    codebase: &CodebaseMetadata,
    table: &Table,
    built: &Built,
    class: &str,
    property: &str,
) -> bool {
    let Some(found) = constructor_parameter(codebase, class, property) else {
        return false;
    };
    let Some(needs) = parameter_class(found.parameter) else {
        return false;
    };
    if contextual_attribute(codebase, found.parameter).is_some()
        || table.binds(&needs)
        || table.binds_for(&found.class, &needs)
        || shared(codebase, &needs)
    {
        return false;
    }
    return match built.fills(codebase, &found.injected(property)) {
        Filled::Explicitly => false,
        Filled::ByContainer(forwarded) => forwarded.iter().all(|forwarded| {
            return fresh_parameter(codebase, table, built, forwarded.child, forwarded.parameter);
        }),
    };
}

fn feeding_constructors(
    codebase: &CodebaseMetadata,
    built: &Built,
    class: &str,
    property: &str,
    needs: &str,
    feeding: &mut BTreeSet<String>,
) -> bool {
    if !feeding.insert(class.to_ascii_lowercase()) {
        return true;
    }
    let Some(found) = constructor_parameter(codebase, class, property) else {
        return false;
    };
    if !parameter_class(found.parameter)
        .is_some_and(|class| return class.eq_ignore_ascii_case(needs))
    {
        return false;
    }
    return match built.fills(codebase, &found.injected(property)) {
        Filled::Explicitly => false,
        Filled::ByContainer(forwarded) => forwarded.iter().all(|forwarded| {
            return feeding_constructors(
                codebase,
                built,
                forwarded.child,
                forwarded.parameter,
                needs,
                feeding,
            );
        }),
    };
}

fn exact_class(
    codebase: &CodebaseMetadata,
    takers: &Takers,
    table: &Table,
    built: &Built,
    objects: &[(&File, &Objects)],
    class: &str,
    property: &str,
) -> Option<String> {
    let found = constructor_parameter(codebase, class, property)?;
    let needs = parameter_class(found.parameter)?;
    let made = codebase.get_class_like(needs.as_bytes())?;
    let overridable = made.kind.is_class()
        && !made.flags.is_abstract()
        && !codebase.get_all_descendants(needs.as_bytes()).is_empty();
    if !overridable
        || table.extends(&needs)
        || !fresh_property(codebase, takers, table, built, objects, class, property)
    {
        return None;
    }
    let mut feeding = BTreeSet::new();
    if !feeding_constructors(codebase, built, class, property, &needs, &mut feeding) {
        return None;
    }
    let constructed_through_feeding =
        codebase
            .get_all_descendants(class.as_bytes())
            .iter()
            .all(|descendant| {
                return codebase
                    .get_declaring_method_class(descendant.as_bytes(), CONSTRUCTOR)
                    .is_some_and(|declaring| {
                        return feeding.contains(&declaring.to_string().to_ascii_lowercase());
                    });
            });
    return constructed_through_feeding.then(|| return made.original_name.to_string());
}

pub(super) fn exact(
    codebase: &CodebaseMetadata,
    takers: &Takers,
    table: &Table,
    built: &Built,
    objects: &[(&File, &Objects)],
) -> Exact {
    return codebase
        .class_likes
        .values()
        .filter(|class| return class.kind.is_class())
        .filter_map(|class| {
            let constructor = codebase
                .function_likes
                .get(&(class.name, key(CONSTRUCTOR)))?;
            return Some((class, constructor));
        })
        .flat_map(|(class, constructor)| {
            return constructor
                .parameters
                .iter()
                .filter(|parameter| return parameter.flags.is_promoted_property())
                .filter_map(move |parameter| {
                    let consumer = class.original_name.to_string();
                    let property = parameter_named(parameter);
                    let made = exact_class(
                        codebase, takers, table, built, objects, &consumer, &property,
                    )?;
                    return Some((slot(codebase, &consumer, &property)?, made));
                });
        })
        .collect();
}

fn fresh_property(
    codebase: &CodebaseMetadata,
    takers: &Takers,
    table: &Table,
    built: &Built,
    objects: &[(&File, &Objects)],
    class: &str,
    property: &str,
) -> bool {
    let named = format!("${property}");
    let declared_here = codebase
        .get_declaring_property_class(class.as_bytes(), named.as_bytes())
        .is_some_and(|declaring| {
            return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
        });
    let readonly = codebase
        .get_property(class.as_bytes(), named.as_bytes())
        .is_some_and(|declared| {
            return declared.flags.is_readonly() && !declared.write_visibility.is_public();
        });
    let promoted = codebase
        .get_method(class.as_bytes(), CONSTRUCTOR)
        .is_some_and(|constructor| {
            return constructor.parameters.iter().any(|parameter| {
                return parameter.flags.is_promoted_property()
                    && parameter_named(parameter) == property;
            });
        });
    return declared_here
        && readonly
        && promoted
        && fresh_parameter(codebase, table, built, class, property)
        && !reassigned(
            codebase,
            takers,
            objects.iter().map(|(_, objects)| return objects.bodies()),
            class,
            property,
        );
}

pub(super) fn fresh(
    codebase: &CodebaseMetadata,
    takers: &Takers,
    table: &Table,
    built: &Built,
    objects: &[(&File, &Objects)],
) -> Unshared {
    return objects
        .iter()
        .flat_map(|(_, objects)| return objects.bodies().configured())
        .filter(|(class, property)| {
            return fresh_property(codebase, takers, table, built, objects, class, property);
        })
        .map(|(class, property)| return (class.to_owned(), property.to_owned()))
        .collect();
}

pub(super) fn narrow(
    metadata: &mut CodebaseMetadata,
    table: &Table,
    resolved: &BTreeMap<String, TUnion>,
    built: &Built,
    sources: &[&File],
) {
    let codebase: &CodebaseMetadata = metadata;
    let container = Container {
        codebase,
        table,
        resolved,
        built,
    };
    let mut planned: Vec<Narrowed> = codebase
        .function_likes
        .iter()
        .filter(|((class, _), function)| {
            return !class.is_empty() && function.method_metadata.is_some();
        })
        .flat_map(|(function, metadata)| {
            return narrowed_parameters(&container, *function, metadata);
        })
        .collect();
    planned.sort_by(|left, right| {
        return (left.function, left.position).cmp(&(right.function, right.position));
    });
    let inherited = inherited_parameters(&container);
    let fed = fed_properties(codebase, sources, &planned);
    for narrowed in planned {
        let (class, method) = narrowed.function;
        let Some(parameter) = metadata
            .function_likes
            .get_mut(&narrowed.function)
            .and_then(|function| return function.parameters.get_mut(narrowed.position))
        else {
            continue;
        };
        let span = parameter.span;
        parameter.type_metadata = Some(inferred_metadata(narrowed.union.clone(), span));
        let (promoted, name) = (parameter.flags.is_promoted_property(), parameter.name.0);
        if !promoted || !method.as_bytes().eq_ignore_ascii_case(CONSTRUCTOR) {
            continue;
        }
        if let Some(property) = metadata
            .class_likes
            .get_mut(&key(class.as_bytes()))
            .and_then(|class| return class.properties.get_mut(&name))
            .filter(|property| return property.flags.is_readonly())
        {
            property.type_metadata = Some(inferred_metadata(narrowed.union, span));
        }
    }
    for narrowed in inherited {
        let Some(mut property) = metadata
            .class_likes
            .get(&narrowed.declaring)
            .and_then(|declaring| return declaring.properties.get(&narrowed.property))
            .cloned()
        else {
            continue;
        };
        property.type_metadata = Some(inferred_metadata(narrowed.union, narrowed.span));
        let Some(consumer) = metadata.class_likes.get_mut(&narrowed.consumer) else {
            continue;
        };
        consumer.properties.insert(narrowed.property, property);
        consumer
            .declaring_property_ids
            .insert(narrowed.property, narrowed.consumer);
        consumer
            .appearing_property_ids
            .insert(narrowed.property, narrowed.consumer);
    }
    for fed in fed {
        let Some(class) = metadata.class_likes.get_mut(&fed.class) else {
            continue;
        };
        let span = class.span;
        if let Some(property) = class.properties.get_mut(&fed.property) {
            property.type_metadata =
                Some(inferred_metadata(fed.union, property.span.unwrap_or(span)));
        }
    }
}

struct FedProperty {
    class: Word,
    property: Word,
    union: TUnion,
}

fn received_by(
    codebase: &CodebaseMetadata,
    constructed: &BTreeMap<(Word, String), &TUnion>,
    scope: Word,
    parameter: &str,
) -> Option<TUnion> {
    if let Some(union) = constructed.get(&(scope, parameter.to_owned())) {
        return Some((*union).clone());
    }
    return codebase
        .function_likes
        .get(&(scope, key(CONSTRUCTOR)))?
        .parameters
        .iter()
        .find(|candidate| return parameter_named(candidate) == parameter)?
        .get_type_metadata()
        .map(|declared| return declared.type_union.clone());
}

fn fed_properties(
    codebase: &CodebaseMetadata,
    sources: &[&File],
    planned: &[Narrowed],
) -> Vec<FedProperty> {
    let constructed: BTreeMap<(Word, String), &TUnion> = planned
        .iter()
        .filter(|narrowed| {
            return narrowed
                .function
                .1
                .as_bytes()
                .eq_ignore_ascii_case(CONSTRUCTOR);
        })
        .filter_map(|narrowed| {
            let parameter = codebase
                .function_likes
                .get(&narrowed.function)?
                .parameters
                .get(narrowed.position)?;
            return Some((
                (narrowed.function.0, parameter_named(parameter)),
                &narrowed.union,
            ));
        })
        .collect();
    let classes: BTreeSet<Word> = constructed.keys().map(|(class, _)| return *class).collect();
    return fed_by_constructor(codebase, sources, &classes)
        .into_iter()
        .filter_map(|fed| {
            let mut union: Option<TUnion> = None;
            for (scope, parameter) in &fed.parameters {
                let received = received_by(codebase, &constructed, *scope, parameter)?;
                union = Some(union.map_or_else(
                    || return received.clone(),
                    |union| {
                        return combine_union_types(
                            &union,
                            &received,
                            codebase,
                            CombinerOptions::default(),
                        );
                    },
                ));
            }
            let union = union?;
            let declared = codebase
                .class_likes
                .get(&fed.class)?
                .properties
                .get(&fed.property)?
                .type_metadata
                .as_ref()?;
            let union = if declared.type_union.is_nullable() {
                union.as_nullable()
            } else {
                union
            };
            return (union != declared.type_union
                && contained(codebase, &union, &declared.type_union))
            .then_some(FedProperty {
                class: fed.class,
                property: fed.property,
                union,
            });
        })
        .collect();
}
