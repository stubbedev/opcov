use std::collections::BTreeSet;
use std::path::PathBuf;
use std::sync::LazyLock;

use super::pattern::{
    Anchor, Pattern, Set, anchor, any, class, group, lazy_plus, lazy_star, lit, not_behind, one_of,
    opt, plus, seq, space, star, word,
};
use super::php::{Region, balanced, regions};
use super::text::{Build, Text};
use super::{
    CompileError, ConditionPart, Custom, DirectiveReference, EchoFormat, Environment, Handler,
    Location, Lookup, Piece, Recognition, References, Stringables, components, livewire, wire,
};

pub(crate) static VERBATIM: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        not_behind(lit("@"), 1),
        lit("@verbatim"),
        group(1, star(space())),
        group(2, lazy_star(any())),
        lit("@endverbatim"),
    ]));
});

static PHP_BLOCK: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        not_behind(lit("@"), 1),
        lit("@php"),
        group(1, lazy_star(any())),
        lit("@endphp"),
    ]));
});

pub(crate) static COMMENT: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([lit("{{--"), group(1, lazy_star(any())), lit("--}}")]));
});

static RAW_PLACEHOLDER: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("@__raw_block_"),
        group(1, plus(class(Set::digit()))),
        lit("__@"),
    ]));
});

static STATEMENT: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        anchor(Anchor::NonWordBoundary),
        lit("@"),
        group(
            1,
            seq([
                opt(lit("@")),
                plus(word()),
                opt(seq([lit("::"), plus(word())])),
            ]),
        ),
        group(2, star(one_of(" \t"))),
        opt(group(
            3,
            seq([lit("("), group(4, lazy_star(any())), lit(")")]),
        )),
    ]));
});

fn echo(open: &str, close: &str) -> Pattern {
    return Pattern::new(seq([
        opt(group(1, lit("@"))),
        lit(open),
        star(space()),
        group(2, lazy_plus(any())),
        star(space()),
        lit(close),
        opt(group(3, seq([opt(lit("\r")), lit("\n")]))),
    ]));
}

static RAW_ECHO: LazyLock<Pattern> = LazyLock::new(|| return echo("{!!", "!!}"));
static REGULAR_ECHO: LazyLock<Pattern> = LazyLock::new(|| return echo("{{", "}}"));
static ESCAPED_ECHO: LazyLock<Pattern> = LazyLock::new(|| return echo("{{{", "}}}"));

#[derive(Debug, Clone)]
pub(crate) struct Statement {
    pub(crate) whole: Text,
    pub(crate) name: Text,
    pub(crate) whitespace: Text,
    pub(crate) arguments: Option<Text>,
    pub(crate) inner: Option<Text>,
}

struct Forward {
    done: Text,
    directives: Vec<usize>,
    rest: Text,
    cursor: usize,
}

impl Forward {
    const fn global(&self, rest_index: usize) -> usize {
        return self
            .done
            .len()
            .saturating_add(rest_index.saturating_sub(self.cursor));
    }

    fn append(&mut self, piece: &Text) {
        let base = self.done.len();
        self.directives.extend(
            piece
                .bytes()
                .iter()
                .enumerate()
                .filter(|(_, byte)| return **byte == b'@')
                .map(|(offset, _)| return base.saturating_add(offset)),
        );
        self.done.push(piece);
    }

    fn first(&self, needle: &[u8]) -> Option<usize> {
        let in_done = if needle.first() == Some(&b'@') {
            self.directives.iter().copied().find(|start| {
                return self
                    .done
                    .bytes()
                    .get(*start..)
                    .is_some_and(|rest| return rest.starts_with(needle));
            })
        } else {
            self.done.find(needle, 0)
        };
        if let Some(found) = in_done {
            return Some(found);
        }
        let overlap = needle.len().saturating_sub(1);
        let window_start = self.done.len().saturating_sub(overlap);
        let mut window = self.done.from(window_start).bytes().to_vec();
        window.extend_from_slice(
            self.rest
                .bytes()
                .get(self.cursor..self.cursor.saturating_add(overlap).min(self.rest.len()))
                .unwrap_or_default(),
        );
        if let Some(found) = super::text::find(&window, needle, 0) {
            return Some(window_start.saturating_add(found));
        }
        return self
            .rest
            .find(needle, self.cursor)
            .map(|found| return self.global(found));
    }

    fn until_parenthesis(&self, start: usize) -> (Text, u32) {
        let done_length = self.done.len();
        let mut segment = Text::default();
        let rest_start = if start < done_length {
            let piece = self.done.from(start);
            if let Some(closing) = piece.find(b")", 0) {
                return (piece.to(closing), piece.origin(closing));
            }
            segment.push(&piece);
            self.cursor
        } else {
            self.cursor
                .saturating_add(start.saturating_sub(done_length))
        };
        let tail = self.rest.find(b")", rest_start).unwrap_or(self.rest.len());
        segment.push(&self.rest.slice(rest_start..tail));
        return (segment, self.rest.origin(tail));
    }

    fn replace_first(&mut self, needle: &[u8], replacement: &Text) {
        if let Some(found) = self.rest.find(needle, self.cursor) {
            let skipped = self.rest.slice(self.cursor..found);
            self.append(&skipped);
            self.append(replacement);
            self.cursor = found.saturating_add(needle.len());
            return;
        }
        let mut full = std::mem::take(&mut self.done);
        self.directives.clear();
        full.push(&self.rest.from(self.cursor));
        self.rest = full;
        self.cursor = 0;
    }

    fn finish(mut self) -> Text {
        self.done.push(&self.rest.from(self.cursor));
        return self.done;
    }
}

pub(crate) fn statements(
    template: &Text,
    mut handler: impl FnMut(&Statement) -> Result<Text, CompileError>,
) -> Result<Text, CompileError> {
    let mut found: Vec<Option<Statement>> = STATEMENT
        .all(template.bytes())?
        .into_iter()
        .map(|captures| {
            return Some(Statement {
                whole: captures.or_empty(template, 0),
                name: captures.or_empty(template, 1),
                whitespace: captures.or_empty(template, 2),
                arguments: captures.text(template, 3).filter(Text::truthy),
                inner: captures.text(template, 4).filter(Text::truthy),
            });
        })
        .collect();
    let mut current = Forward {
        done: Text::default(),
        directives: Vec::new(),
        rest: template.clone(),
        cursor: 0,
    };
    let mut index = 0;
    while let Some(Some(matched)) = found.get(index) {
        let mut statement = matched.clone();
        while statement.inner.is_some()
            && statement.whole.ends_with(b")")
            && !balanced(statement.whole.bytes())
        {
            let Some(position) = current.first(statement.whole.bytes()) else {
                break;
            };
            let (rest, parenthesis) =
                current.until_parenthesis(position.saturating_add(statement.whole.len()));
            let mut closed = rest.clone();
            closed.push_str(")", parenthesis);
            let swallowed = found
                .get(index.saturating_add(1))
                .and_then(Option::as_ref)
                .is_some_and(|next| return closed.contains(next.whole.bytes()));
            if swallowed {
                if let Some(slot) = found.get_mut(index.saturating_add(1)) {
                    *slot = None;
                }
                index = index.saturating_add(1);
            }
            statement.whole.push(&closed);
            if let Some(arguments) = statement.arguments.as_mut() {
                arguments.push(&closed);
            }
            if let Some(inner) = statement.inner.as_mut() {
                inner.push(&rest);
            }
        }
        let replacement = handler(&statement)?;
        current.replace_first(statement.whole.bytes(), &replacement);
        index = index.saturating_add(1);
    }
    return Ok(current.finish());
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Echo {
    pub(crate) format: EchoFormat,
    pub(crate) stringables: Stringables,
}

fn wrap_in_echo_handler(value: &Text, echo: Echo) -> Text {
    let trimmed = value.trim();
    let unwrapped = if value.ends_with(b";") {
        trimmed.before_last(b";")
    } else {
        trimmed
    };
    return match echo.stringables {
        Stringables::Absent => unwrapped,
        Stringables::Registered => Build::at(value.origin(0))
            .lit("$__bladeCompiler->applyEchoHandler(")
            .add(&unwrapped)
            .lit(")")
            .done(),
    };
}

fn doubled_newline(captures: &super::pattern::Captures, text: &Text) -> Text {
    let newline = captures.or_empty(text, 3);
    return Text::concat(&[&newline, &newline]);
}

pub(crate) fn raw_echos(value: &Text, echo: Echo) -> Result<Text, CompileError> {
    return RAW_ECHO.replace(value, |captures| {
        let whole = captures.or_empty(value, 0);
        if captures.matched(1) {
            return Ok(whole.from(1));
        }
        let expression = wrap_in_echo_handler(&captures.or_empty(value, 2), echo);
        return Ok(Build::at(whole.origin(0))
            .lit("<?php echo ")
            .add(&expression)
            .lit("; ?>")
            .add(&doubled_newline(captures, value))
            .done());
    });
}

pub(crate) fn escaped_echos(value: &Text, echo: Echo) -> Result<Text, CompileError> {
    return ESCAPED_ECHO.replace(value, |captures| {
        let whole = captures.or_empty(value, 0);
        if captures.matched(1) {
            return Ok(whole);
        }
        let expression = wrap_in_echo_handler(&captures.or_empty(value, 2), echo);
        return Ok(Build::at(whole.origin(0))
            .lit("<?php echo e(")
            .add(&expression)
            .lit("); ?>")
            .add(&doubled_newline(captures, value))
            .done());
    });
}

pub(crate) fn regular_echos(value: &Text, echo: Echo) -> Result<Text, CompileError> {
    return REGULAR_ECHO.replace(value, |captures| {
        let whole = captures.or_empty(value, 0);
        if captures.matched(1) {
            return Ok(whole.from(1));
        }
        let expression = wrap_in_echo_handler(&captures.or_empty(value, 2), echo);
        let suffix = match echo.format {
            EchoFormat::Escaped => ")",
            EchoFormat::DoubleEncoded => ", true)",
            EchoFormat::NotDoubleEncoded => ", false)",
        };
        return Ok(Build::at(whole.origin(0))
            .lit("<?php echo e(")
            .add(&expression)
            .lit(suffix)
            .lit("; ?>")
            .add(&doubled_newline(captures, value))
            .done());
    });
}

pub(crate) fn compile_echos(value: &Text, echo: Echo) -> Result<Text, CompileError> {
    let raw = raw_echos(value, echo)?;
    let escaped = escaped_echos(&raw, echo)?;
    return regular_echos(&escaped, echo);
}

pub(crate) fn compile_comments(value: &Text) -> Result<Text, CompileError> {
    return COMMENT.replace(value, |_| return Ok(Text::default()));
}

fn is_raw_placeholder(name: &str) -> bool {
    return name
        .strip_prefix("__raw_block_")
        .and_then(|rest| return rest.strip_suffix("__"))
        .is_some_and(|digits| {
            return !digits.is_empty() && digits.bytes().all(|byte| return byte.is_ascii_digit());
        });
}

#[derive(Debug, Clone)]
pub(crate) struct PendingIsland {
    pub(crate) token: String,
    pub(crate) source: Text,
    pub(crate) path: PathBuf,
}

#[derive(Debug)]
pub(crate) struct Compiler<'c> {
    pub(crate) environment: &'c Environment,
    pub(crate) lookup: &'c dyn Lookup,
    pub(crate) path: Option<&'c str>,
    pub(crate) template: &'c [u8],
    lines: &'c [u32],
    footer: Vec<Text>,
    raw_blocks: Vec<Text>,
    pub(crate) first_case_in_switch: bool,
    pub(crate) for_else_counter: i64,
    pub(crate) last_section: Option<String>,
    pub(crate) last_fragment: Option<String>,
    pub(crate) component_hashes: Vec<String>,
    pub(crate) once_counter: u32,
    pub(crate) depth: u32,
    pub(crate) references: References,
    pub(crate) generated: BTreeSet<u32>,
    pub(crate) livewire_path_hash: Option<u32>,
    pub(crate) livewire_keys: u32,
    pub(crate) livewire_scripts: u32,
    pub(crate) islands: Vec<PendingIsland>,
}

impl std::fmt::Debug for dyn Lookup + '_ {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        return formatter.write_str("Lookup");
    }
}

impl<'c> Compiler<'c> {
    pub(crate) fn new(
        environment: &'c Environment,
        lookup: &'c dyn Lookup,
        path: Option<&'c str>,
        template: &'c [u8],
        lines: &'c [u32],
    ) -> Self {
        return Self {
            environment,
            lookup,
            path,
            template,
            lines,
            footer: Vec::new(),
            raw_blocks: Vec::new(),
            first_case_in_switch: true,
            for_else_counter: 0,
            last_section: None,
            last_fragment: None,
            component_hashes: Vec::new(),
            once_counter: 0,
            depth: 0,
            references: References::default(),
            generated: BTreeSet::new(),
            livewire_path_hash: None,
            livewire_keys: 0,
            livewire_scripts: 0,
            islands: Vec::new(),
        };
    }

    pub(crate) fn finish(self) -> (References, Vec<PendingIsland>) {
        let mut references = self.references;
        references
            .views
            .sort_by_key(|reference| return reference.location);
        references
            .components
            .sort_by_key(|reference| return reference.location);
        references
            .livewire
            .sort_by_key(|reference| return reference.location);
        references
            .wire
            .sort_by_key(|reference| return reference.location);
        references
            .injections
            .sort_by_key(|reference| return reference.location);
        references
            .abilities
            .sort_by_key(|reference| return reference.location);
        references
            .directives
            .sort_by_key(|reference| return reference.location);
        return (references, self.islands);
    }

    pub(crate) fn location(&self, origin: u32) -> Location {
        return super::location(self.lines, origin);
    }

    pub(crate) const fn echo(&self) -> Echo {
        return Echo {
            format: self.environment.echo,
            stringables: self.environment.stringables,
        };
    }

    pub(crate) fn compile_string(&mut self, value: Text) -> Result<Text, CompileError> {
        self.footer.clear();
        self.depth = self.depth.saturating_add(1);
        let top = self.depth == 1;
        let mut value = value;
        if self.environment.livewire.is_some() {
            value = livewire::islands(self, &value)?;
        }
        value = self.store_uncompiled_blocks(&value)?;
        let uncommented = compile_comments(&value)?;
        if top {
            wire::scan(self, &uncommented)?;
        }
        value = components::compile(self, &uncommented)?;
        if self.environment.livewire.is_some() {
            value = livewire::precompile(self, &value)?;
        }
        let mut result = Text::default();
        for (region, range) in regions(value.bytes(), self.environment.short_open_tag)? {
            let piece = value.slice(range);
            match region {
                Region::Inline => {
                    let compiled = statements(&piece, |statement| {
                        return self.compile_statement(statement);
                    })?;
                    result.push(&compile_echos(&compiled, self.echo())?);
                }
                Region::Php => result.push(&piece),
            }
        }
        if !self.raw_blocks.is_empty() {
            result = self.restore_raw_content(&result)?;
        }
        if !self.footer.is_empty() {
            result = self.add_footers(&result);
        }
        if self.environment.stringables == Stringables::Registered {
            result = Text::concat(&[
                &Text::literal("<?php $__bladeCompiler = app('blade.compiler'); ?>", 0),
                &result,
            ]);
        }
        self.depth = self.depth.saturating_sub(1);
        return Ok(result
            .replace_str("##BEGIN-COMPONENT-CLASS##", "")
            .replace_str("##END-COMPONENT-CLASS##", ""));
    }

    fn store_uncompiled_blocks(&mut self, value: &Text) -> Result<Text, CompileError> {
        let mut value = value.clone();
        if value.contains(b"@verbatim") {
            let mut verbatim = Vec::new();
            value = VERBATIM.replace(&value, |captures| {
                let block = captures.or_empty(&value, 2);
                verbatim.push(block.clone());
                let placeholder = self.store_raw_block(block, captures.whole().start, &value);
                return Ok::<_, CompileError>(Text::concat(&[
                    &captures.or_empty(&value, 1),
                    &placeholder,
                ]));
            })?;
            if self.depth == 1 {
                for block in &verbatim {
                    wire::scan(self, block)?;
                }
            }
        }
        if value.contains(b"@php") {
            value = PHP_BLOCK.replace(&value, |captures| {
                let whole = captures.or_empty(&value, 0);
                let block = Build::at(whole.origin(0))
                    .lit("<?php")
                    .add(&captures.or_empty(&value, 1))
                    .lit("?>")
                    .done();
                return Ok::<_, CompileError>(self.store_raw_block(
                    block,
                    captures.whole().start,
                    &value,
                ));
            })?;
        }
        return Ok(value);
    }

    fn store_raw_block(&mut self, block: Text, at: usize, value: &Text) -> Text {
        self.raw_blocks.push(block);
        let index = self.raw_blocks.len().saturating_sub(1);
        return Text::literal(&format!("@__raw_block_{index}__@"), value.origin(at));
    }

    fn restore_raw_content(&mut self, result: &Text) -> Result<Text, CompileError> {
        let restored = RAW_PLACEHOLDER.replace(result, |captures| {
            let index = captures.or_empty(result, 1).string().parse::<usize>().ok();
            return Ok::<_, CompileError>(
                index
                    .and_then(|index| return self.raw_blocks.get(index).cloned())
                    .unwrap_or_default(),
            );
        })?;
        self.raw_blocks.clear();
        return Ok(restored);
    }

    fn add_footers(&self, result: &Text) -> Text {
        let mut joined = result.ltrim_with(b"\n");
        let origin = result.origin(result.len());
        joined.push_str("\n", origin);
        let footers: Vec<Text> = self.footer.iter().rev().cloned().collect();
        joined.push(&Text::implode(&footers, "\n", origin));
        return joined;
    }

    pub(crate) fn push_footer(&mut self, footer: Text) {
        self.footer.push(footer);
    }

    pub(crate) fn compile_statement(
        &mut self,
        statement: &Statement,
    ) -> Result<Text, CompileError> {
        if statement.name.contains(b"@") {
            let tail = statement
                .arguments
                .as_ref()
                .unwrap_or(&statement.whitespace);
            return Ok(Text::concat(&[&statement.name, tail]));
        }
        let origin = statement.whole.origin(0);
        let arguments = statement.arguments.as_ref();
        let environment = self.environment;
        let compiled = if let Some(custom) = environment.directives.get(statement.name.bytes()) {
            self.custom(custom, statement, origin)
        } else if let Some(compiled) = livewire::directive(self, statement, origin)? {
            compiled
        } else {
            let lowered = statement.name.string().to_ascii_lowercase();
            let Some(compiled) = self.builtin(&lowered, arguments, origin)? else {
                if !is_raw_placeholder(&lowered) {
                    self.record_directive(statement, Recognition::Unknown, origin);
                }
                return Ok(statement.whole.clone());
            };
            compiled
        };
        if arguments.is_some() {
            return Ok(compiled);
        }
        return Ok(Text::concat(&[&compiled, &statement.whitespace]));
    }

    pub(crate) fn record_directive(
        &mut self,
        statement: &Statement,
        recognition: Recognition,
        origin: u32,
    ) {
        let location = self.location(origin);
        self.references.directives.push(DirectiveReference {
            name: statement.name.string(),
            arguments: statement.arguments.as_ref().map(Text::string),
            recognition,
            location,
        });
    }

    pub(crate) fn custom_value(arguments: Option<&Text>) -> Text {
        let value = arguments.cloned().unwrap_or_default();
        let value = if value.starts_with(b"(") && value.ends_with(b")") {
            value.slice(1..value.len().saturating_sub(1).max(1))
        } else {
            value
        };
        return value.trim();
    }

    fn custom(&mut self, custom: &Custom, statement: &Statement, origin: u32) -> Text {
        let value = Self::custom_value(statement.arguments.as_ref());
        let build = Build::at(origin);
        return match custom {
            Custom::Handler(Handler::Template(pieces)) => {
                let mut compiled = Text::default();
                for piece in pieces {
                    match piece {
                        Piece::Text(text) => compiled.push_str(text, origin),
                        Piece::Expression => compiled.push(&value),
                    }
                }
                compiled
            }
            Custom::Handler(Handler::Opaque) => {
                self.record_directive(statement, Recognition::Opaque, origin);
                Text::default()
            }
            Custom::Condition(part, name) => {
                let (open, close) = match part {
                    ConditionPart::Open => ("<?php if (", "): ?>"),
                    ConditionPart::Unless => ("<?php if (! ", "): ?>"),
                    ConditionPart::Else => ("<?php elseif (", "): ?>"),
                    ConditionPart::End => return build.lit("<?php endif; ?>").done(),
                };
                let build = build.lit(open).lit(&format!(
                    "\\Illuminate\\Support\\Facades\\Blade::check('{name}'"
                ));
                let build = if value.is_empty() {
                    build
                } else {
                    build.lit(", ").add(&value)
                };
                build.lit(")").lit(close).done()
            }
            Custom::ComponentAlias(path) => {
                self.record_inclusion(
                    super::Inclusion::ComponentAlias,
                    vec![path.clone()],
                    &value,
                    origin,
                );
                if value.truthy() {
                    build
                        .lit(&format!("<?php $__env->startComponent('{path}', "))
                        .add(&value)
                        .lit("); ?>")
                        .done()
                } else {
                    build
                        .lit(&format!("<?php $__env->startComponent('{path}'); ?>"))
                        .done()
                }
            }
            Custom::EndComponentAlias => {
                build.lit("<?php echo $__env->renderComponent(); ?>").done()
            }
            Custom::IncludeAlias(path) => {
                self.record_inclusion(
                    super::Inclusion::IncludeAlias,
                    vec![path.clone()],
                    &value,
                    origin,
                );
                let stripped = value.strip_parentheses();
                let data = if stripped.truthy() {
                    stripped
                } else {
                    Text::literal("[]", origin)
                };
                build
                    .lit(&format!("<?php echo $__env->make('{path}', "))
                    .add(&data)
                    .lit(", array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>")
                    .done()
            }
        };
    }

    pub(crate) fn record_inclusion(
        &mut self,
        inclusion: super::Inclusion,
        names: Vec<String>,
        expression: &Text,
        origin: u32,
    ) {
        let location = self.location(origin);
        self.references.views.push(super::ViewReference {
            inclusion,
            names,
            expression: expression.string(),
            location,
        });
    }
}
