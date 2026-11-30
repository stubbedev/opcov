use std::collections::BTreeMap;

use mago_allocator::LocalArena;
use mago_codex::metadata::CodebaseMetadata;
use mago_database::file::{File, HasFileId};
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_syntax::cst::{
    Argument, ArgumentList, ArrayElement, AssignmentOperator, Call, Class, ClassConstantAccess,
    ClassLikeConstantSelector, ClassLikeMember, ClassLikeMemberSelector, Expression,
    ExpressionStatement, FunctionLikeParameterList, MethodCall, Program, Property, PropertyItem,
    Return, Statement, Variable,
};
use mago_syntax::parser::parse_file;
use mago_syntax::walker::Walker;

use crate::index::Index;
use crate::routes::{middleware_handler, middleware_lifecycle};
use crate::syntax::{CLASS_CONSTANT, argument_value, class_or_string};
use crate::target::{Kind, Resolution, Target};

const HTTP_KERNEL: &str = "Illuminate\\Foundation\\Http\\Kernel";
const KERNEL_MIDDLEWARE: &[u8] = b"$middleware";
const WITH_MIDDLEWARE: &[u8] = b"withMiddleware";
const ARRAY_MERGE: &[u8] = b"array_merge";
const PARAMETERS: char = ':';
const TRUST_HOSTS: &str = "Illuminate\\Http\\Middleware\\TrustHosts";
const DEFAULT_GLOBAL: [&str; 8] = [
    "Illuminate\\Http\\Middleware\\ValidatePathEncoding",
    "Illuminate\\Foundation\\Http\\Middleware\\InvokeDeferredCallbacks",
    "Illuminate\\Http\\Middleware\\TrustProxies",
    "Illuminate\\Http\\Middleware\\HandleCors",
    "Illuminate\\Foundation\\Http\\Middleware\\PreventRequestsDuringMaintenance",
    "Illuminate\\Http\\Middleware\\ValidatePostSize",
    "Illuminate\\Foundation\\Http\\Middleware\\TrimStrings",
    "Illuminate\\Foundation\\Http\\Middleware\\ConvertEmptyStringsToNull",
];

#[derive(Debug, Clone, PartialEq, Eq)]
struct Item {
    class: String,
    resolution: Resolution,
}

impl Item {
    fn typed(class: &str) -> Self {
        return Self {
            class: class.to_owned(),
            resolution: Resolution::Typed,
        };
    }

    fn is(&self, class: &str) -> bool {
        return self
            .class
            .trim_start_matches('\\')
            .eq_ignore_ascii_case(class.trim_start_matches('\\'));
    }
}

#[derive(Debug, Default)]
struct Stack {
    prepends: Vec<Item>,
    global: Option<Vec<Item>>,
    appends: Vec<Item>,
    removals: Vec<String>,
    replacements: Vec<(String, Vec<Item>)>,
    trust_hosts: bool,
}

impl Stack {
    fn replacement(&self, class: &str) -> Option<&Vec<Item>> {
        return self
            .replacements
            .iter()
            .rev()
            .find(|(search, _)| return Item::typed(search).is(class))
            .map(|(_, replacement)| return replacement);
    }

    fn replace(&mut self, search: String, replacement: Vec<Item>) {
        self.replacements.push((search, replacement));
    }

    fn global(self) -> Vec<Item> {
        let trust_hosts = self.trust_hosts.then_some(TRUST_HOSTS);
        let base = self.global.clone().unwrap_or_else(|| {
            let defaults = DEFAULT_GLOBAL.iter().copied();
            let (first, rest) = (defaults.clone().take(2), defaults.skip(2));
            return first
                .chain(trust_hosts)
                .chain(rest)
                .map(Item::typed)
                .collect();
        });
        let replaced: Vec<Item> = base
            .into_iter()
            .flat_map(|item| {
                return self
                    .replacement(&item.class)
                    .cloned()
                    .unwrap_or_else(|| return vec![item]);
            })
            .collect();
        return self
            .prepends
            .iter()
            .cloned()
            .chain(replaced)
            .chain(self.appends.iter().cloned())
            .filter(|item| return !self.removals.iter().any(|removed| return item.is(removed)))
            .collect();
    }
}

struct ClassNames<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Vec<String>> for ClassNames<'_, 'arena> {
    fn walk_in_class_constant_access(
        &self,
        access: &'ast ClassConstantAccess<'arena>,
        found: &mut Vec<String>,
    ) {
        let (ClassLikeConstantSelector::Identifier(constant), Expression::Identifier(class)) =
            (&access.constant, access.class)
        else {
            return;
        };
        if constant.value.eq_ignore_ascii_case(CLASS_CONSTANT) {
            found.push(String::from_utf8_lossy(self.names.get(class)).into_owned());
        }
    }
}

struct State {
    variables: BTreeMap<Vec<u8>, Vec<Item>>,
    stack: Stack,
}

struct Reader<'r, 'arena> {
    names: &'r ResolvedNames<'arena>,
    parameter: Vec<u8>,
}

fn argument<'a, 'arena>(
    list: &'a ArgumentList<'arena>,
    position: usize,
    name: &str,
) -> Option<&'a Expression<'arena>> {
    return list
        .arguments
        .iter()
        .enumerate()
        .find_map(|(at, argument)| {
            return match argument {
                Argument::Named(named) if named.name.value == name.as_bytes() => Some(named.value),
                Argument::Positional(positional) if at == position => Some(positional.value),
                Argument::Named(_) | Argument::Positional(_) => None,
            };
        });
}

fn weakest(items: Vec<Item>, resolution: Resolution) -> Vec<Item> {
    return items
        .into_iter()
        .map(|item| {
            return Item {
                resolution: item.resolution.max(resolution),
                ..item
            };
        })
        .collect();
}

impl Reader<'_, '_> {
    fn items(
        &self,
        state: &State,
        expression: &Expression<'_>,
        resolution: Resolution,
    ) -> Vec<Item> {
        if let Some(class) = class_or_string(self.names, expression) {
            let class = class
                .split_once(PARAMETERS)
                .map_or(class.as_str(), |(class, _)| return class);
            return vec![Item {
                class: class.to_owned(),
                resolution,
            }];
        }
        let elements = match expression.unparenthesized() {
            Expression::Array(array) => Some(array.elements.as_slice()),
            Expression::LegacyArray(array) => Some(array.elements.as_slice()),
            _ => None,
        };
        if let Some(elements) = elements {
            return elements
                .iter()
                .flat_map(|element| {
                    return match element {
                        ArrayElement::Value(element) => {
                            self.items(state, element.value, resolution)
                        }
                        ArrayElement::Variadic(element) => {
                            self.items(state, element.value, resolution)
                        }
                        ArrayElement::KeyValue(element) => {
                            self.items(state, element.value, resolution)
                        }
                        ArrayElement::Missing(_) => Vec::new(),
                    };
                })
                .collect();
        }
        match expression.unparenthesized() {
            Expression::Variable(Variable::Direct(variable)) => {
                if let Some(items) = state.variables.get(variable.name) {
                    return weakest(items.clone(), resolution);
                }
            }
            Expression::Call(Call::Function(call)) => {
                if let Expression::Identifier(function) = call.function
                    && function.value().eq_ignore_ascii_case(ARRAY_MERGE)
                {
                    return call
                        .argument_list
                        .arguments
                        .iter()
                        .flat_map(|argument| {
                            return self.items(state, argument_value(argument), resolution);
                        })
                        .collect();
                }
            }
            _ => {}
        }
        let mut found = Vec::new();
        ClassNames { names: self.names }.walk_expression(expression, &mut found);
        return found
            .into_iter()
            .map(|class| {
                return Item {
                    class,
                    resolution: Resolution::ByName,
                };
            })
            .collect();
    }

    fn chain<'c, 'arena>(
        &self,
        mut expression: &'c Expression<'arena>,
    ) -> Option<Vec<&'c MethodCall<'arena>>> {
        let mut calls = Vec::new();
        loop {
            match expression.unparenthesized() {
                Expression::Call(Call::Method(call)) => {
                    calls.push(call);
                    expression = call.object;
                }
                Expression::Variable(Variable::Direct(variable))
                    if variable.name == self.parameter.as_slice() =>
                {
                    calls.reverse();
                    return Some(calls);
                }
                _ => return None,
            }
        }
    }

    fn call(&self, state: &mut State, call: &MethodCall<'_>, resolution: Resolution) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let list = &call.argument_list;
        let items = |position: usize, name: &str, state: &State| {
            return argument(list, position, name).map_or_else(Vec::new, |value| {
                return self.items(state, value, resolution);
            });
        };
        let search = argument(list, 0, "search").and_then(|search| {
            return class_or_string(self.names, search);
        });
        match String::from_utf8_lossy(method.value)
            .to_ascii_lowercase()
            .as_str()
        {
            "use" => state.stack.global = Some(items(0, "middleware", state)),
            "append" => {
                let appended = items(0, "middleware", state);
                state.stack.appends.extend(appended);
            }
            "prepend" => {
                let mut prepended = items(0, "middleware", state);
                prepended.append(&mut state.stack.prepends);
                state.stack.prepends = prepended;
            }
            "remove" if resolution == Resolution::Typed => {
                let removed = items(0, "middleware", state)
                    .into_iter()
                    .filter(|item| return item.resolution == Resolution::Typed)
                    .map(|item| return item.class);
                state.stack.removals.extend(removed);
            }
            "replace" => {
                if let Some(search) = search {
                    let replacement = items(1, "replace", state);
                    state.stack.replace(search, replacement);
                }
            }
            inserted @ ("insertbefore" | "insertafter") => {
                if let Some(search) = search {
                    let added = items(1, "middleware", state);
                    let existing = state
                        .stack
                        .replacement(&search)
                        .cloned()
                        .unwrap_or_else(|| return vec![Item::typed(&search)]);
                    let replacement = if inserted == "insertbefore" {
                        added.into_iter().chain(existing).collect()
                    } else {
                        existing.into_iter().chain(added).collect()
                    };
                    state.stack.replace(search, replacement);
                }
            }
            "trusthosts" => state.stack.trust_hosts = true,
            _ => {}
        }
    }

    fn expression(&self, state: &mut State, expression: &Expression<'_>, resolution: Resolution) {
        if let Expression::Assignment(assignment) = expression.unparenthesized()
            && matches!(assignment.operator, AssignmentOperator::Assign(_))
            && let Expression::Variable(Variable::Direct(variable)) = assignment.lhs
        {
            let items = self.items(state, assignment.rhs, resolution);
            state.variables.insert(variable.name.to_vec(), items);
            return;
        }
        let Some(calls) = self.chain(expression) else {
            return;
        };
        for call in calls {
            self.call(state, call, resolution);
        }
    }

    fn statements(&self, state: &mut State, statements: &[Statement<'_>]) {
        for statement in statements {
            match statement {
                Statement::Expression(statement) => {
                    self.expression(state, statement.expression, Resolution::Typed);
                }
                Statement::Return(Return {
                    value: Some(value), ..
                }) => self.expression(state, value, Resolution::Typed),
                other => Nested { reader: self }.walk_statement(other, state),
            }
        }
    }
}

struct Nested<'n, 'r, 'arena> {
    reader: &'n Reader<'r, 'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, State> for Nested<'_, '_, 'arena> {
    fn walk_in_statement_expression(
        &self,
        statement: &'ast ExpressionStatement<'arena>,
        state: &mut State,
    ) {
        self.reader
            .expression(state, statement.expression, Resolution::ByName);
    }
}

fn parameter(list: &FunctionLikeParameterList<'_>) -> Option<Vec<u8>> {
    return list
        .parameters
        .first()
        .map(|parameter| return parameter.variable.name.to_vec());
}

#[derive(Default)]
struct Configured {
    stack: Option<Stack>,
}

struct Configurer<'c, 'arena> {
    names: &'c ResolvedNames<'arena>,
}

impl<'ast, 'arena> Walker<'ast, 'arena, Configured> for Configurer<'_, 'arena> {
    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, configured: &mut Configured) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        if !method.value.eq_ignore_ascii_case(WITH_MIDDLEWARE) {
            return;
        }
        let mut state = State {
            variables: BTreeMap::new(),
            stack: Stack::default(),
        };
        match argument(&call.argument_list, 0, "callback").map(Expression::unparenthesized) {
            Some(Expression::Closure(closure)) => {
                if let Some(parameter) = parameter(&closure.parameter_list) {
                    Reader {
                        names: self.names,
                        parameter,
                    }
                    .statements(&mut state, closure.body.statements.as_slice());
                }
            }
            Some(Expression::ArrowFunction(arrow)) => {
                if let Some(parameter) = parameter(&arrow.parameter_list) {
                    Reader {
                        names: self.names,
                        parameter,
                    }
                    .expression(
                        &mut state,
                        arrow.expression,
                        Resolution::Typed,
                    );
                }
            }
            Some(other) => {
                let mut found = Vec::new();
                ClassNames { names: self.names }.walk_expression(other, &mut found);
                state.stack.appends.extend(found.into_iter().map(|class| {
                    return Item {
                        class,
                        resolution: Resolution::ByName,
                    };
                }));
            }
            None => {}
        }
        configured.stack = Some(state.stack);
    }
}

struct KernelReader<'k, 'arena> {
    names: &'k ResolvedNames<'arena>,
    kernels: &'k [String],
}

impl<'ast, 'arena> Walker<'ast, 'arena, Vec<Item>> for KernelReader<'_, 'arena> {
    fn walk_in_class(&self, class: &'ast Class<'arena>, found: &mut Vec<Item>) {
        let name = String::from_utf8_lossy(self.names.get(&class.name)).into_owned();
        if !self
            .kernels
            .iter()
            .any(|kernel| return kernel.eq_ignore_ascii_case(&name))
        {
            return;
        }
        let state = State {
            variables: BTreeMap::new(),
            stack: Stack::default(),
        };
        let reader = Reader {
            names: self.names,
            parameter: Vec::new(),
        };
        for member in &class.members {
            let ClassLikeMember::Property(Property::Plain(property)) = member else {
                continue;
            };
            for item in &property.items {
                if let PropertyItem::Concrete(item) = item
                    && item.variable.name == KERNEL_MIDDLEWARE
                {
                    found.extend(reader.items(&state, item.value, Resolution::Typed));
                }
            }
        }
    }
}

fn with_names<R>(file: &File, inspect: impl FnOnce(&Program<'_>, &ResolvedNames<'_>) -> R) -> R {
    let arena = LocalArena::new();
    let program = parse_file(&arena, file);
    let names = NameResolver::new(&arena).resolve(program);
    return inspect(program, &names);
}

fn kernels(metadata: &CodebaseMetadata) -> Vec<String> {
    let mut kernels: Vec<String> = metadata
        .class_likes
        .values()
        .filter(|class| {
            return !class.flags.is_abstract()
                && metadata.is_instance_of(class.name.as_bytes(), HTTP_KERNEL.as_bytes());
        })
        .map(|class| return class.original_name.to_string())
        .collect();
    kernels.sort();
    return kernels;
}

fn global_middleware(index: &Index) -> Vec<Item> {
    let configured = index.bootstrap.as_ref().and_then(|bootstrap| {
        return with_names(bootstrap, |program, names| {
            let mut configured = Configured::default();
            Configurer { names }.walk_program(program, &mut configured);
            return configured.stack;
        });
    });
    if let Some(stack) = configured {
        return stack.global();
    }
    let kernels = kernels(&index.metadata);
    let files: Vec<&File> = kernels
        .iter()
        .filter_map(|kernel| return index.metadata.get_class_like(kernel.as_bytes()))
        .filter_map(|class| {
            return index
                .sources
                .iter()
                .find(|source| return source.file.file_id() == class.span.file_id);
        })
        .map(|source| return &source.file)
        .collect();
    return files
        .into_iter()
        .flat_map(|file| {
            return with_names(file, |program, names| {
                let mut found = Vec::new();
                KernelReader {
                    names,
                    kernels: &kernels,
                }
                .walk_program(program, &mut found);
                return found;
            });
        })
        .collect();
}

#[derive(Debug, Default)]
pub(super) struct GlobalMiddleware {
    entered: BTreeMap<(String, String), BTreeMap<String, Resolution>>,
}

impl GlobalMiddleware {
    pub(super) fn of(index: &Index) -> Self {
        let mut entered: BTreeMap<(String, String), BTreeMap<String, Resolution>> = BTreeMap::new();
        for item in global_middleware(index) {
            let class = index
                .metadata
                .get_class_like(item.class.as_bytes())
                .map_or_else(
                    || return item.class.trim_start_matches('\\').to_owned(),
                    |class| return class.original_name.to_string(),
                );
            let handler = middleware_handler(&index.metadata, &class);
            for (declaring, method) in handler
                .into_iter()
                .chain(middleware_lifecycle(&index.metadata, &class))
            {
                entered
                    .entry((declaring.to_ascii_lowercase(), method.to_owned()))
                    .or_default()
                    .entry(class.clone())
                    .and_modify(|kept| *kept = (*kept).min(item.resolution))
                    .or_insert(item.resolution);
            }
        }
        return Self { entered };
    }

    pub(super) fn entering(&self, target: &Target) -> Vec<(String, Resolution)> {
        let (Kind::Method, Some(class)) = (target.kind, target.class.as_deref()) else {
            return Vec::new();
        };
        return self
            .entered
            .get(&(
                class.to_ascii_lowercase(),
                target.member.to_ascii_lowercase(),
            ))
            .map_or_else(Vec::new, |middleware| {
                return middleware
                    .iter()
                    .map(|(class, resolution)| return (class.clone(), *resolution))
                    .collect();
            });
    }
}
