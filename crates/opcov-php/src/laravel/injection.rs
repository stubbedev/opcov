use std::collections::{BTreeMap, BTreeSet, HashMap};

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::attribute::AttributeMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::union::TUnion;
use mago_database::file::{File, FileId};
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{ArrowFunction, Class, Closure, Method, Return};
use mago_syntax::walker::Walker;
use mago_word::Word;

use super::bindings::{Returned, Table, contained, known};
use super::container::{attribute_strings, union_of};
use super::members::{declared_return, key, named_objects};
use crate::analysis::{Context, with_analysis};
use crate::consumers::Untyped;
use crate::index::{IndexError, load};
use crate::inferred::fed_by_constructor;
use crate::narrowing::{Built, Injected};
use crate::project::Project;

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
        return self
            .constructor
            .parameters
            .iter()
            .filter(|parameter| {
                return !parameter.flags.has_default() && !parameter.flags.is_variadic();
            })
            .count();
    }
}

fn parameter_named(parameter: &FunctionLikeParameterMetadata) -> String {
    return String::from_utf8_lossy(parameter.name.0.as_bytes())
        .trim_start_matches('$')
        .to_owned();
}

fn received(
    container: &Container<'_>,
    consumer: Option<&Consumer<'_>>,
    parameter: &FunctionLikeParameterMetadata,
) -> Option<TUnion> {
    let Container {
        codebase,
        table,
        resolved,
        built,
    } = *container;
    if let Some((attribute, kind)) = contextual_attribute(codebase, parameter) {
        return match kind {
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
        };
    }
    let consumer = consumer?;
    let named = parameter_named(parameter);
    if built.passes(
        codebase,
        &Injected {
            class: consumer.class,
            parameter: &named,
            required: consumer.required(),
        },
    ) {
        return None;
    }
    let needs = parameter_class(parameter).unwrap_or_else(|| return format!("{PRIMITIVE}{named}"));
    return table
        .received(codebase, consumer.class, &needs)
        .or_else(|| {
            return (!parameter.flags.is_variadic())
                .then(|| return table.made(codebase, &needs))
                .flatten();
        });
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
            let declared = &parameter.get_type_metadata()?.type_union;
            let union = received(container, consumer.as_ref(), parameter)?;
            return (union != *declared && contained(codebase, &union, declared)).then_some(
                Narrowed {
                    function,
                    position,
                    union,
                },
            );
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
        for parameter in &constructor.parameters {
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
            let (Some(declared), Some(union)) = (
                parameter.get_type_metadata(),
                received(&unresolved, Some(&consumer), parameter),
            ) else {
                continue;
            };
            if union != declared.type_union && contained(codebase, &union, &declared.type_union) {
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
        parameter.type_metadata = Some(TypeMetadata::new(narrowed.union.clone(), span));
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
            property.type_metadata = Some(TypeMetadata::new(narrowed.union, span));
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
        property.type_metadata = Some(TypeMetadata::new(narrowed.union, narrowed.span));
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
                Some(TypeMetadata::new(fed.union, property.span.unwrap_or(span)));
        }
    }
}

struct FedProperty {
    class: Word,
    property: Word,
    union: TUnion,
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
            let union = *constructed.get(&(fed.class, fed.parameter.clone()))?;
            let declared = codebase
                .class_likes
                .get(&fed.class)?
                .properties
                .get(&fed.property)?
                .type_metadata
                .as_ref()?;
            let union = if declared.type_union.is_nullable() {
                TUnion::from_vec(
                    union
                        .types
                        .iter()
                        .cloned()
                        .chain(std::iter::once(TAtomic::Null))
                        .collect(),
                )
            } else {
                union.clone()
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

pub(super) fn narrows(metadata: &CodebaseMetadata, class: &str) -> bool {
    let owner = key(class.as_bytes());
    let Some(declared) = metadata.class_likes.get(&owner) else {
        return false;
    };
    let parameters = declared
        .methods
        .iter()
        .filter_map(|method| return metadata.function_likes.get(&(owner, *method)))
        .flat_map(|function| return function.parameters.iter())
        .map(|parameter| {
            return (
                parameter.get_type_metadata(),
                parameter.get_type_declaration_metadata(),
            );
        });
    let properties = declared.properties.values().map(|property| {
        return (
            property.type_metadata.as_ref(),
            property.type_declaration_metadata.as_ref(),
        );
    });
    return parameters.chain(properties).any(|types| {
        return match types {
            (Some(effective), Some(declared)) => {
                !effective.from_docblock && effective.type_union != declared.type_union
            }
            _ => false,
        };
    });
}
