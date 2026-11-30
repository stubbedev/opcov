use std::collections::BTreeSet;
use std::sync::LazyLock;

use super::compiler::{Compiler, Echo, compile_echos};
use super::names::Components;
use super::pattern::{
    Anchor, Node, Pattern, Set, alt, anchor, atomic, class, group, lazy_plus, lit, none_of,
    not_ahead, not_behind, one_of, opt, plus, recurse, seq, space, star, word,
};
use super::php::{ShortOpenTag, escape_quotes_outside_php};
use super::strings::{camel, is_numeric, strip_quotes};
use super::text::{Build, Text};
use super::{Attribute, AttributeValue, CompileError, ComponentReference, ComponentTarget};

fn characters(extra: &str) -> Node {
    return class(Set::word().union(Set::of(extra.as_bytes())));
}

fn balanced_parentheses(index: usize) -> Node {
    return group(
        index,
        seq([
            lit("("),
            star(alt([atomic(plus(none_of("()"))), recurse(index)])),
            lit(")"),
        ]),
    );
}

#[derive(Debug, Clone, Copy)]
pub(crate) struct Shape {
    pub(crate) first: usize,
    pub(crate) shorthand: bool,
    pub(crate) percent: bool,
}

pub(crate) fn attribute_list(shape: Shape) -> Node {
    let first = shape.first;
    let mut alternatives = vec![
        seq([lit("@class"), balanced_parentheses(first)]),
        seq([lit("@style"), balanced_parentheses(first.saturating_add(1))]),
        seq([
            lit("{{"),
            star(space()),
            lit("$attributes"),
            opt(lazy_plus(none_of("}"))),
            star(space()),
            lit("}}"),
        ]),
    ];
    let value_group = if shape.shorthand {
        alternatives.push(seq([
            group(first.saturating_add(2), lit(":$")),
            group(first.saturating_add(3), plus(word())),
        ]));
        first.saturating_add(4)
    } else {
        first.saturating_add(2)
    };
    let names = if shape.percent {
        characters("-:.@%")
    } else {
        characters("-:.@")
    };
    alternatives.push(seq([
        plus(names),
        opt(group(
            value_group,
            seq([
                lit("="),
                alt([
                    seq([lit("\""), star(none_of("\"")), lit("\"")]),
                    seq([lit("'"), star(none_of("'")), lit("'")]),
                    plus(none_of("'\"=<>")),
                ]),
            ]),
        )),
    ]));
    return seq([
        star(seq([plus(space()), Node::Alt(alternatives)])),
        star(space()),
    ]);
}

pub(crate) fn tag_name() -> Node {
    return star(characters("-:."));
}

pub(crate) fn quoted_or_bare(inner: usize) -> Node {
    return group(
        inner,
        alt([
            seq([lit("\""), plus(none_of("\"")), lit("\"")]),
            seq([lit("'"), plus(none_of("'")), lit("'")]),
            plus(class(Set::space().union(Set::of(b">")).negate())),
        ]),
    );
}

static OPENING: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("<"),
        star(space()),
        lit("x"),
        one_of("-:"),
        group(1, tag_name()),
        group(
            2,
            attribute_list(Shape {
                first: 3,
                shorthand: true,
                percent: true,
            }),
        ),
        not_behind(one_of("/=-"), 1),
        lit(">"),
    ]));
});

static SELF_CLOSING: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("<"),
        star(space()),
        lit("x"),
        one_of("-:"),
        group(1, tag_name()),
        star(space()),
        group(
            2,
            attribute_list(Shape {
                first: 3,
                shorthand: true,
                percent: true,
            }),
        ),
        lit("/>"),
    ]));
});

static CLOSING: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("</"),
        star(space()),
        lit("x"),
        one_of("-:"),
        tag_name(),
        star(space()),
        lit(">"),
    ]));
});

static SLOT: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("<"),
        star(space()),
        lit("x"),
        one_of("-:"),
        lit("slot"),
        opt(seq([
            lit(":"),
            group(1, seq([plus(word()), star(seq([lit("-"), plus(word())]))])),
        ])),
        opt(seq([
            plus(space()),
            lit("name="),
            group(2, quoted_or_bare(3)),
        ])),
        opt(seq([
            plus(space()),
            lit(":name="),
            group(4, quoted_or_bare(5)),
        ])),
        group(
            6,
            attribute_list(Shape {
                first: 7,
                shorthand: false,
                percent: false,
            }),
        ),
        not_behind(one_of("/=-"), 1),
        lit(">"),
    ]));
});

static SLOT_CLOSING: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("</"),
        star(space()),
        lit("x"),
        one_of("-:"),
        lit("slot"),
        star(none_of(">")),
        lit(">"),
    ]));
});

static SHORTHAND: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([space(), lit(":$"), group(1, plus(word()))]));
});

static ATTRIBUTE_BAG: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        alt([anchor(Anchor::InputStart), plus(space())]),
        lit("{{"),
        star(space()),
        group(
            1,
            seq([
                lit("$attributes"),
                opt(seq([lazy_plus(none_of("}")), not_behind(space(), 1)])),
            ]),
        ),
        star(space()),
        lit("}}"),
    ]));
});

fn statement_pattern(name: &str) -> Pattern {
    return Pattern::new(seq([
        lit("@"),
        group(1, lit(name)),
        group(
            2,
            seq([
                lit("("),
                star(group(3, alt([atomic(plus(none_of("()"))), recurse(2)]))),
                lit(")"),
            ]),
        ),
    ]));
}

static CLASS_STATEMENT: LazyLock<Pattern> = LazyLock::new(|| return statement_pattern("class"));
static STYLE_STATEMENT: LazyLock<Pattern> = LazyLock::new(|| return statement_pattern("style"));

static BIND: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        alt([anchor(Anchor::LineStart), plus(space())]),
        lit(":"),
        not_ahead(lit(":")),
        group(1, plus(characters("-:.@"))),
        lit("="),
    ]));
});

static ATTRIBUTE: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        group(1, plus(characters("-:.@%"))),
        opt(group(
            2,
            seq([
                lit("="),
                group(
                    3,
                    group(
                        4,
                        alt([
                            seq([lit("\""), plus(none_of("\"")), lit("\"")]),
                            seq([lit("'"), plus(none_of("'")), lit("'")]),
                            plus(class(Set::space().union(Set::of(b">")).negate())),
                        ]),
                    ),
                ),
            ]),
        )),
    ]));
});

pub(crate) type Entries = Vec<(String, Text)>;

#[derive(Debug, Clone, Default)]
pub(crate) struct Attributes {
    pub(crate) entries: Entries,
    pub(crate) bound: BTreeSet<String>,
}

impl Attributes {
    pub(crate) fn set(&mut self, key: String, value: Text) {
        match self
            .entries
            .iter_mut()
            .find(|(known, _)| return *known == key)
        {
            Some((_, slot)) => *slot = value,
            None => self.entries.push((key, value)),
        }
    }

    pub(crate) fn get(&self, key: &str) -> Option<&Text> {
        return self
            .entries
            .iter()
            .find(|(known, _)| return known == key)
            .map(|(_, value)| return value);
    }

    pub(crate) fn remove(&mut self, key: &str) {
        self.entries.retain(|(known, _)| return known != key);
    }

    pub(crate) fn references(&self) -> Vec<Attribute> {
        return self
            .entries
            .iter()
            .map(|(name, value)| {
                let value = if !self.bound.contains(name) {
                    AttributeValue::Literal(value.string())
                } else if value.is(b"true") {
                    AttributeValue::Flag
                } else {
                    AttributeValue::Expression(value.string())
                };
                return Attribute {
                    name: name.clone(),
                    value,
                };
            })
            .collect();
    }
}

fn compile_attribute_echos(
    value: &Text,
    echo: Echo,
    tags: ShortOpenTag,
) -> Result<Text, CompileError> {
    return concatenate_echos(&compile_echos(value, echo)?, tags);
}

pub(crate) fn concatenate_echos(echoed: &Text, tags: ShortOpenTag) -> Result<Text, CompileError> {
    let escaped = escape_quotes_outside_php(echoed, tags)?;
    return Ok(escaped
        .replace_str("<?php echo ", "'.")
        .replace_str("; ?>", ".'"));
}

fn replace_with(
    pattern: &Pattern,
    value: &Text,
    render: impl Fn(&super::pattern::Captures, u32) -> Text,
) -> Result<Text, CompileError> {
    return pattern.replace(value, |captures| {
        let origin = value.origin(captures.whole().start);
        return Ok::<_, CompileError>(render(captures, origin));
    });
}

pub(crate) fn parse_attributes(
    attribute_string: &Text,
    echo: Echo,
    tags: ShortOpenTag,
    attributes: &mut Attributes,
) -> Result<(), CompileError> {
    let value = replace_with(&SHORTHAND, attribute_string, |captures, origin| {
        let name = captures.or_empty(attribute_string, 1);
        return Build::at(origin)
            .lit(" :")
            .add(&name)
            .lit("=\"$")
            .add(&name)
            .lit("\"")
            .done();
    })?;
    let value = replace_with(&ATTRIBUTE_BAG, &value, |captures, origin| {
        return Build::at(origin)
            .lit(" :attributes=\"")
            .add(&captures.or_empty(&value, 1))
            .lit("\"")
            .done();
    })?;
    let value = replace_with(&CLASS_STATEMENT, &value, |captures, origin| {
        return Build::at(origin)
            .lit(":class=\"\\Illuminate\\Support\\Arr::toCssClasses")
            .add(&captures.or_empty(&value, 2).replace_str("\"", "'"))
            .lit("\"")
            .done();
    })?;
    let value = replace_with(&STYLE_STATEMENT, &value, |captures, origin| {
        return Build::at(origin)
            .lit(":style=\"\\Illuminate\\Support\\Arr::toCssStyles")
            .add(&captures.or_empty(&value, 2).replace_str("\"", "'"))
            .lit("\"")
            .done();
    })?;
    let value = replace_with(&BIND, &value, |captures, origin| {
        return Build::at(origin)
            .lit(" bind:")
            .add(&captures.or_empty(&value, 1))
            .lit("=")
            .done();
    })?;
    for captures in ATTRIBUTE.all(value.bytes())? {
        let mut attribute = captures.or_empty(&value, 1);
        let raw = captures.text(&value, 3);
        let mut item = raw.unwrap_or_else(|| {
            let origin = attribute.origin(0);
            if !attribute.starts_with(b"bind:") {
                attribute = Text::concat(&[&Text::literal("bind:", origin), &attribute]);
            } else if attribute.starts_with(b"bind:bind:") {
                let mut rest = attribute.clone();
                while rest.starts_with(b"bind:") {
                    rest = rest.from(5);
                }
                attribute = Text::concat(&[&Text::literal("bind:", origin), &rest]);
            }
            return Text::literal("true", origin);
        });
        if item.starts_with(b"\"") || item.starts_with(b"'") {
            item = item.slice(1..item.len().saturating_sub(1).max(1));
        }
        let mut name = attribute.string();
        if name.starts_with("bind:") {
            name.replace_range(..5, "");
            attributes.bound.insert(name.clone());
        } else {
            let origin = item.origin(0);
            let compiled = compile_attribute_echos(&item, echo, tags)?;
            item = Build::at(origin).lit("'").add(&compiled).lit("'").done();
        }
        if name.starts_with("::") {
            name.remove(0);
        }
        attributes.set(name, item);
    }
    return Ok(());
}

pub(crate) fn attributes_to_string(
    entries: &[(String, Text)],
    bound: Option<&BTreeSet<String>>,
    origin: u32,
) -> Text {
    let mut joined = Text::default();
    for (index, (attribute, value)) in entries.iter().enumerate() {
        if index > 0 {
            joined.push_str(",", origin);
        }
        let sanitize = bound.is_some_and(|bound| {
            return bound.contains(attribute) && !value.is(b"true") && !is_numeric(value.bytes());
        });
        if sanitize {
            joined.push_str(
                &format!("'{attribute}' => \\Illuminate\\View\\Compilers\\BladeCompiler::sanitizeComponentAttribute("),
                origin,
            );
            joined.push(value);
            joined.push_str(")", origin);
        } else {
            joined.push_str(&format!("'{attribute}' => "), origin);
            joined.push(value);
        }
    }
    return joined;
}

pub(crate) fn compile(compiler: &mut Compiler<'_>, value: &Text) -> Result<Text, CompileError> {
    let value = compile_slots(compiler, value)?;
    let value = SELF_CLOSING.replace(&value, |captures| {
        let mut tag = component_tag(compiler, &value, captures)?;
        let origin = value.origin(captures.whole().start);
        tag.push_str("\n@endComponentClass##END-COMPONENT-CLASS##", origin);
        return Ok::<_, CompileError>(tag);
    })?;
    let value = OPENING.replace(&value, |captures| {
        return component_tag(compiler, &value, captures);
    })?;
    return CLOSING.replace(&value, |captures| {
        let origin = value.origin(captures.whole().start);
        return Ok::<_, CompileError>(Text::literal(
            " @endComponentClass##END-COMPONENT-CLASS##",
            origin,
        ));
    });
}

fn compile_slots(compiler: &Compiler<'_>, value: &Text) -> Result<Text, CompileError> {
    let echo = compiler.echo();
    let tags = compiler.environment.short_open_tag;
    let value = SLOT.replace(value, |captures| {
        let origin = value.origin(captures.whole().start);
        let inline = captures.or_empty(value, 1);
        let named = captures.or_empty(value, 2);
        let bound_name = captures.or_empty(value, 4);
        let chosen = [&inline, &named, &bound_name]
            .into_iter()
            .find(|candidate| return candidate.truthy())
            .cloned()
            .unwrap_or_default();
        let stripped = strip_quotes(&chosen.string()).to_owned();
        let mut name = if stripped.is_empty() || stripped == "0" {
            "'slot'".to_owned()
        } else {
            stripped
        };
        if name.contains('-') && inline.truthy() {
            name = camel(&name);
        }
        if inline.truthy() || named.truthy() {
            name = format!("'{name}'");
        }
        let mut attributes = Attributes::default();
        parse_attributes(&captures.or_empty(value, 6), echo, tags, &mut attributes)?;
        if inline.truthy() && (named.truthy() || bound_name.truthy()) {
            let extra = if named.truthy() {
                Text::concat(&[&Text::literal("name=", origin), &named])
            } else {
                Text::concat(&[&Text::literal(":name=", origin), &bound_name])
            };
            let mut more = Attributes::default();
            more.bound.clone_from(&attributes.bound);
            parse_attributes(&extra, echo, tags, &mut more)?;
            attributes.bound = more.bound;
            for (key, item) in more.entries {
                attributes.set(key, item);
            }
        }
        return Ok::<_, CompileError>(
            Build::at(origin)
                .lit(&format!(" @slot({name}, null, ["))
                .add(&attributes_to_string(
                    &attributes.entries,
                    Some(&attributes.bound),
                    origin,
                ))
                .lit("]) ")
                .done(),
        );
    })?;
    return SLOT_CLOSING.replace(&value, |captures| {
        let origin = value.origin(captures.whole().start);
        return Ok::<_, CompileError>(Text::literal(" @endslot", origin));
    });
}

fn anonymous_parameters(
    target: &ComponentTarget,
    component: &str,
    data: &[(String, Text)],
    origin: u32,
) -> (String, Entries) {
    let view = match target {
        ComponentTarget::Mail(_) => Text::literal(
            &format!(
                "$__env->getContainer()->make(Illuminate\\View\\Factory::class)->make('{component}')"
            ),
            origin,
        ),
        ComponentTarget::Class(class) | ComponentTarget::View(class) => {
            Text::literal(&format!("'{class}'"), origin)
        }
    };
    let data = Build::at(origin)
        .lit("[")
        .add(&attributes_to_string(data, None, origin))
        .lit("]")
        .done();
    return (
        Components::anonymous_class().to_owned(),
        vec![("view".to_owned(), view), ("data".to_owned(), data)],
    );
}

fn component_tag(
    compiler: &mut Compiler<'_>,
    value: &Text,
    captures: &super::pattern::Captures,
) -> Result<Text, CompileError> {
    let origin = value.origin(captures.whole().start);
    let component = captures.or_empty(value, 1).string();
    let mut attributes = Attributes::default();
    parse_attributes(
        &captures.or_empty(value, 2),
        compiler.echo(),
        compiler.environment.short_open_tag,
        &mut attributes,
    )?;
    let environment = compiler.environment;
    let target = environment
        .components
        .resolve(&component, &environment.views, compiler.lookup)
        .map_err(|error| {
            return CompileError::Component {
                error,
                location: compiler.location(origin),
            };
        })?;
    let (namespace, rest) =
        component
            .split_once("::")
            .map_or((None, component.as_str()), |(namespace, rest)| {
                return (Some(namespace.to_owned()), rest);
            });
    let location = compiler.location(origin);
    compiler.references.components.push(ComponentReference {
        name: component.clone(),
        namespace,
        segments: rest.split('.').map(str::to_owned).collect(),
        target: target.clone(),
        attributes: attributes.references(),
        location,
    });
    compiler.generated.insert(origin);
    let class_shape = match &target {
        ComponentTarget::Class(class) => compiler.lookup.class(class),
        ComponentTarget::View(_) | ComponentTarget::Mail(_) => None,
    };
    let (data, rest): (Entries, Entries) = match &class_shape {
        Some(shape) => attributes
            .entries
            .iter()
            .cloned()
            .partition(|(key, _)| return shape.parameters.contains(&camel(key))),
        None => (attributes.entries.clone(), attributes.entries.clone()),
    };
    let mut camelized = Attributes::default();
    for (key, item) in data {
        camelized.set(camel(&key), item);
    }
    let (class, parameters) = match (&target, class_shape) {
        (ComponentTarget::Class(class), Some(_)) => (class.clone(), camelized.entries),
        _ => anonymous_parameters(&target, &component, &camelized.entries, origin),
    };
    let escape = class != Components::dynamic_class();
    return Ok(Build::at(origin)
        .lit(&format!("##BEGIN-COMPONENT-CLASS##@component('{class}', '{component}', ["))
        .add(&attributes_to_string(&parameters, None, origin))
        .lit("])\n<?php if (isset($attributes) && $attributes instanceof Illuminate\\View\\ComponentAttributeBag): ?>\n")
        .lit(&format!("<?php $attributes = $attributes->except(\\{class}::ignoredParameterNames()); ?>\n"))
        .lit("<?php endif; ?>\n<?php $component->withAttributes([")
        .add(&attributes_to_string(&rest, escape.then_some(&attributes.bound), origin))
        .lit("]); ?>")
        .done());
}
