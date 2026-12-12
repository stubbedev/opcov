use std::collections::BTreeSet;

use mago_analyzer::artifacts::AnalysisArtifacts;
use mago_codex::metadata::CodebaseMetadata;
use mago_names::ResolvedNames;
use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    AnonymousClass, Argument, ArgumentList, Class, ClassLikeMemberSelector, Enum, Expression,
    Foreach, ForeachTarget, FunctionCall, Identifier, Instantiation, LiteralString,
    LocalIdentifier, MethodCall, NullSafeMethodCall, PartialApplication, PartialArgument,
    PartialArgumentList, Program, StaticMethodCall, Trait, UnaryPrefix, UnaryPrefixOperator,
};
use mago_syntax::walker::Walker;

use super::bodies::{CONSTRUCTOR, written_targets};
use super::reads::{Holder, holder};
use crate::syntax::{Slot, argument_value, function_name, member_name};
use crate::types::{Classes, Reading, classes_of};

const ARRAY_WALKERS: [&[u8]; 2] = [b"array_walk", b"array_walk_recursive"];
const ARRAY_STORAGES: [&str; 2] = ["ArrayObject", "ArrayIterator"];
const EXCHANGE_ARRAY: &[u8] = b"exchangeArray";
const WALKED: &str = "array";

pub(crate) struct Storages<'c> {
    codebase: &'c CodebaseMetadata,
    classes: Vec<String>,
}

impl<'c> Storages<'c> {
    pub(crate) fn of(codebase: &'c CodebaseMetadata) -> Self {
        let classes = ARRAY_STORAGES
            .iter()
            .flat_map(|root| {
                let descendants: Vec<String> = codebase
                    .get_all_descendants(root.as_bytes())
                    .iter()
                    .map(ToString::to_string)
                    .collect();
                return std::iter::once((*root).to_owned()).chain(descendants);
            })
            .collect();
        return Self { codebase, classes };
    }

    fn exactly(&self, class: &str) -> bool {
        return ARRAY_STORAGES.iter().any(|root| {
            return class.eq_ignore_ascii_case(root)
                || self
                    .codebase
                    .is_instance_of(class.as_bytes(), root.as_bytes());
        });
    }

    fn below(&self, class: &str) -> bool {
        return self.classes.iter().any(|storage| {
            return storage.eq_ignore_ascii_case(class)
                || self
                    .codebase
                    .is_instance_of(storage.as_bytes(), class.as_bytes());
        });
    }

    fn traits_of(&self, class: &str) -> BTreeSet<String> {
        let mut pending: Vec<String> = std::iter::once(class.to_owned())
            .chain(
                self.codebase
                    .get_class_like(class.as_bytes())
                    .into_iter()
                    .flat_map(|metadata| return metadata.all_parent_classes.iter())
                    .map(ToString::to_string),
            )
            .collect();
        let mut traits = BTreeSet::new();
        while let Some(next) = pending.pop() {
            let Some(metadata) = self.codebase.get_class_like(next.as_bytes()) else {
                continue;
            };
            pending.extend(
                metadata
                    .used_traits
                    .iter()
                    .map(ToString::to_string)
                    .filter(|used| return traits.insert(used.to_ascii_lowercase())),
            );
        }
        return traits;
    }

    fn using(&self, used: &str) -> bool {
        let used = used.to_ascii_lowercase();
        return self
            .classes
            .iter()
            .any(|storage| return self.traits_of(storage).contains(&used));
    }
}

enum Enclosing {
    Class(String),
    Trait(String),
    Unknown,
}

enum Stored {
    Yes,
    No,
    Dynamic,
}

struct Passed {
    subjects: Vec<Span>,
    spread: bool,
}

impl Passed {
    fn of(arguments: &ArgumentList<'_>) -> Self {
        let mut passed = Self {
            subjects: Vec::new(),
            spread: false,
        };
        for argument in &arguments.arguments {
            match argument {
                Argument::Positional(positional) if positional.ellipsis.is_some() => {
                    passed.spread = true;
                }
                Argument::Positional(_) | Argument::Named(_) => {
                    passed.subjects.push(argument_value(argument).span());
                }
            }
        }
        return passed;
    }

    fn walked(arguments: &ArgumentList<'_>) -> Self {
        let mut passed = Self {
            subjects: Vec::new(),
            spread: false,
        };
        for (position, argument) in arguments.arguments.iter().enumerate() {
            match argument {
                Argument::Positional(positional) if positional.ellipsis.is_some() => {
                    passed.spread = true;
                }
                Argument::Positional(_) | Argument::Named(_) => {
                    if Slot::of(position, argument).binds(0, WALKED, false) {
                        passed.subjects.push(argument_value(argument).span());
                    }
                }
            }
        }
        return passed;
    }

    fn partial(arguments: &PartialArgumentList<'_>) -> Self {
        let mut passed = Self {
            subjects: Vec::new(),
            spread: false,
        };
        for argument in &arguments.arguments {
            match argument {
                PartialArgument::Positional(positional) if positional.ellipsis.is_some() => {
                    passed.spread = true;
                }
                PartialArgument::Positional(positional) => {
                    passed.subjects.push(positional.value.span());
                }
                PartialArgument::Named(named) => passed.subjects.push(named.value.span()),
                PartialArgument::NamedPlaceholder(_)
                | PartialArgument::Placeholder(_)
                | PartialArgument::VariadicPlaceholder(_) => {}
            }
        }
        return passed;
    }
}

struct Built {
    class: Span,
    passed: Passed,
}

#[derive(Default)]
pub(crate) struct Walks {
    subjects: Vec<Span>,
    built: Vec<Built>,
    opaque: bool,
}

impl Walks {
    pub(crate) const fn is_empty(&self) -> bool {
        return self.subjects.is_empty() && self.built.is_empty() && !self.opaque;
    }

    fn pass(&mut self, passed: Passed) {
        self.subjects.extend(passed.subjects);
        self.opaque |= passed.spread;
    }

    pub(crate) fn holders(
        &self,
        artifacts: &AnalysisArtifacts,
        storages: &Storages<'_>,
    ) -> Vec<Holder> {
        let mut holders: Vec<Holder> = self
            .subjects
            .iter()
            .map(|span| return holder(artifacts, *span))
            .collect();
        if self.opaque {
            holders.push(Holder::Unknown);
        }
        for built in &self.built {
            let classes = artifacts.get_expression_type(&built.class).map_or_else(
                || return Classes::Open(Vec::new()),
                |union| return classes_of(union, None, Reading::ClassNames),
            );
            let (named, open) = match &classes {
                Classes::Known(named) => (named, false),
                Classes::Open(named) => (named, true),
            };
            let stored = named.iter().any(|class| return storages.below(class));
            if !stored && !open {
                continue;
            }
            holders.extend(
                built
                    .passed
                    .subjects
                    .iter()
                    .map(|span| return holder(artifacts, *span)),
            );
            if stored && built.passed.spread {
                holders.push(Holder::Unknown);
            }
        }
        return holders;
    }
}

struct Walking {
    enclosing: Vec<Enclosing>,
    walks: Walks,
}

struct WalkFinder<'s, 'c, 'n, 'arena> {
    storages: &'s Storages<'c>,
    names: &'n ResolvedNames<'arena>,
}

fn named(name: &[u8], among: &[&[u8]]) -> bool {
    let name = name.strip_prefix(b"\\").unwrap_or(name);
    return among
        .iter()
        .any(|known| return name.eq_ignore_ascii_case(known));
}

fn by_reference(target: &Expression<'_>) -> bool {
    let mut found = false;
    written_targets(target, &mut |written| {
        found |= matches!(
            written,
            Expression::UnaryPrefix(UnaryPrefix {
                operator: UnaryPrefixOperator::Reference(_),
                ..
            })
        );
    });
    return found;
}

fn writing_member(selector: &ClassLikeMemberSelector<'_>) -> bool {
    return member_name(selector).is_none_or(|name| {
        return named(name, &[EXCHANGE_ARRAY, CONSTRUCTOR.as_bytes()]);
    });
}

impl WalkFinder<'_, '_, '_, '_> {
    fn resolved(&self, identifier: &Identifier<'_>) -> String {
        return String::from_utf8_lossy(self.names.get(identifier)).into_owned();
    }

    fn declared(&self, name: &LocalIdentifier<'_>) -> String {
        return String::from_utf8_lossy(self.names.resolve(name).unwrap_or(name.value))
            .into_owned();
    }

    fn stores(&self, class: &Expression<'_>, walking: &Walking) -> Stored {
        let storages = self.storages;
        let stored = match (class, walking.enclosing.last()) {
            (Expression::Identifier(identifier), _) => storages.exactly(&self.resolved(identifier)),
            (Expression::Self_(_), Some(Enclosing::Class(enclosing))) => {
                storages.exactly(enclosing)
            }
            (Expression::Static(_), Some(Enclosing::Class(enclosing))) => storages.below(enclosing),
            (Expression::Parent(_), Some(Enclosing::Class(enclosing))) => storages
                .codebase
                .get_class_like(enclosing.as_bytes())
                .and_then(|metadata| return metadata.direct_parent_class)
                .is_some_and(|parent| return storages.exactly(&parent.to_string())),
            (
                Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_),
                Some(Enclosing::Trait(used)),
            ) => storages.using(used),
            (
                Expression::Self_(_) | Expression::Static(_) | Expression::Parent(_),
                Some(Enclosing::Unknown) | None,
            ) => true,
            _ => return Stored::Dynamic,
        };
        return if stored { Stored::Yes } else { Stored::No };
    }

    fn construct(&self, class: &Expression<'_>, passed: Passed, walking: &mut Walking) {
        match self.stores(class, walking) {
            Stored::Yes => walking.walks.pass(passed),
            Stored::No => {}
            Stored::Dynamic => walking.walks.built.push(Built {
                class: class.span(),
                passed,
            }),
        }
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Walking> for WalkFinder<'_, '_, '_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, walking: &mut Walking) {
        walking
            .enclosing
            .push(Enclosing::Class(self.declared(&class.name)));
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, walking: &mut Walking) {
        walking.enclosing.pop();
    }

    fn walk_in_trait(&self, used: &'ast Trait<'arena>, walking: &mut Walking) {
        walking
            .enclosing
            .push(Enclosing::Trait(self.declared(&used.name)));
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, walking: &mut Walking) {
        walking.enclosing.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, walking: &mut Walking) {
        walking
            .enclosing
            .push(Enclosing::Class(self.declared(&enumeration.name)));
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, walking: &mut Walking) {
        walking.enclosing.pop();
    }

    fn walk_in_anonymous_class(&self, class: &'ast AnonymousClass<'arena>, walking: &mut Walking) {
        let stored = class.extends.as_ref().is_some_and(|extends| {
            return extends
                .types
                .iter()
                .any(|parent| return self.storages.exactly(&self.resolved(parent)));
        });
        if stored && let Some(arguments) = &class.argument_list {
            walking.walks.pass(Passed::partial(arguments));
        }
        walking.enclosing.push(Enclosing::Unknown);
    }

    fn walk_out_anonymous_class(&self, _: &'ast AnonymousClass<'arena>, walking: &mut Walking) {
        walking.enclosing.pop();
    }

    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, walking: &mut Walking) {
        let value = match &foreach.target {
            ForeachTarget::Value(target) => target.value,
            ForeachTarget::KeyValue(target) => target.value,
        };
        if by_reference(value) {
            walking.walks.subjects.push(foreach.expression.span());
        }
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, walking: &mut Walking) {
        if function_name(call.function).is_some_and(|name| return named(name, &ARRAY_WALKERS)) {
            walking.walks.pass(Passed::walked(&call.argument_list));
        }
    }

    fn walk_in_instantiation(
        &self,
        instantiation: &'ast Instantiation<'arena>,
        walking: &mut Walking,
    ) {
        if let Some(arguments) = &instantiation.argument_list {
            self.construct(instantiation.class, Passed::of(arguments), walking);
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, walking: &mut Walking) {
        if writing_member(&call.method) {
            walking.walks.pass(Passed::of(&call.argument_list));
        }
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        walking: &mut Walking,
    ) {
        if writing_member(&call.method) {
            walking.walks.pass(Passed::of(&call.argument_list));
        }
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        walking: &mut Walking,
    ) {
        if writing_member(&call.method) {
            self.construct(call.class, Passed::of(&call.argument_list), walking);
        }
    }

    fn walk_in_partial_application(
        &self,
        partial: &'ast PartialApplication<'arena>,
        walking: &mut Walking,
    ) {
        let writes = match partial {
            PartialApplication::Function(partial) => function_name(partial.function)
                .is_none_or(|name| return named(name, &ARRAY_WALKERS)),
            PartialApplication::Method(partial) => writing_member(&partial.method),
            PartialApplication::StaticMethod(partial) => {
                writing_member(&partial.method)
                    && !matches!(self.stores(partial.class, walking), Stored::No)
            }
        };
        walking.walks.opaque |= writes;
    }

    fn walk_in_literal_string(&self, string: &'ast LiteralString<'arena>, walking: &mut Walking) {
        walking.walks.opaque |= string.value.is_some_and(|value| {
            let member = value
                .rsplit(|byte| return *byte == b':' || *byte == b'\\')
                .next()
                .unwrap_or(value);
            return named(member, &ARRAY_WALKERS) || named(member, &[EXCHANGE_ARRAY]);
        });
    }
}

pub(crate) fn walks(
    storages: &Storages<'_>,
    names: &ResolvedNames<'_>,
    program: &Program<'_>,
) -> Walks {
    let mut walking = Walking {
        enclosing: Vec::new(),
        walks: Walks::default(),
    };
    WalkFinder { storages, names }.walk_program(program, &mut walking);
    return walking.walks;
}
