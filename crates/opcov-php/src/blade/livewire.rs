use std::sync::LazyLock;

use super::compiler::{COMMENT, Compiler, Echo, Statement, compile_echos, statements};
use super::components::{
    Attributes, Shape, attribute_list, attributes_to_string, concatenate_echos, parse_attributes,
    quoted_or_bare, tag_name,
};
use super::directives::php_max_one;
use super::hash::{crc32, md5};
use super::pattern::{
    Anchor, Captures, Node, Pattern, Set, alt, anchor, any, class, dot, group, ilit, lazy_plus,
    lazy_star, lit, none_of, not_ahead, not_behind, one_of, opt, plus, possessive_plus, recurse,
    seq, space, star,
};
use super::php::{arguments, string_literal, use_statements};
use super::strings::after;
use super::text::{Build, Text};
use super::{
    CompileError, EchoFormat, LivewireArguments, LivewireName, LivewireReference, Markers,
    SmartKeys, Stringables,
};

const CHECK_OPEN: &str = "<?php if(\\Livewire\\Mechanisms\\ExtendBlade\\ExtendBlade::isRenderingLivewireComponent()): ?>";
const CHECK_CLOSE: &str = "<?php endif; ?>";
const KEYS: &str = "\\Livewire\\Features\\SupportCompiledWireKeys\\SupportCompiledWireKeys";
const ASSETS: &str = "\\Livewire\\Features\\SupportScriptsAndAssets\\SupportScriptsAndAssets";
const FRONTEND: &str = "\\Livewire\\Mechanisms\\FrontendAssets\\FrontendAssets";
const OPEN_LOOP: &str =
    "<?php \\Livewire\\Features\\SupportCompiledWireKeys\\SupportCompiledWireKeys::openLoop(); ?>";
const START_LOOP_ITERATION: &str = "<?php \\Livewire\\Features\\SupportCompiledWireKeys\\SupportCompiledWireKeys::startLoopIteration(); ?>";
const END_LOOP: &str =
    "<?php \\Livewire\\Features\\SupportCompiledWireKeys\\SupportCompiledWireKeys::endLoop(); ?>";
const CLOSE_LOOP: &str =
    "<?php \\Livewire\\Features\\SupportCompiledWireKeys\\SupportCompiledWireKeys::closeLoop(); ?>";

const FRESH_ECHO: Echo = Echo {
    format: EchoFormat::Escaped,
    stringables: Stringables::Absent,
};

fn livewire_tag(closing: Closing) -> Pattern {
    let mut nodes = vec![
        lit("<"),
        star(space()),
        lit("livewire"),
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
    ];
    match closing {
        Closing::Open => {
            nodes.push(not_behind(one_of("/=-"), 1));
            nodes.push(lit(">"));
        }
        Closing::OpenOrSelf => {
            nodes.push(opt(lit("/")));
            nodes.push(lit(">"));
        }
    }
    return Pattern::new(Node::Seq(nodes));
}

#[derive(Debug, Clone, Copy)]
enum Closing {
    Open,
    OpenOrSelf,
}

static OPENING: LazyLock<Pattern> = LazyLock::new(|| return livewire_tag(Closing::Open));
static OPENING_OR_SELF: LazyLock<Pattern> =
    LazyLock::new(|| return livewire_tag(Closing::OpenOrSelf));

static CLOSING: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("</"),
        star(space()),
        lit("livewire"),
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
        lit("livewire"),
        one_of("-:"),
        lit("slot"),
        opt(seq([
            lit(":"),
            group(
                1,
                seq([
                    plus(class(Set::word())),
                    star(seq([lit("-"), plus(class(Set::word()))])),
                ]),
            ),
        ])),
        opt(seq([
            plus(space()),
            group(2, opt(lit(":"))),
            lit("name="),
            group(3, quoted_or_bare(4)),
        ])),
        group(
            5,
            attribute_list(Shape {
                first: 6,
                shorthand: true,
                percent: true,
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
        lit("livewire"),
        one_of("-:"),
        lit("slot"),
        star(none_of(">")),
        lit(">"),
    ]));
});

static KEY_ARGUMENT: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit(","),
        lazy_star(space()),
        lit("key("),
        group(1, star(any())),
        lit(")"),
    ]));
});

static SLOTS_ARGUMENT: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit(","),
        lazy_star(space()),
        group(
            1,
            seq([
                lit("$__slots"),
                star(space()),
                lit("??"),
                star(space()),
                lit("[]"),
            ]),
        ),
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
                plus(class(Set::word())),
                opt(seq([lit("::"), plus(class(Set::word()))])),
            ]),
        ),
        group(2, star(one_of(" \t"))),
        opt(group(
            3,
            seq([lit("("), group(4, lazy_star(any())), lit(")")]),
        )),
    ]));
});

static LOOP_EMPTY: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        ilit("@empty"),
        not_ahead(seq([star(space()), lit("(")])),
    ]));
});

static EARLY_EXIT: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("@"),
        alt([lit("continue"), lit("break")]),
        not_ahead(class(Set::alpha())),
    ]));
});

static EXIT_LEVEL: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("("),
        star(space()),
        group(1, seq([opt(lit("-")), plus(class(Set::digit()))])),
        star(space()),
        lit(")"),
        anchor(Anchor::SubjectEnd),
    ]));
});

fn named(names: &[&str]) -> Pattern {
    let alternatives = names
        .iter()
        .map(|name| return seq([lit("@"), ilit(name), not_ahead(class(Set::alpha()))]))
        .collect();
    return Pattern::new(Node::Alt(alternatives));
}

static IS_LOOP: LazyLock<Pattern> =
    LazyLock::new(|| return named(&["foreach", "forelse", "for", "while"]));
static IS_END_LOOP: LazyLock<Pattern> =
    LazyLock::new(|| return named(&["endforeach", "endfor", "endwhile"]));

static IGNORED_TAG: LazyLock<Pattern> = LazyLock::new(|| {
    let tags = || return alt([ilit("script"), ilit("style")]);
    return Pattern::new(alt([
        seq([
            lit("<"),
            group(1, tags()),
            opt(seq([space(), star(none_of(">"))])),
            lit(">"),
        ]),
        seq([lit("</"), group(2, tags()), lit(">")]),
    ]));
});

static LIVEWIRE_SELF_CLOSING: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        ilit("<livewire:"),
        lazy_plus(none_of(">")),
        lit("/>"),
    ]));
});

static WIRE_KEY: LazyLock<Pattern> = LazyLock::new(|| {
    let body = |quote: &str, group_index: usize| {
        let not_quote_or_slash = || return star(none_of(&format!("{quote}\\")));
        return seq([
            lit(quote),
            group(
                group_index,
                seq([
                    not_quote_or_slash(),
                    star(seq([lit("\\"), dot(), not_quote_or_slash()])),
                ]),
            ),
            lit(quote),
        ]);
    };
    return Pattern::new(seq([
        super::pattern::behind(space(), 1),
        lit("wire:key"),
        star(space()),
        lit("="),
        star(space()),
        alt([body("\"", 1), body("'", 2)]),
    ]));
});

static WITH_ATTRIBUTES: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(group(
        1,
        seq([
            lit("<?php"),
            plus(space()),
            lit("$component->withAttributes(["),
            lazy_star(any()),
            lit("]);"),
            star(space()),
            lit("?>"),
        ]),
    ));
});

static LEADING_PHP: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        anchor(Anchor::InputStart),
        star(space()),
        lit("<?php"),
        group(1, lazy_star(any())),
        lit("?>"),
    ]));
});

static USE_DIRECTIVE: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        not_behind(class(Set::word().union(Set::of(b"@"))), 1),
        lit("@use"),
        star(space()),
        lit("("),
        star(none_of(")")),
        lit(")"),
    ]));
});

static COMMENT_PLACEHOLDER: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("[BLADE_COMMENT:"),
        group(1, plus(class(Set::digit()))),
        lit("]"),
    ]));
});

fn island_pattern(level: i64) -> Pattern {
    return Pattern::new(seq([
        group(
            1,
            seq([
                lit("[STARTISLAND:"),
                group(2, plus(class(Set::digit()))),
                lit(&format!(":{level}]")),
            ]),
        ),
        lit("("),
        group(
            3,
            star(alt([
                possessive_plus(none_of("()")),
                seq([lit("("), recurse(3), lit(")")]),
            ])),
        ),
        lit(")"),
        group(4, lazy_star(any())),
        group(5, lit(&format!("[ENDISLAND:{level}]"))),
    ]));
}

impl Compiler<'_> {
    const fn livewire(&self) -> Option<&super::Livewire> {
        return self.environment.livewire.as_ref();
    }

    fn deterministic_key(&mut self) -> String {
        let hash = self.livewire_path_hash.unwrap_or_default();
        let key = format!("lw-{hash}-{}", self.livewire_keys);
        self.livewire_keys = self.livewire_keys.saturating_add(1);
        return key;
    }

    fn script_key(&mut self) -> String {
        let hash = crc32(self.path.unwrap_or_default().as_bytes());
        let key = format!("{hash}-{}", self.livewire_scripts);
        self.livewire_scripts = self.livewire_scripts.saturating_add(1);
        return key;
    }

    fn record_livewire(
        &mut self,
        component: LivewireName,
        arguments: LivewireArguments,
        key: Option<String>,
        origin: u32,
    ) {
        let location = self.location(origin);
        self.references.livewire.push(LivewireReference {
            component,
            arguments,
            key,
            location,
        });
    }
}

pub(crate) fn directive(
    compiler: &mut Compiler<'_>,
    statement: &Statement,
    origin: u32,
) -> Result<Option<Text>, CompileError> {
    if compiler.livewire().is_none() {
        return Ok(None);
    }
    let value = Compiler::custom_value(statement.arguments.as_ref());
    let build = Build::at(origin);
    let output = match statement.name.string().as_str() {
        "livewireScripts" | "livewireScriptConfig" | "livewireStyles" => {
            let method = match statement.name.string().as_str() {
                "livewireScripts" => "scripts",
                "livewireScriptConfig" => "scriptConfig",
                _ => "styles",
            };
            build
                .lit(&format!("{{!! {FRONTEND}::{method}("))
                .add(&value)
                .lit(") !!}")
                .done()
        }
        "this" => build.lit("window.Livewire.find('{{ $_instance->getId() }}')").done(),
        "livewire" => render_component(compiler, &value, origin)?,
        "script" => scripts_and_assets(compiler, Buffered::Script, origin),
        "endscript" => scripts_and_assets(compiler, Buffered::EndScript, origin),
        "assets" => scripts_and_assets(compiler, Buffered::Assets, origin),
        "endassets" => scripts_and_assets(compiler, Buffered::EndAssets, origin),
        "persist" => build
            .lit("<?php app(\"livewire\")->forceAssetInjection(); ?><div x-persist=\"<?php echo e(")
            .add(&value)
            .lit("); ?>\">")
            .done(),
        "endpersist" => build.lit("</div>").done(),
        "teleport" => build
            .lit("<template x-teleport=\"<?php echo e(")
            .add(&value)
            .lit("); ?>\">")
            .done(),
        "endteleport" => build.lit("</template>").done(),
        "entangle" => build
            .lit("<?php if ((object) (")
            .add(&value)
            .lit(") instanceof \\Livewire\\WireDirective) : ?>window.Livewire.find('{{ $__livewire->getId() }}').entangle('{{ ")
            .add(&value)
            .lit("->value() }}'){{ ")
            .add(&value)
            .lit("->hasModifier('live') ? '.live' : '' }}<?php else : ?>window.Livewire.find('{{ $__livewire->getId() }}').entangle('{{ ")
            .add(&value)
            .lit(" }}')<?php endif; ?>")
            .done(),
        "island" => build
            .lit("<?php if (isset($__livewire)) echo $__livewire->renderIslandDirective(")
            .add(&value)
            .lit("); ?>")
            .done(),
        _ => return Ok(None),
    };
    return Ok(Some(output));
}

#[derive(Debug, Clone, Copy)]
enum Buffered {
    Script,
    EndScript,
    Assets,
    EndAssets,
}

fn scripts_and_assets(compiler: &mut Compiler<'_>, buffered: Buffered, origin: u32) -> Text {
    let code = match buffered {
        Buffered::Script => format!(
            "    <?php\n        $__scriptKey = '{}';\n        ob_start();\n    ?>",
            compiler.script_key()
        ),
        Buffered::EndScript => "    <?php\n        $__output = ob_get_clean();\n\n        \\Livewire\\store($this)->push('scripts', $__output, $__scriptKey)\n    ?>".to_owned(),
        Buffered::Assets => format!(
            "    <?php\n        $__assetKey = '{}';\n\n        ob_start();\n    ?>",
            compiler.script_key()
        ),
        Buffered::EndAssets => format!(
            "    <?php\n        $__output = ob_get_clean();\n\n        // If the asset has already been loaded anywhere during this request, skip it...\n        if (in_array($__assetKey, {ASSETS}::$alreadyRunAssetKeys)) {{\n            // Skip it...\n        }} else {{\n            {ASSETS}::$alreadyRunAssetKeys[] = $__assetKey;\n\n            // Check if we're in a Livewire component or not and store the asset accordingly...\n            if (isset($this)) {{\n                \\Livewire\\store($this)->push('assets', $__output, $__assetKey);\n            }} else {{\n                {ASSETS}::$nonLivewireAssets[$__assetKey] = $__output;\n            }}\n        }}\n    ?>"
        ),
    };
    return Text::literal(&code, origin);
}

fn render_component(
    compiler: &mut Compiler<'_>,
    value: &Text,
    origin: u32,
) -> Result<Text, CompileError> {
    let mut key: Option<Text> = None;
    let expression = KEY_ARGUMENT.replace(value, |captures| {
        let found = captures.or_empty(value, 1).trim();
        if found.truthy() {
            key = Some(found);
        }
        return Ok::<_, CompileError>(Text::default());
    })?;
    let mut slots: Option<Text> = None;
    let expression = SLOTS_ARGUMENT.replace(&expression, |captures| {
        slots = Some(captures.or_empty(&expression, 1).trim());
        return Ok::<_, CompileError>(Text::default());
    })?;
    if !compiler.generated.contains(&origin) {
        let parts = arguments(&expression);
        let component = parts.first().map_or_else(
            || return LivewireName::Dynamic(String::new()),
            |first| {
                return string_literal(first).map_or_else(
                    || return LivewireName::Dynamic(first.string()),
                    LivewireName::Literal,
                );
            },
        );
        let rest = parts.get(1).map_or_default(Text::string);
        compiler.record_livewire(
            component,
            LivewireArguments::Expression(rest),
            key.as_ref().map(Text::string),
            origin,
        );
    }
    let deterministic = compiler.deterministic_key();
    return Ok(Build::at(origin)
        .lit("<?php\n$__split = function ($name, $params = []) {\n    return [$name, $params];\n};\n[$__name, $__params] = $__split(")
        .add(&expression)
        .lit(");\n\n$__keyOuter = $__key ?? null;\n\n$__key = ")
        .add(&key.unwrap_or_else(|| return Text::literal("null", origin)))
        .lit(";\n$__componentSlots = ")
        .add(&slots.unwrap_or_else(|| return Text::literal("[]", origin)))
        .lit(&format!(
            ";\n\n$__key ??= {KEYS}::generateKey('{deterministic}', $__key);\n\n$__html = app('livewire')->mount($__name, $__params, $__key, $__componentSlots);\n\necho $__html;\n\nunset($__html);\nunset($__key);\n$__key = $__keyOuter;\nunset($__keyOuter);\nunset($__name);\nunset($__params);\nunset($__componentSlots);\nunset($__split);\n?>"
        ))
        .done());
}

pub(crate) fn precompile(compiler: &mut Compiler<'_>, value: &Text) -> Result<Text, CompileError> {
    let Some(settings) = compiler.livewire().cloned() else {
        return Ok(value.clone());
    };
    let signature = compiler.path.map_or_else(
        || return value.bytes().to_vec(),
        |path| return path.as_bytes().to_vec(),
    );
    let hash = crc32(&signature);
    if compiler.livewire_path_hash != Some(hash) {
        compiler.livewire_path_hash = Some(hash);
        compiler.livewire_keys = 0;
    }
    let value = tags(compiler, value)?;
    let value = if settings.markers == Markers::Injected || settings.keys == SmartKeys::Enabled {
        morph(compiler, &value, settings.markers, settings.keys)?
    } else {
        value
    };
    if settings.keys == SmartKeys::Enabled {
        return wire_keys(compiler, &value);
    }
    return Ok(value);
}

fn tag_attributes(
    compiler: &Compiler<'_>,
    captures: &Captures,
    value: &Text,
    index: usize,
) -> Result<Attributes, CompileError> {
    let mut attributes = Attributes::default();
    parse_attributes(
        &captures.or_empty(value, index),
        FRESH_ECHO,
        compiler.environment.short_open_tag,
        &mut attributes,
    )?;
    let snapshot = attributes.entries.clone();
    for (index, (key, item)) in snapshot.iter().enumerate() {
        if key == ":"
            && item.is(b"true")
            && let Some((next_key, next_value)) = snapshot.get(index.saturating_add(1))
            && next_value.is(b"true")
        {
            let origin = next_value.origin(0);
            attributes.set(
                next_key.clone(),
                Text::literal(&format!("${next_key}"), origin),
            );
            attributes.remove(":");
        }
    }
    return Ok(attributes);
}

enum Resolved {
    Directive(Text),
    Component {
        component: Text,
        attributes: Attributes,
        key: Option<Text>,
    },
}

fn resolve_tag(
    compiler: &mut Compiler<'_>,
    captures: &Captures,
    value: &Text,
    origin: u32,
) -> Result<Resolved, CompileError> {
    let mut attributes = tag_attributes(compiler, captures, value, 2)?;
    let name = captures.or_empty(value, 1);
    if name.is(b"styles") {
        return Ok(Resolved::Directive(Text::literal(
            "@livewireStyles",
            origin,
        )));
    }
    if name.is(b"scripts") {
        return Ok(Resolved::Directive(Text::literal(
            "@livewireScripts",
            origin,
        )));
    }
    let component = if name.is(b"dynamic-component") || name.is(b"is") {
        let component = attributes
            .get("component")
            .or_else(|| return attributes.get("is"))
            .cloned()
            .ok_or_else(|| {
                return CompileError::DynamicLivewireComponent {
                    location: compiler.location(origin),
                };
            })?;
        attributes.remove("component");
        attributes.remove("is");
        component
    } else {
        Build::at(origin).lit("'").add(&name).lit("'").done()
    };
    let key = attributes
        .get("key")
        .or_else(|| return attributes.get("wire:key"))
        .cloned();
    if key.is_some() {
        attributes.remove("key");
        attributes.remove("wire:key");
    }
    let component_name = string_literal(&component).map_or_else(
        || return LivewireName::Dynamic(component.string()),
        LivewireName::Literal,
    );
    compiler.record_livewire(
        component_name,
        LivewireArguments::Attributes(attributes.references()),
        key.as_ref().map(Text::string),
        origin,
    );
    compiler.generated.insert(origin);
    return Ok(Resolved::Component {
        component,
        attributes,
        key,
    });
}

fn tags(compiler: &mut Compiler<'_>, value: &Text) -> Result<Text, CompileError> {
    let value = SLOT.replace(value, |captures| {
        let origin = value.origin(captures.whole().start);
        let name = captures.or_empty(value, 3);
        return Ok::<_, CompileError>(
            Build::at(origin)
                .lit("<?php if (isset($__slotName)) { $__slotNameOriginal = $__slotName; } ?>\n<?php $__slotName = ")
                .add(&name)
                .lit("; ?>\n<?php ob_start(); ?>\n")
                .done(),
        );
    })?;
    let value = SLOT_CLOSING.replace(&value, |captures| {
        let origin = value.origin(captures.whole().start);
        return Ok::<_, CompileError>(Text::literal(
            "<?php $__slotContent = ob_get_clean(); ?>\n<?php $__slots[$__slotName] = $__slotContent; ?>\n<?php if (isset($__slotNameOriginal)) { $__slotName = $__slotNameOriginal; unset($__slotNameOriginal); } ?>\n",
            origin,
        ));
    })?;
    let value = OPENING.replace(&value, |captures| {
        let origin = value.origin(captures.whole().start);
        let (component, attributes, key) = match resolve_tag(compiler, captures, &value, origin)? {
            Resolved::Directive(directive) => return Ok::<_, CompileError>(directive),
            Resolved::Component {
                component,
                attributes,
                key,
            } => (component, attributes, key),
        };
        return Ok(Build::at(origin)
            .lit("<?php if (isset($__component)) { $__componentOriginal = $__component; } ?>\n")
            .lit("<?php if (isset($__key)) { $__keyOriginal = $__key; } ?>\n")
            .lit("<?php if (isset($__attributes)) { $__attributesOriginal = $__attributes; } ?>\n")
            .lit("<?php if (isset($__slots)) { $__slotsOriginal = $__slots; } ?>\n")
            .lit("<?php $__component = ")
            .add(&component)
            .lit("; ?>\n<?php $__key = ")
            .add(&key.unwrap_or_else(|| return Text::literal("null", origin)))
            .lit("; ?>\n<?php $__attributes = [")
            .add(&attributes_to_string(&attributes.entries, None, origin))
            .lit("]; ?>\n<?php $__slots = []; ?>\n<?php ob_start(); ?>\n")
            .done());
    })?;
    let value = CLOSING.replace(&value, |captures| {
        let origin = value.origin(captures.whole().start);
        compiler.generated.insert(origin);
        return Ok::<_, CompileError>(Text::literal(
            "<?php $__slots['default'] = ob_get_clean(); ?>\n@livewire($__component, $__attributes, key($__key), $__slots ?? [])\n<?php if (isset($__componentOriginal)) { $__component = $__componentOriginal; unset($__componentOriginal); } ?>\n<?php if (isset($__keyOriginal)) { $__key = $__keyOriginal; unset($__keyOriginal); } ?>\n<?php if (isset($__attributesOriginal)) { $__attributes = $__attributesOriginal; unset($__attributesOriginal); } ?>\n<?php if (isset($__slotsOriginal)) { $__slots = $__slotsOriginal; unset($__slotsOriginal); } ?>\n",
            origin,
        ));
    })?;
    return OPENING_OR_SELF.replace(&value, |captures| {
        let origin = value.origin(captures.whole().start);
        let (component, attributes, key) = match resolve_tag(compiler, captures, &value, origin)? {
            Resolved::Directive(directive) => return Ok::<_, CompileError>(directive),
            Resolved::Component {
                component,
                attributes,
                key,
            } => (component, attributes, key),
        };
        let build = Build::at(origin)
            .lit("@livewire(")
            .add(&component)
            .lit(", [")
            .add(&attributes_to_string(&attributes.entries, None, origin))
            .lit("]");
        let build = match key {
            Some(key) => build.lit(", key(").add(&key).lit("))"),
            None => build.lit(")"),
        };
        return Ok(build.done());
    });
}

fn morph(
    compiler: &Compiler<'_>,
    template: &Text,
    markers: Markers,
    keys: SmartKeys,
) -> Result<Text, CompileError> {
    let (opening, closing) = morphed_directives(compiler);
    let found = STATEMENT.all(template.bytes())?;
    if found.is_empty() {
        return Ok(template.clone());
    }
    let excluded = ignored_ranges(template.bytes())?;
    let mut found: Vec<Option<Captures>> = found.into_iter().map(Some).collect();
    let original = template;
    let mut view = Backward {
        original,
        boundary: original.len(),
        tail: Vec::new(),
        tail_length: 0,
    };
    let mut index = found.len();
    while index > 0 {
        index = index.saturating_sub(1);
        let Some(Some(captures)) = found.get(index).cloned() else {
            continue;
        };
        let mut whole = captures.or_empty(original, 0);
        let name = captures.or_empty(original, 1);
        let mut arguments = captures.text(original, 3).filter(Text::truthy);
        let mut inner = captures.text(original, 4).filter(Text::truthy);
        let position = captures.whole().start;
        if name.starts_with(b"@") {
            continue;
        }
        if excluded
            .iter()
            .any(|(start, end)| return position >= *start && position < *end)
        {
            continue;
        }
        while inner.is_some() && whole.ends_with(b")") && !super::php::balanced(whole.bytes()) {
            let after_position = position.saturating_add(whole.len());
            if after_position >= view.len() {
                break;
            }
            let (rest, parenthesis) = view.until_parenthesis(after_position);
            let mut closed = rest.clone();
            closed.push_str(")", parenthesis);
            if let Some(previous) = index.checked_sub(1)
                && found
                    .get(previous)
                    .and_then(Option::as_ref)
                    .is_some_and(|previous| {
                        return closed.contains(
                            previous
                                .range(0)
                                .map_or_default(|range| return original.slice(range))
                                .bytes(),
                        );
                    })
            {
                if let Some(slot) = found.get_mut(previous) {
                    *slot = None;
                }
                index = previous;
            }
            whole.push(&closed);
            if let Some(arguments) = arguments.as_mut() {
                arguments.push(&closed);
            }
            if let Some(inner) = inner.as_mut() {
                inner.push(&rest);
            }
        }
        let decision = if opening.is_match(whole.bytes())? {
            prefix_opening(&view, &whole, position, markers, keys)?
        } else if closing.is_match(whole.bytes())? {
            suffix_closing(&view, &whole, position, markers, keys)?
        } else if LOOP_EMPTY.is_match(whole.bytes())? {
            suffix_loop_empty(&view, &whole, position, keys)
        } else if EARLY_EXIT.is_match(whole.bytes())? {
            early_exit(&view, &whole, position, &name, arguments.as_ref(), markers)?
        } else {
            None
        };
        if let Some((removed, replacement)) = decision {
            view.replace(position, removed, replacement);
        }
    }
    return Ok(view.finish());
}

const MORPHED: [&str; 12] = [
    "if", "unless", "error", "isset", "empty", "auth", "guest", "switch", "foreach", "forelse",
    "while", "for",
];

fn morphed_directives(compiler: &Compiler<'_>) -> (Pattern, Pattern) {
    let mut openings: Vec<String> = MORPHED
        .iter()
        .map(|name| return (*name).to_owned())
        .collect();
    for condition in compiler.environment.directives.conditions() {
        if !openings.contains(condition) {
            openings.push(condition.clone());
        }
    }
    let closings: Vec<String> = openings
        .iter()
        .map(|name| return format!("end{name}"))
        .collect();
    return (directives_pattern(&openings), directives_pattern(&closings));
}

fn directives_pattern(names: &[String]) -> Pattern {
    let mut sorted: Vec<&String> = names.iter().collect();
    sorted.sort_by_key(|name| return std::cmp::Reverse(name.len()));
    let alternatives = sorted
        .into_iter()
        .map(|name| {
            let mut nodes = vec![lit("@"), ilit(name), not_ahead(class(Set::alpha()))];
            if name.starts_with("empty") {
                nodes.push(star(class(Set::of(b" \t\x0B\x0C"))));
                nodes.push(lit("("));
            }
            return Node::Seq(nodes);
        })
        .collect();
    return Pattern::new(Node::Alt(alternatives));
}

fn ignored_ranges(template: &[u8]) -> Result<Vec<(usize, usize)>, CompileError> {
    let mut ranges = Vec::new();
    let mut stack: Vec<(String, usize)> = Vec::new();
    for captures in IGNORED_TAG.all(template)? {
        let whole = captures.whole();
        if let Some(opening) = captures.range(1) {
            let kind = String::from_utf8_lossy(template.get(opening).unwrap_or_default())
                .to_ascii_lowercase();
            stack.push((kind, whole.start));
            continue;
        }
        if let Some(closing) = captures.range(2) {
            let kind = String::from_utf8_lossy(template.get(closing).unwrap_or_default())
                .to_ascii_lowercase();
            if let Some(slot) = stack.iter().rposition(|(open, _)| return *open == kind) {
                let (_, start) = stack.remove(slot);
                ranges.push((start, whole.end));
            }
        }
    }
    return Ok(ranges);
}

fn wrap(inner: &str) -> String {
    if inner.is_empty() {
        return String::new();
    }
    return format!("{CHECK_OPEN}{inner}{CHECK_CLOSE}");
}

struct Backward<'t> {
    original: &'t Text,
    boundary: usize,
    tail: Vec<Text>,
    tail_length: usize,
}

impl Backward<'_> {
    const fn len(&self) -> usize {
        return self.boundary.saturating_add(self.tail_length);
    }

    fn from(&self, at: usize, limit: usize) -> Text {
        let mut read = Text::default();
        if at < self.boundary {
            let end = self.boundary.min(at.saturating_add(limit));
            read.push(&self.original.slice(at..end));
        }
        let mut skip = at.saturating_sub(self.boundary);
        for piece in self.tail.iter().rev() {
            if read.len() >= limit {
                break;
            }
            if skip >= piece.len() {
                skip = skip.saturating_sub(piece.len());
                continue;
            }
            let wanted = limit.saturating_sub(read.len());
            read.push(&piece.slice(skip..skip.saturating_add(wanted)));
            skip = 0;
        }
        return read;
    }

    fn until_parenthesis(&self, at: usize) -> (Text, u32) {
        let mut segment = Text::default();
        if at < self.boundary {
            let piece = self.original.slice(at..self.boundary);
            if let Some(closing) = piece.find(b")", 0) {
                return (piece.to(closing), piece.origin(closing));
            }
            segment.push(&piece);
        }
        let mut skip = at.saturating_sub(self.boundary);
        for piece in self.tail.iter().rev() {
            if skip >= piece.len() {
                skip = skip.saturating_sub(piece.len());
                continue;
            }
            let rest = piece.from(skip);
            skip = 0;
            if let Some(closing) = rest.find(b")", 0) {
                segment.push(&rest.to(closing));
                return (segment, rest.origin(closing));
            }
            segment.push(&rest);
        }
        let origin = segment.origin(segment.len());
        return (segment, origin);
    }

    fn replace(&mut self, position: usize, removed: usize, replacement: Text) {
        let end = position.saturating_add(removed);
        if end <= self.boundary {
            let middle = self.original.slice(end..self.boundary);
            self.tail_length = self
                .tail_length
                .saturating_add(middle.len())
                .saturating_add(replacement.len());
            self.tail.push(middle);
            self.tail.push(replacement);
        } else {
            let rest = self.from(end, usize::MAX);
            self.tail_length = rest.len().saturating_add(replacement.len());
            self.tail = vec![rest, replacement];
        }
        self.boundary = position;
    }

    fn finish(self) -> Text {
        let mut joined = self.original.to(self.boundary);
        for piece in self.tail.iter().rev() {
            joined.push(piece);
        }
        return joined;
    }

    fn followed_by(&self, at: usize, value: &str) -> bool {
        return !value.is_empty()
            && self
                .from(at, value.len())
                .bytes()
                .eq_ignore_ascii_case(value.as_bytes());
    }
}

fn inside_html_tag(template: &[u8], position: usize) -> bool {
    let before = template.get(..position).unwrap_or_default();
    let mut search_from = before.len();
    while search_from > 0 {
        let Some(bracket) = before
            .get(..search_from)
            .unwrap_or_default()
            .iter()
            .rposition(|byte| return *byte == b'<')
        else {
            return false;
        };
        let segment = before.get(bracket..).unwrap_or_default();
        let rest = segment.get(1..).unwrap_or_default();
        if rest.starts_with(b"?") || rest.starts_with(b"!--") {
            search_from = bracket;
            continue;
        }
        let tag_like = match rest {
            [b'/', next, ..] | [next, ..] if next.is_ascii_alphabetic() => true,
            [b'!', next, ..] if next.is_ascii_alphabetic() => true,
            _ => {
                let unslashed = rest.strip_prefix(b"/").unwrap_or(rest);
                unslashed.starts_with(b"{{") || unslashed.starts_with(b"{!!")
            }
        };
        if !tag_like {
            search_from = bracket;
            continue;
        }
        return !closing_bracket(segment);
    }
    return false;
}

fn closing_bracket(segment: &[u8]) -> bool {
    let mut single = false;
    let mut double = false;
    let mut parentheses = 0_usize;
    let mut braces = 0_usize;
    for (index, character) in segment.iter().enumerate().skip(1) {
        let previous = segment
            .get(index.saturating_sub(1))
            .copied()
            .unwrap_or_default();
        if !double && *character == b'\'' && previous != b'\\' {
            single = !single;
        } else if !single && *character == b'"' && previous != b'\\' {
            double = !double;
        } else if !single && !double {
            match character {
                b'(' => parentheses = parentheses.saturating_add(1),
                b')' => parentheses = parentheses.saturating_sub(1),
                b'{' => braces = braces.saturating_add(1),
                b'}' => braces = braces.saturating_sub(1),
                b'>' if parentheses == 0 && braces == 0 => return true,
                _ => {}
            }
        }
    }
    return false;
}

type Decision = Option<(usize, Text)>;

fn replace_outside_tag(
    view: &Backward<'_>,
    position: usize,
    found: &Text,
    replacement: &Text,
    prefix: &str,
    suffix: &str,
) -> Decision {
    let position = position.min(view.len());
    if inside_html_tag(view.original.bytes(), position) {
        return None;
    }
    let origin = view.original.origin(position);
    let mut replaced = Text::literal(prefix, origin);
    replaced.push(replacement);
    replaced.push_str(suffix, origin);
    return Some((found.len(), replaced));
}

fn prefix_opening(
    view: &Backward<'_>,
    found: &Text,
    position: usize,
    markers: Markers,
    keys: SmartKeys,
) -> Result<Decision, CompileError> {
    let mut prefix = String::new();
    let mut suffix = String::new();
    if markers == Markers::Injected {
        prefix.push_str("<!--[if BLOCK]><![endif]-->");
    }
    if keys == SmartKeys::Enabled && IS_LOOP.is_match(found.bytes())? {
        prefix.push_str(OPEN_LOOP);
        suffix.push_str(START_LOOP_ITERATION);
    }
    if prefix.is_empty() && suffix.is_empty() {
        return Ok(None);
    }
    let (prefix, suffix) = (wrap(&prefix), wrap(&suffix));
    if view.followed_by(position.saturating_add(found.len()), &suffix) {
        return Ok(None);
    }
    return Ok(replace_outside_tag(
        view, position, found, found, &prefix, &suffix,
    ));
}

fn suffix_closing(
    view: &Backward<'_>,
    found: &Text,
    position: usize,
    markers: Markers,
    keys: SmartKeys,
) -> Result<Decision, CompileError> {
    let found = found.rtrim();
    let mut prefix = String::new();
    let mut suffix = String::new();
    if markers == Markers::Injected {
        suffix.push_str("<!--[if ENDBLOCK]><![endif]-->");
    }
    if keys == SmartKeys::Enabled && IS_END_LOOP.is_match(found.bytes())? {
        prefix.push_str(END_LOOP);
        suffix.push_str(CLOSE_LOOP);
    }
    if prefix.is_empty() && suffix.is_empty() {
        return Ok(None);
    }
    let (prefix, suffix) = (wrap(&prefix), wrap(&suffix));
    let end = position.saturating_add(found.len());
    let word_follows = view
        .from(end, 1)
        .bytes()
        .first()
        .is_some_and(|byte| return byte.is_ascii_alphanumeric() || *byte == b'_');
    if word_follows || view.followed_by(end, &suffix) {
        return Ok(None);
    }
    return Ok(replace_outside_tag(
        view, position, &found, &found, &prefix, &suffix,
    ));
}

fn suffix_loop_empty(
    view: &Backward<'_>,
    found: &Text,
    position: usize,
    keys: SmartKeys,
) -> Decision {
    let found = found.rtrim();
    if keys != SmartKeys::Enabled {
        return None;
    }
    let prefix = wrap(END_LOOP);
    let suffix = wrap(CLOSE_LOOP);
    let end = position.saturating_add(found.len());
    let mut probe = end;
    let parenthesis_follows = loop {
        let next = view.from(probe, 1);
        match next.bytes().first() {
            Some(byte) if b" \t\n\x0B\x0C\r".contains(byte) => probe = probe.saturating_add(1),
            Some(byte) => break *byte == b'(',
            None => break false,
        }
    };
    if parenthesis_follows || view.followed_by(end, &suffix) {
        return None;
    }
    return replace_outside_tag(view, position, &found, &found, &prefix, &suffix);
}

fn early_exit(
    view: &Backward<'_>,
    found: &Text,
    position: usize,
    directive: &Text,
    expression: Option<&Text>,
    markers: Markers,
) -> Result<Decision, CompileError> {
    if markers != Markers::Injected {
        return Ok(None);
    }
    let origin = found.origin(0);
    let marker = wrap("<!--[if ENDBLOCK]><![endif]-->");
    let keyword = directive.string();
    let replacement = match expression {
        Some(expression) => EXIT_LEVEL.find(expression.bytes(), 0)?.map_or_else(
            || {
                return Build::at(origin)
                    .lit("<?php if")
                    .add(expression)
                    .lit(&format!(": ?>{marker}<?php {keyword}; ?><?php endif; ?>"))
                    .done();
            },
            |captures| {
                return Text::literal(
                    &format!(
                        "{marker}<?php {keyword} {}; ?>",
                        php_max_one(&captures.or_empty(expression, 1).string())
                    ),
                    origin,
                );
            },
        ),
        None => Text::literal(&format!("{marker}<?php {keyword}; ?>"), origin),
    };
    return Ok(replace_outside_tag(
        view,
        position,
        found,
        &replacement,
        "",
        "",
    ));
}

fn wire_keys(compiler: &Compiler<'_>, contents: &Text) -> Result<Text, CompileError> {
    let cleaned = LIVEWIRE_SELF_CLOSING.replace(contents, |_| {
        return Ok::<_, CompileError>(Text::literal("<__livewire-component-placeholder__>", 0));
    })?;
    let mut contents = contents.clone();
    for captures in WIRE_KEY.all(cleaned.bytes())? {
        let key = captures.or_empty(&cleaned, 0);
        if key.is_empty() {
            continue;
        }
        let expression = key_expression(compiler, &captures.or_empty(&cleaned, 1))?;
        let mut replaced = Text::default();
        let mut start = 0;
        while let Some(found) = contents.find(key.bytes(), start) {
            replaced.push(&contents.slice(start..found));
            let origin = contents.origin(found);
            replaced.push(
                &Build::at(origin)
                    .lit(&format!("<?php {KEYS}::$currentLoop['key'] = "))
                    .add(&expression)
                    .lit("; ?>")
                    .done(),
            );
            replaced.push(&contents.slice(found..found.saturating_add(key.len())));
            start = found.saturating_add(key.len());
        }
        replaced.push(&contents.from(start));
        contents = replaced;
    }
    return WITH_ATTRIBUTES.replace(&contents, |captures| {
        let origin = contents.origin(captures.whole().start);
        return Ok::<_, CompileError>(
            Build::at(origin)
                .add(&captures.or_empty(&contents, 1))
                .lit(&format!(
                    "\n<?php {KEYS}::processComponentKey($component); ?>\n"
                ))
                .done(),
        );
    });
}

fn key_expression(compiler: &Compiler<'_>, key: &Text) -> Result<Text, CompileError> {
    let echoed = compile_echos(key, compiler.echo())?;
    let echoed = if echoed.starts_with(b"\r\n") {
        echoed.from(2)
    } else if echoed.starts_with(b"\n") || echoed.starts_with(b"\r") {
        echoed.from(1)
    } else {
        echoed
    };
    let replaced = concatenate_echos(&echoed, compiler.environment.short_open_tag)?;
    let origin = key.origin(0);
    return Ok(Build::at(origin).lit("'").add(&replaced).lit("'").done());
}

#[derive(Debug, Default)]
struct IslandState {
    current: i64,
    max: i64,
    started: i64,
    set_aside: Vec<(String, Text)>,
    prefix: String,
}

pub(crate) fn islands(compiler: &mut Compiler<'_>, content: &Text) -> Result<Text, CompileError> {
    let Some(settings) = compiler.livewire().cloned() else {
        return Ok(content.clone());
    };
    if !content.contains(b"@endisland") {
        return Ok(content.clone());
    }
    let signature = compiler
        .path
        .map_or_else(|| return crc32(content.bytes()).to_string(), str::to_owned);
    let imports = extract_imports(content)?;
    let mut comments = Vec::new();
    let stripped = COMMENT.replace(content, |captures| {
        let origin = content.origin(captures.whole().start);
        let placeholder = Text::literal(&format!("[BLADE_COMMENT:{}]", comments.len()), origin);
        comments.push(captures.or_empty(content, 0));
        return Ok::<_, CompileError>(placeholder);
    })?;
    let mut state = IslandState {
        current: 1,
        max: 1,
        started: 1,
        set_aside: Vec::new(),
        prefix: "[LIVEWIRE_DIRECTIVE:".to_owned(),
    };
    while stripped.contains(state.prefix.as_bytes()) {
        state.prefix.push('_');
    }
    let result = statements(&stripped, |statement| {
        return Ok(island_statement(&mut state, statement));
    })?;
    let result = restore_set_aside(&result, &state.set_aside);
    let result = COMMENT_PLACEHOLDER.replace(&result, |captures| {
        let index = captures.or_empty(&result, 1).string().parse::<usize>().ok();
        return Ok::<_, CompileError>(
            index
                .and_then(|index| return comments.get(index).cloned())
                .unwrap_or_default(),
        );
    })?;
    let mut result = result;
    let mut level = state.max;
    while level >= state.current {
        let pattern = island_pattern(level);
        let current = result.clone();
        result = pattern.replace(&current, |captures| {
            let origin = current.origin(captures.whole().start);
            let occurrence = captures.or_empty(&current, 2).string();
            let expression = captures.or_empty(&current, 3);
            let mut inner = captures.or_empty(&current, 4);
            if inner.contains(b"@placeholder") {
                inner = inner.replace_str(
                    "@placeholder",
                    "<?php if (isset($__placeholder)) { ob_start(); } if (isset($__placeholder)): ?>",
                );
                inner = inner.replace_str(
                    "@endplaceholder",
                    "<?php endif; if (isset($__placeholder)) { echo ob_get_clean(); return; } ?>",
                );
            } else {
                inner = Text::concat(&[
                    &Text::literal("<?php if (isset($__placeholder)) { echo $__placeholder; return; } ?>\n\n", origin),
                    &inner,
                ]);
            }
            return Ok::<_, CompileError>(compile_island(
                compiler,
                &settings,
                &signature,
                imports.as_ref(),
                &occurrence,
                &expression,
                &inner,
                origin,
            ));
        })?;
        level = level.saturating_sub(1);
    }
    return Ok(result);
}

fn island_statement(state: &mut IslandState, statement: &Statement) -> Text {
    let origin = statement.whole.origin(0);
    let compiled = if statement.name.is(b"island") {
        let value = Compiler::custom_value(statement.arguments.as_ref());
        state.max = state.max.max(state.current);
        let text = Build::at(origin)
            .lit(&format!(
                "[STARTISLAND:{}:{}](",
                state.started, state.current
            ))
            .add(&value)
            .lit(")")
            .done();
        state.started = state.started.saturating_add(1);
        state.current = state.current.saturating_add(1);
        text
    } else if statement.name.is(b"endisland") {
        state.current = state.current.saturating_sub(1);
        Text::literal(&format!("[ENDISLAND:{}]", state.current), origin)
    } else {
        let placeholder = format!("{}{}]", state.prefix, state.set_aside.len());
        state
            .set_aside
            .push((placeholder.clone(), statement.whole.clone()));
        return Text::literal(&placeholder, origin);
    };
    if statement.arguments.is_some() {
        return compiled;
    }
    return Text::concat(&[&compiled, &statement.whitespace]);
}

fn restore_set_aside(result: &Text, set_aside: &[(String, Text)]) -> Text {
    if set_aside.is_empty() {
        return result.clone();
    }
    let mut restored = Text::default();
    let mut at = 0;
    'scan: while at < result.len() {
        let mut best: Option<&(String, Text)> = None;
        for entry in set_aside {
            let matches = result
                .bytes()
                .get(at..at.saturating_add(entry.0.len()))
                .is_some_and(|slice| return slice == entry.0.as_bytes());
            if matches && best.is_none_or(|known| return entry.0.len() > known.0.len()) {
                best = Some(entry);
            }
        }
        if let Some((placeholder, directive)) = best {
            restored.push(directive);
            at = at.saturating_add(placeholder.len());
            continue 'scan;
        }
        restored.push(&result.slice(at..at.saturating_add(1)));
        at = at.saturating_add(1);
    }
    return restored;
}

fn extract_imports(content: &Text) -> Result<Option<Text>, CompileError> {
    let mut prefix = content
        .explode(b"@island", Some(2))
        .into_iter()
        .next()
        .unwrap_or_default();
    let mut imports: Vec<Text> = Vec::new();
    while let Some(captures) = LEADING_PHP.find(prefix.bytes(), 0)? {
        let body = captures.or_empty(&prefix, 1);
        let found: Vec<Text> = use_statements(body.bytes())
            .into_iter()
            .map(|range| return body.slice(range))
            .collect();
        if !found.is_empty() {
            let origin = body.origin(0);
            imports.push(
                Build::at(origin)
                    .lit("<?php\n")
                    .add(&Text::implode(&found, "\n", origin))
                    .lit("\n?>")
                    .done(),
            );
        }
        prefix = prefix.from(captures.whole().end);
    }
    for captures in USE_DIRECTIVE.all(prefix.bytes())? {
        imports.push(captures.or_empty(&prefix, 0));
    }
    if imports.is_empty() {
        return Ok(None);
    }
    let origin = imports
        .first()
        .map_or_default(|first| return first.origin(0));
    return Ok(Some(Text::implode(&imports, "\n", origin)));
}

#[expect(
    clippy::too_many_arguments,
    reason = "mirrors IslandCompiler::compileIsland and its instance state"
)]
fn compile_island(
    compiler: &mut Compiler<'_>,
    settings: &super::Livewire,
    signature: &str,
    imports: Option<&Text>,
    occurrence: &str,
    expression: &Text,
    inner: &Text,
    origin: u32,
) -> Text {
    let relative = after(signature, &compiler.environment.base_path);
    let hash = md5(relative.as_bytes())
        .get(..8)
        .unwrap_or_default()
        .to_owned();
    let token = format!("{hash}-{occurrence}");
    let path = settings
        .cache
        .join("islands")
        .join(format!("{token}.blade.php"));
    let output = if expression.trim().is_empty() {
        Text::literal(&format!("@island(token: '{token}')"), origin)
    } else {
        Build::at(origin)
            .lit("@island(")
            .add(expression)
            .lit(&format!(", token: '{token}')"))
            .done()
    };
    let mut source = scope_provider(expression, origin);
    source.push(inner);
    let source = match imports {
        Some(imports) => Text::concat(&[imports, &Text::literal("\n\n", origin), &source]),
        None => source,
    };
    compiler.islands.push(super::compiler::PendingIsland {
        token,
        source,
        path,
    });
    return output;
}

fn scope_provider(expression: &Text, origin: u32) -> Text {
    let build = Build::at(origin).lit("<?php\n");
    let build = if expression.trim().is_empty() {
        build
    } else {
        build
            .lit("// Extract directive's \"with\" parameter (overrides component properties)\n$__islandScope = (function($name = null, $token = null, $lazy = false, $defer = false, $always = false, $skip = false, $with = []) {\n    return $with;\n})(")
            .add(expression)
            .lit(");\nif (!empty($__islandScope)) {\n    extract($__islandScope, EXTR_OVERWRITE);\n}\n\n")
    };
    return build
        .lit("// Extract runtime \"with\" parameter if provided (overrides everything)\nif (isset($__runtimeWith) && is_array($__runtimeWith) && !empty($__runtimeWith)) {\n    extract($__runtimeWith, EXTR_OVERWRITE);\n}\n?>\n")
        .done();
}
