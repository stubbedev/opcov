use std::collections::BTreeSet;

use mago_codex::metadata::CodebaseMetadata;
use mago_names::ResolvedNames;
use mago_syntax::cst::{
    AnonymousClass, Argument, ArgumentList, ArrayElement, Class, ClassLikeMemberSelector, Enum,
    Expression, FunctionCall, Instantiation, MethodCall, NullSafeMethodCall, PartialArgument,
    Program, StaticMethodCall, Trait,
};
use mago_syntax::walker::Walker;
use serde::{Deserialize, Serialize};

use crate::syntax::{argument_value, class_constant, string_literal};

const CONSTRUCTOR: &[u8] = b"__construct";
const MAKERS: [&[u8]; 2] = [b"make", b"makeWith"];
const RESOLVERS: [&[u8]; 2] = [b"app", b"resolve"];
const PARAMETERS: &[u8] = b"parameters";

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Made {
    Class(String),
    Descendants(String),
    ParentOf(String),
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Serialize, Deserialize)]
enum Construction {
    New {
        made: Made,
        arity: Option<usize>,
    },
    Make {
        made: Made,
        names: Option<BTreeSet<String>>,
    },
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct Built(BTreeSet<Construction>);

pub(crate) struct Injected<'p> {
    pub(crate) class: &'p str,
    pub(crate) parameter: &'p str,
    pub(crate) required: usize,
}

fn is(codebase: &CodebaseMetadata, child: &str, parent: &str) -> bool {
    return child.eq_ignore_ascii_case(parent)
        || codebase.is_instance_of(child.as_bytes(), parent.as_bytes());
}

fn inherits_constructor(codebase: &CodebaseMetadata, from: &str, class: &str) -> bool {
    return codebase
        .get_declaring_method_class(from.as_bytes(), CONSTRUCTOR)
        .is_some_and(|declaring| {
            return declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
        });
}

impl Made {
    fn builds(&self, codebase: &CodebaseMetadata, class: &str) -> bool {
        return match self {
            Self::Class(made) => {
                made.eq_ignore_ascii_case(class)
                    || is(codebase, made, class) && inherits_constructor(codebase, made, class)
            }
            Self::Descendants(made) => {
                is(codebase, class, made)
                    || is(codebase, made, class) && inherits_constructor(codebase, made, class)
            }
            Self::ParentOf(child) => codebase
                .get_class_like(child.as_bytes())
                .and_then(|child| return child.direct_parent_class)
                .is_some_and(|parent| {
                    return parent.as_bytes().eq_ignore_ascii_case(class.as_bytes());
                }),
            Self::Unknown => true,
        };
    }
}

impl Built {
    pub(crate) fn extend(&mut self, other: Self) {
        self.0.extend(other.0);
    }

    pub(crate) fn passes(&self, codebase: &CodebaseMetadata, injected: &Injected<'_>) -> bool {
        return self.0.iter().any(|construction| {
            return match construction {
                Construction::New { made, arity } => {
                    made.builds(codebase, injected.class)
                        && (!matches!(made, Made::Unknown)
                            || arity.is_none_or(|arity| return arity >= injected.required))
                }
                Construction::Make { made, names } => {
                    made.builds(codebase, injected.class)
                        && names
                            .as_ref()
                            .is_none_or(|names| return names.contains(injected.parameter))
                }
            };
        });
    }
}

fn text(bytes: &[u8]) -> String {
    return String::from_utf8_lossy(bytes).into_owned();
}

fn arity(arguments: Option<&ArgumentList<'_>>) -> Option<usize> {
    let Some(arguments) = arguments else {
        return Some(0);
    };
    let mut count = 0_usize;
    for argument in &arguments.arguments {
        match argument {
            Argument::Positional(positional) if positional.ellipsis.is_some() => return None,
            Argument::Positional(_) | Argument::Named(_) => count = count.saturating_add(1),
        }
    }
    return Some(count);
}

fn keys(expression: &Expression<'_>) -> Option<BTreeSet<String>> {
    let elements = match expression.unparenthesized() {
        Expression::Array(array) => array.elements.as_slice(),
        Expression::LegacyArray(array) => array.elements.as_slice(),
        _ => return None,
    };
    return elements
        .iter()
        .map(|element| {
            return match element {
                ArrayElement::KeyValue(pair) => string_literal(pair.key.unparenthesized()),
                ArrayElement::Value(_) | ArrayElement::Variadic(_) | ArrayElement::Missing(_) => {
                    None
                }
            };
        })
        .collect();
}

#[derive(Default)]
struct Collecting {
    classes: Vec<Option<String>>,
    built: Built,
}

impl Collecting {
    fn own(&self) -> Option<&String> {
        return self.classes.last().and_then(Option::as_ref);
    }

    fn record(&mut self, construction: Construction) {
        self.built.0.insert(construction);
    }
}

struct Collector<'n, 'arena> {
    names: &'n ResolvedNames<'arena>,
}

impl Collector<'_, '_> {
    fn enter(&self, name: &mago_syntax::cst::LocalIdentifier<'_>, collecting: &mut Collecting) {
        collecting
            .classes
            .push(Some(text(self.names.resolve(name).unwrap_or(name.value))));
    }

    fn made(&self, class: &Expression<'_>, collecting: &Collecting) -> Made {
        let own = collecting.own().cloned();
        return match class {
            Expression::Identifier(identifier) => Made::Class(text(self.names.get(identifier))),
            Expression::Self_(_) => own.map_or(Made::Unknown, Made::Class),
            Expression::Static(_) => own.map_or(Made::Unknown, Made::Descendants),
            Expression::Parent(_) => own.map_or(Made::Unknown, Made::ParentOf),
            Expression::AnonymousClass(anonymous) => Self::extended(anonymous, self.names),
            _ => Made::Unknown,
        };
    }

    fn extended(anonymous: &AnonymousClass<'_>, names: &ResolvedNames<'_>) -> Made {
        return anonymous
            .extends
            .as_ref()
            .and_then(|extends| return extends.types.first())
            .map_or(Made::Unknown, |parent| {
                return Made::Class(text(names.get(parent)));
            });
    }

    fn made_with_parameters(&self, arguments: &ArgumentList<'_>, collecting: &mut Collecting) {
        let Some(first) = arguments.arguments.first() else {
            return;
        };
        let parameters = arguments
            .arguments
            .iter()
            .enumerate()
            .find_map(|(position, argument)| {
                return match argument {
                    Argument::Positional(positional) if position == 1 => Some(positional.value),
                    Argument::Named(named) if named.name.value == PARAMETERS => Some(named.value),
                    Argument::Positional(_) | Argument::Named(_) => None,
                };
            });
        let Some(parameters) = parameters else {
            return;
        };
        let made = class_constant(self.names, argument_value(first))
            .or_else(|| return string_literal(argument_value(first).unparenthesized()))
            .map_or(Made::Unknown, Made::Class);
        collecting.record(Construction::Make {
            made,
            names: keys(parameters),
        });
    }
}

const fn literal_method<'s>(selector: &ClassLikeMemberSelector<'s>) -> Option<&'s [u8]> {
    return match selector {
        ClassLikeMemberSelector::Identifier(identifier) => Some(identifier.value),
        ClassLikeMemberSelector::Variable(_)
        | ClassLikeMemberSelector::Expression(_)
        | ClassLikeMemberSelector::Missing(_) => None,
    };
}

fn makes(selector: &ClassLikeMemberSelector<'_>) -> bool {
    return literal_method(selector).is_some_and(|method| {
        return MAKERS
            .iter()
            .any(|maker| return method.eq_ignore_ascii_case(maker));
    });
}

fn short_name(name: &[u8]) -> &[u8] {
    return name
        .rsplit(|byte| return *byte == b'\\')
        .next()
        .unwrap_or(name);
}

impl<'ast, 'arena> Walker<'ast, 'arena, Collecting> for Collector<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, collecting: &mut Collecting) {
        self.enter(&class.name, collecting);
    }

    fn walk_out_class(&self, _: &'ast Class<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.push(None);
    }

    fn walk_out_trait(&self, _: &'ast Trait<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_enum(&self, enumeration: &'ast Enum<'arena>, collecting: &mut Collecting) {
        self.enter(&enumeration.name, collecting);
    }

    fn walk_out_enum(&self, _: &'ast Enum<'arena>, collecting: &mut Collecting) {
        collecting.classes.pop();
    }

    fn walk_in_anonymous_class(
        &self,
        anonymous: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        let made = Self::extended(anonymous, self.names);
        if made != Made::Unknown {
            let arity = anonymous
                .argument_list
                .as_ref()
                .map_or(Some(0), |arguments| {
                    let mut count = 0_usize;
                    for argument in &arguments.arguments {
                        match argument {
                            PartialArgument::Positional(positional)
                                if positional.ellipsis.is_some() =>
                            {
                                return None;
                            }
                            _ => count = count.saturating_add(1),
                        }
                    }
                    return Some(count);
                });
            collecting.record(Construction::New { made, arity });
        }
        collecting.classes.push(None);
    }

    fn walk_out_anonymous_class(
        &self,
        _: &'ast AnonymousClass<'arena>,
        collecting: &mut Collecting,
    ) {
        collecting.classes.pop();
    }

    fn walk_in_instantiation(&self, new: &'ast Instantiation<'arena>, collecting: &mut Collecting) {
        if matches!(new.class, Expression::AnonymousClass(_)) {
            return;
        }
        let made = self.made(new.class, collecting);
        collecting.record(Construction::New {
            made,
            arity: arity(new.argument_list.as_ref()),
        });
    }

    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        let constructs = literal_method(&call.method)
            .is_some_and(|method| return method.eq_ignore_ascii_case(CONSTRUCTOR));
        if constructs && matches!(call.class, Expression::Parent(_)) {
            let made = collecting
                .own()
                .cloned()
                .map_or(Made::Unknown, Made::ParentOf);
            collecting.record(Construction::New {
                made,
                arity: arity(Some(&call.argument_list)),
            });
            return;
        }
        if makes(&call.method) {
            self.made_with_parameters(&call.argument_list, collecting);
        }
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, collecting: &mut Collecting) {
        if makes(&call.method) {
            self.made_with_parameters(&call.argument_list, collecting);
        }
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        collecting: &mut Collecting,
    ) {
        if makes(&call.method) {
            self.made_with_parameters(&call.argument_list, collecting);
        }
    }

    fn walk_in_function_call(&self, call: &'ast FunctionCall<'arena>, collecting: &mut Collecting) {
        let Expression::Identifier(identifier) = call.function else {
            return;
        };
        let name = short_name(identifier.value());
        if RESOLVERS
            .iter()
            .any(|resolver| return name.eq_ignore_ascii_case(resolver))
        {
            self.made_with_parameters(&call.argument_list, collecting);
        }
    }
}

pub(super) fn collect(names: &ResolvedNames<'_>, program: &Program<'_>) -> Built {
    let mut collecting = Collecting::default();
    Collector { names }.walk_program(program, &mut collecting);
    return collecting.built;
}
