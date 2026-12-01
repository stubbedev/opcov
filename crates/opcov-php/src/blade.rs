mod compiler;
mod components;
mod directives;
mod hash;
mod livewire;
mod names;
mod pattern;
mod php;
mod strings;
mod text;
mod wire;

use std::fmt;
use std::path::PathBuf;

pub use names::{
    ClassShape, ComponentError, ComponentTarget, Components, Entry, LivewireFinder, LivewireTarget,
    Lookup, ViewError, Views, is_single_file_component, strip_zaps,
};
pub use php::ShortOpenTag;
pub(crate) use strings::{camel, studly};

use compiler::Compiler;
use text::Text;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum EchoFormat {
    #[default]
    Escaped,
    DoubleEncoded,
    NotDoubleEncoded,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum Stringables {
    #[default]
    Absent,
    Registered,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Piece {
    Text(String),
    Expression,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Handler {
    Template(Vec<Piece>),
    Opaque,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum ConditionPart {
    Open,
    Unless,
    Else,
    End,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Custom {
    Handler(Handler),
    Condition(ConditionPart, String),
    ComponentAlias(String),
    EndComponentAlias,
    IncludeAlias(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct InvalidDirective(pub String);

impl fmt::Display for InvalidDirective {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(
            formatter,
            "the directive name [{}] is not valid: directive names must only contain alphanumeric characters and underscores",
            self.0
        );
    }
}

impl std::error::Error for InvalidDirective {}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Directives {
    custom: Vec<(String, Custom)>,
    conditions: Vec<String>,
}

fn valid_directive_name(name: &str) -> bool {
    let word = |part: &str| {
        return !part.is_empty()
            && part
                .bytes()
                .all(|byte| return byte.is_ascii_alphanumeric() || byte == b'_');
    };
    return match name.split_once("::") {
        Some((head, tail)) => word(head) && word(tail),
        None => word(name),
    };
}

impl Directives {
    fn register(&mut self, name: &str, custom: Custom) -> Result<(), InvalidDirective> {
        if !valid_directive_name(name) {
            return Err(InvalidDirective(name.to_owned()));
        }
        match self
            .custom
            .iter_mut()
            .find(|(known, _)| return known == name)
        {
            Some((_, slot)) => *slot = custom,
            None => self.custom.push((name.to_owned(), custom)),
        }
        return Ok(());
    }

    pub fn directive(&mut self, name: &str, handler: Handler) -> Result<(), InvalidDirective> {
        return self.register(name, Custom::Handler(handler));
    }

    pub fn condition(&mut self, name: &str) -> Result<(), InvalidDirective> {
        if !self.conditions.iter().any(|known| return known == name) {
            self.conditions.push(name.to_owned());
        }
        self.register(
            name,
            Custom::Condition(ConditionPart::Open, name.to_owned()),
        )?;
        self.register(
            &format!("unless{name}"),
            Custom::Condition(ConditionPart::Unless, name.to_owned()),
        )?;
        self.register(
            &format!("else{name}"),
            Custom::Condition(ConditionPart::Else, name.to_owned()),
        )?;
        return self.register(
            &format!("end{name}"),
            Custom::Condition(ConditionPart::End, name.to_owned()),
        );
    }

    pub fn alias_component(
        &mut self,
        path: &str,
        alias: Option<&str>,
    ) -> Result<(), InvalidDirective> {
        let alias = alias.map_or_else(
            || return strings::after_last(path, ".").to_owned(),
            str::to_owned,
        );
        self.register(&alias, Custom::ComponentAlias(path.to_owned()))?;
        return self.register(&format!("end{alias}"), Custom::EndComponentAlias);
    }

    pub fn alias_include(
        &mut self,
        path: &str,
        alias: Option<&str>,
    ) -> Result<(), InvalidDirective> {
        let alias = alias.map_or_else(
            || return strings::after_last(path, ".").to_owned(),
            str::to_owned,
        );
        return self.register(&alias, Custom::IncludeAlias(path.to_owned()));
    }

    pub(crate) fn get(&self, name: &[u8]) -> Option<&Custom> {
        return self
            .custom
            .iter()
            .find(|(known, _)| return known.as_bytes() == name)
            .map(|(_, custom)| return custom);
    }

    pub(crate) fn conditions(&self) -> &[String] {
        return &self.conditions;
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum Markers {
    #[default]
    Injected,
    Omitted,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum SmartKeys {
    #[default]
    Enabled,
    Disabled,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Livewire {
    pub finder: LivewireFinder,
    pub markers: Markers,
    pub keys: SmartKeys,
    pub cache: PathBuf,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Environment {
    pub base_path: String,
    pub views: Views,
    pub components: Components,
    pub directives: Directives,
    pub echo: EchoFormat,
    pub stringables: Stringables,
    pub short_open_tag: ShortOpenTag,
    pub livewire: Option<Livewire>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub struct Location {
    pub offset: u32,
    pub line: u32,
    pub column: u32,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Inclusion {
    Include,
    IncludeIf,
    IncludeWhen,
    IncludeUnless,
    IncludeFirst,
    IncludeIsolated,
    IncludeAlias,
    Each,
    Extends,
    ExtendsFirst,
    Component,
    ComponentAlias,
    ComponentFirst,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ViewReference {
    pub inclusion: Inclusion,
    pub names: Vec<String>,
    pub expression: String,
    pub location: Location,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum AttributeValue {
    Expression(String),
    Literal(String),
    Flag,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Attribute {
    pub name: String,
    pub value: AttributeValue,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ComponentReference {
    pub name: String,
    pub namespace: Option<String>,
    pub segments: Vec<String>,
    pub target: ComponentTarget,
    pub attributes: Vec<Attribute>,
    pub location: Location,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LivewireName {
    Literal(String),
    Dynamic(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LivewireArguments {
    Attributes(Vec<Attribute>),
    Expression(String),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LivewireReference {
    pub component: LivewireName,
    pub arguments: LivewireArguments,
    pub key: Option<String>,
    pub location: Location,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum WireKind {
    Action,
    Reactive,
    Model,
    Target,
    Other,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Invocation {
    Call,
    Read,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WireReference {
    pub path: Vec<String>,
    pub invocation: Invocation,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WireDirective {
    pub name: String,
    pub modifiers: Vec<String>,
    pub value: Option<String>,
    pub kind: WireKind,
    pub references: Vec<WireReference>,
    pub location: Location,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Injection {
    pub variable: String,
    pub service: String,
    pub class: Option<String>,
    pub location: Location,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Authorization {
    Can,
    Cannot,
    Canany,
    Elsecan,
    Elsecannot,
    Elsecanany,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Ability {
    pub authorization: Authorization,
    pub abilities: Vec<String>,
    pub arguments: Vec<String>,
    pub location: Location,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Recognition {
    Unknown,
    Opaque,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DirectiveReference {
    pub name: String,
    pub arguments: Option<String>,
    pub recognition: Recognition,
    pub location: Location,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct References {
    pub views: Vec<ViewReference>,
    pub components: Vec<ComponentReference>,
    pub livewire: Vec<LivewireReference>,
    pub wire: Vec<WireDirective>,
    pub injections: Vec<Injection>,
    pub abilities: Vec<Ability>,
    pub directives: Vec<DirectiveReference>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Step {
    Copied,
    Generated,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Span {
    php: u32,
    template: u32,
    step: Step,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Island {
    pub token: String,
    pub source: String,
    pub compiled: Compiled,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Compiled {
    php: String,
    spans: Vec<Span>,
    lines: Vec<u32>,
    references: References,
    islands: Vec<Island>,
}

impl Compiled {
    #[must_use]
    pub fn php(&self) -> &str {
        return &self.php;
    }

    #[must_use]
    pub const fn references(&self) -> &References {
        return &self.references;
    }

    #[must_use]
    pub fn islands(&self) -> &[Island] {
        return &self.islands;
    }

    #[must_use]
    pub fn line_count(&self) -> u32 {
        return u32::try_from(self.lines.len()).unwrap_or(u32::MAX);
    }

    #[must_use]
    pub fn template_location(&self, template_offset: u32) -> Location {
        return location(&self.lines, template_offset);
    }

    #[must_use]
    pub fn locate(&self, php_offset: usize) -> Option<Location> {
        let offset = u32::try_from(php_offset).ok()?;
        if php_offset >= self.php.len() {
            return None;
        }
        let index = self.spans.partition_point(|span| return span.php <= offset);
        let span = self.spans.get(index.checked_sub(1)?)?;
        let template = match span.step {
            Step::Copied => span
                .template
                .saturating_add(offset.saturating_sub(span.php)),
            Step::Generated => span.template,
        };
        return Some(location(&self.lines, template));
    }
}

fn line_starts(template: &[u8]) -> Vec<u32> {
    return std::iter::once(0)
        .chain(
            template
                .iter()
                .enumerate()
                .filter(|(_, byte)| return **byte == b'\n')
                .filter_map(|(offset, _)| return u32::try_from(offset.saturating_add(1)).ok()),
        )
        .collect();
}

fn location(lines: &[u32], offset: u32) -> Location {
    let index = lines
        .partition_point(|start| return *start <= offset)
        .saturating_sub(1);
    let start = lines.get(index).copied().unwrap_or_default();
    return Location {
        offset,
        line: u32::try_from(index).unwrap_or(u32::MAX).saturating_add(1),
        column: offset.saturating_sub(start).saturating_add(1),
    };
}

fn spans(origins: &[u32]) -> Vec<Span> {
    let mut spans: Vec<Span> = Vec::new();
    for (php, origin) in origins.iter().enumerate() {
        let php = u32::try_from(php).unwrap_or(u32::MAX);
        if let Some(last) = spans.last_mut() {
            let run = php.saturating_sub(last.php);
            let fits = match last.step {
                Step::Copied => *origin == last.template.saturating_add(run),
                Step::Generated => *origin == last.template,
            };
            if fits {
                continue;
            }
            if run == 1 && *origin == last.template {
                last.step = Step::Generated;
                continue;
            }
        }
        spans.push(Span {
            php,
            template: *origin,
            step: Step::Copied,
        });
    }
    return spans;
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum CompileError {
    TooLarge,
    Lexer {
        offset: usize,
    },
    Backtracking,
    Malformed {
        directive: String,
        location: Location,
    },
    Component {
        error: ComponentError,
        location: Location,
    },
    DynamicLivewireComponent {
        location: Location,
    },
    Unsupported {
        directive: String,
        location: Location,
    },
    Encoding,
}

impl fmt::Display for CompileError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return match self {
            Self::TooLarge => write!(formatter, "the template is larger than 4 GiB"),
            Self::Lexer { offset } => {
                write!(
                    formatter,
                    "the PHP in the template does not lex at byte {offset}"
                )
            }
            Self::Backtracking => write!(
                formatter,
                "a Blade pattern exceeded its backtracking budget on this template"
            ),
            Self::Malformed {
                directive,
                location,
            } => write!(
                formatter,
                "malformed @{directive} statement at line {}",
                location.line
            ),
            Self::Component { error, location } => match error {
                ComponentError::MissingAlias { alias, component } => write!(
                    formatter,
                    "unable to locate class or view [{alias}] for component [{component}] at line {}",
                    location.line
                ),
                ComponentError::Missing(component) => write!(
                    formatter,
                    "unable to locate a class or view for component [{component}] at line {}",
                    location.line
                ),
            },
            Self::DynamicLivewireComponent { location } => write!(
                formatter,
                "dynamic Livewire component at line {} is missing its component attribute",
                location.line
            ),
            Self::Unsupported {
                directive,
                location,
            } => write!(
                formatter,
                "@{directive} at line {} calls an internal BladeCompiler method that fails at compile time",
                location.line
            ),
            Self::Encoding => write!(formatter, "the compiled template is not valid UTF-8"),
        };
    }
}

impl std::error::Error for CompileError {}

impl From<pattern::Exhausted> for CompileError {
    fn from(_exhausted: pattern::Exhausted) -> Self {
        return Self::Backtracking;
    }
}

impl From<php::LexError> for CompileError {
    fn from(error: php::LexError) -> Self {
        return Self::Lexer {
            offset: error.offset,
        };
    }
}

pub fn compile(
    template: &str,
    path: Option<&str>,
    environment: &Environment,
    lookup: &dyn Lookup,
) -> Result<Compiled, CompileError> {
    let source = Text::source(template.as_bytes()).ok_or(CompileError::TooLarge)?;
    return compile_text(template.as_bytes(), &source, path, environment, lookup);
}

fn compile_text(
    template: &[u8],
    source: &Text,
    path: Option<&str>,
    environment: &Environment,
    lookup: &dyn Lookup,
) -> Result<Compiled, CompileError> {
    let lines = line_starts(template);
    let mut compiler = Compiler::new(environment, lookup, path, template, &lines);
    let output = compiler.compile_string(source.clone())?;
    let (references, pending) = compiler.finish();
    let mut islands = Vec::with_capacity(pending.len());
    for island in pending {
        let island_path = island.path.to_string_lossy().into_owned();
        let compiled_island = compile_text(
            template,
            &island.source,
            Some(&island_path),
            environment,
            lookup,
        )?;
        islands.push(Island {
            token: island.token,
            source: island.source.string(),
            compiled: compiled_island,
        });
    }
    let php = String::from_utf8(output.bytes().to_vec())
        .map_err(|_invalid| return CompileError::Encoding)?;
    return Ok(Compiled {
        php,
        spans: spans(output.origins()),
        lines,
        references,
        islands,
    });
}
