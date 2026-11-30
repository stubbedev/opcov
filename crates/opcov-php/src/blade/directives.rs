use std::sync::LazyLock;

use super::compiler::{
    Compiler, compile_comments, compile_echos, escaped_echos, raw_echos, regular_echos, statements,
};
use super::hash::xxh128;
use super::names::Components;
use super::pattern::{
    Anchor, Pattern, Set, anchor, any, class, group, ilit, lit, opt, plus, seq, space, star,
};
use super::php::{arguments, class_constant, string_literal};
use super::text::{Build, Text};
use super::{Ability, Authorization, CompileError, Inclusion, Injection};

static FOREACH: LazyLock<Pattern> = LazyLock::new(|| return loop_pattern(star(any())));
static FORELSE: LazyLock<Pattern> = LazyLock::new(|| return loop_pattern(plus(any())));

fn loop_pattern(iteration: super::pattern::Node) -> Pattern {
    return Pattern::new(seq([
        lit("("),
        star(lit(" ")),
        group(1, plus(any())),
        plus(lit(" ")),
        ilit("as"),
        plus(lit(" ")),
        group(2, iteration),
        lit(")"),
        anchor(Anchor::SubjectEnd),
    ]));
}

static LOOP_EXIT: LazyLock<Pattern> = LazyLock::new(|| {
    return Pattern::new(seq([
        lit("("),
        star(space()),
        group(1, seq([opt(lit("-")), plus(class(Set::digit()))])),
        star(space()),
        lit(")"),
        anchor(Anchor::SubjectEnd),
    ]));
});

const DEFINED_VARS: &str = ", array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1])";
const GATE: &str = "app(\\Illuminate\\Contracts\\Auth\\Access\\Gate::class)";

const PROPS: [&str; 3] = [
    "<?php $attributes ??= new \\Illuminate\\View\\ComponentAttributeBag;\n\n$__newAttributes = [];\n$__propNames = \\Illuminate\\View\\ComponentAttributeBag::extractPropNames(",
    ");\n\nforeach ($attributes->all() as $__key => $__value) {\n    if (in_array($__key, $__propNames)) {\n        $$__key = $$__key ?? $__value;\n    } else {\n        $__newAttributes[$__key] = $__value;\n    }\n}\n\n$attributes = new \\Illuminate\\View\\ComponentAttributeBag($__newAttributes);\n\nunset($__propNames);\nunset($__newAttributes);\n\nforeach (array_filter(",
    ", 'is_string', ARRAY_FILTER_USE_KEY) as $__key => $__value) {\n    $$__key = $$__key ?? $__value;\n}\n\n$__defined_vars = get_defined_vars();\n\nforeach ($attributes->all() as $__key => $__value) {\n    if (array_key_exists($__key, $__defined_vars)) unset($$__key);\n}\n\nunset($__defined_vars, $__key, $__value); ?>",
];

const AWARE: [&str; 2] = [
    "<?php foreach (",
    " as $__key => $__value) {\n    $__consumeVariable = is_string($__key) ? $__key : $__value;\n    $$__consumeVariable = is_string($__key) ? $__env->getConsumableComponentData($__key, $__value) : $__env->getConsumableComponentData($__value);\n} ?>",
];

fn opened(origin: u32, prefix: &str, expression: Option<&Text>, suffix: &str) -> Text {
    return Build::at(origin)
        .lit(prefix)
        .maybe(expression)
        .lit(suffix)
        .done();
}

fn fixed(origin: u32, value: &str) -> Text {
    return Text::literal(value, origin);
}

fn or_literal(expression: Option<&Text>, fallback: &str, origin: u32) -> Text {
    return expression
        .cloned()
        .unwrap_or_else(|| return Text::literal(fallback, origin));
}

fn stripped(expression: Option<&Text>) -> Text {
    return expression.map_or_default(Text::strip_parentheses);
}

fn literals(expression: &Text) -> Vec<String> {
    let trimmed = expression.trim();
    if let Some(name) = string_literal(&trimmed) {
        return vec![name];
    }
    let inner = if trimmed.starts_with(b"[") && trimmed.ends_with(b"]") {
        trimmed.slice(1..trimmed.len().saturating_sub(1))
    } else if trimmed.len() > 6
        && trimmed
            .bytes()
            .get(..6)
            .is_some_and(|prefix| return prefix.eq_ignore_ascii_case(b"array("))
        && trimmed.ends_with(b")")
    {
        trimmed.slice(6..trimmed.len().saturating_sub(1))
    } else {
        return Vec::new();
    };
    return arguments(&inner)
        .iter()
        .filter_map(string_literal)
        .collect();
}

fn loop_exit(origin: u32, keyword: &str, expression: Option<&Text>) -> Result<Text, CompileError> {
    let Some(expression) = expression.filter(|expression| return expression.truthy()) else {
        return Ok(fixed(origin, &format!("<?php {keyword}; ?>")));
    };
    if let Some(captures) = LOOP_EXIT.find(expression.bytes(), 0)? {
        let number = captures.or_empty(expression, 1).string();
        let level = php_max_one(&number);
        return Ok(fixed(origin, &format!("<?php {keyword} {level}; ?>")));
    }
    return Ok(Build::at(origin)
        .lit("<?php if")
        .add(expression)
        .lit(&format!(" {keyword}; ?>"))
        .done());
}

pub(crate) fn php_max_one(number: &str) -> String {
    let negative = number.starts_with('-');
    let digits = number.trim_start_matches('-').trim_start_matches('0');
    if negative || digits.is_empty() || digits == "1" {
        return "1".to_owned();
    }
    return number.to_owned();
}

fn split_push(expression: Option<&Text>) -> (Text, Option<Text>) {
    let mut parts = stripped(expression).explode(b",", None);
    if parts.len() > 2 {
        let last = parts.pop().unwrap_or_default().trim();
        let origin = last.origin(0);
        let condition = Text::implode(&parts, ",", origin);
        return (condition, Some(last));
    }
    let mut parts = parts.into_iter();
    return (parts.next().unwrap_or_default(), parts.next());
}

impl Compiler<'_> {
    pub(crate) fn builtin(
        &mut self,
        name: &str,
        expression: Option<&Text>,
        origin: u32,
    ) -> Result<Option<Text>, CompileError> {
        if let Some(compiled) = self.authorizations(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = scoped(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = translations(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = self.conditionals(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = self.loops(name, expression, origin)? {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = self.layouts(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = self.includes(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = self.components(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = self.stacks(name, expression, origin) {
            return Ok(Some(compiled));
        }
        if let Some(compiled) = self.helpers(name, expression, origin) {
            return Ok(Some(compiled));
        }
        return self.internals(name, expression, origin);
    }

    fn record_ability(
        &mut self,
        authorization: Authorization,
        expression: Option<&Text>,
        origin: u32,
    ) {
        let parts = arguments(&stripped(expression));
        let mut parts = parts.iter();
        let abilities = parts.next().map_or_default(literals);
        let location = self.location(origin);
        self.references.abilities.push(Ability {
            authorization,
            abilities,
            arguments: parts.map(Text::string).collect(),
            location,
        });
    }

    fn authorizations(
        &mut self,
        name: &str,
        expression: Option<&Text>,
        origin: u32,
    ) -> Option<Text> {
        let compiled = match name {
            "can" | "cannot" | "canany" | "elsecan" | "elsecannot" | "elsecanany" => {
                let (authorization, keyword, method) = match name {
                    "can" => (Authorization::Can, "if", "check"),
                    "cannot" => (Authorization::Cannot, "if", "denies"),
                    "canany" => (Authorization::Canany, "if", "any"),
                    "elsecan" => (Authorization::Elsecan, "elseif", "check"),
                    "elsecannot" => (Authorization::Elsecannot, "elseif", "denies"),
                    _ => (Authorization::Elsecanany, "elseif", "any"),
                };
                self.record_ability(authorization, expression, origin);
                opened(
                    origin,
                    &format!("<?php {keyword} ({GATE}->{method}"),
                    expression,
                    "): ?>",
                )
            }
            _ => return None,
        };
        return Some(compiled);
    }

    fn conditionals(&mut self, name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
        let guard = || return or_literal(expression, "()", origin);
        let compiled = match name {
            "auth" | "elseauth" | "guest" | "elseguest" => {
                let keyword = if name.starts_with("else") {
                    "elseif"
                } else {
                    "if"
                };
                let method = if name.ends_with("auth") {
                    "check"
                } else {
                    "guest"
                };
                Build::at(origin)
                    .lit(&format!("<?php {keyword}(auth()->guard"))
                    .add(&guard())
                    .lit(&format!("->{method}()): ?>"))
                    .done()
            }
            "env" => opened(origin, "<?php if(app()->environment", expression, "): ?>"),
            "production" => fixed(origin, "<?php if(app()->environment('production')): ?>"),
            "hassection" => opened(
                origin,
                "<?php if (! empty(trim($__env->yieldContent",
                expression,
                "))): ?>",
            ),
            "hasstack" => opened(
                origin,
                "<?php if (! $__env->isStackEmpty",
                expression,
                "): ?>",
            ),
            "sectionmissing" => opened(
                origin,
                "<?php if (empty(trim($__env->yieldContent",
                expression,
                "))): ?>",
            ),
            "if" => opened(origin, "<?php if", expression, ": ?>"),
            "unless" => opened(origin, "<?php if (! ", expression, "): ?>"),
            "elseif" => opened(origin, "<?php elseif", expression, ": ?>"),
            "else" => fixed(origin, "<?php else: ?>"),
            "isset" => opened(origin, "<?php if(isset", expression, "): ?>"),
            "endcan" | "endcannot" | "endcanany" | "endauth" | "endenv" | "endproduction"
            | "endguest" | "endif" | "endunless" | "endisset" | "endonce" | "endforelse"
            | "endempty" => fixed(origin, "<?php endif; ?>"),
            "switch" => {
                self.first_case_in_switch = true;
                opened(origin, "<?php switch", expression, ":")
            }
            "case" => {
                if self.first_case_in_switch {
                    self.first_case_in_switch = false;
                    opened(origin, "case ", expression, ": ?>")
                } else {
                    opened(origin, "<?php case ", expression, ": ?>")
                }
            }
            "default" => fixed(origin, "<?php default: ?>"),
            "endswitch" => fixed(origin, "<?php endswitch; ?>"),
            "once" => {
                let id = expression
                    .filter(|expression| return expression.truthy())
                    .map_or_else(
                        || return Text::literal(&format!("'{}'", self.uuid()), origin),
                        Text::strip_parentheses,
                    );
                Build::at(origin)
                    .lit("<?php if (! $__env->hasRenderedOnce(")
                    .add(&id)
                    .lit(")): $__env->markAsRenderedOnce(")
                    .add(&id)
                    .lit("); ?>")
                    .done()
            }
            "bool" => opened(
                origin,
                "<?php echo (",
                expression,
                " ? 'true' : 'false'); ?>",
            ),
            "checked" | "disabled" | "required" | "readonly" | "selected" => opened(
                origin,
                "<?php if",
                expression,
                &format!(": echo '{name}'; endif; ?>"),
            ),
            _ => return None,
        };
        return Some(compiled);
    }

    fn compile_empty(&mut self, expression: Option<&Text>, origin: u32) -> Text {
        if let Some(expression) = expression.filter(|expression| return expression.truthy()) {
            return opened(origin, "<?php if(empty", Some(expression), "): ?>");
        }
        let empty = format!("$__empty_{}", self.for_else_counter);
        self.for_else_counter = self.for_else_counter.saturating_sub(1);
        return fixed(
            origin,
            &format!(
                "<?php endforeach; $__env->popLoop(); $loop = $__env->getLastLoop(); if ({empty}): ?>"
            ),
        );
    }

    pub(crate) fn uuid(&mut self) -> String {
        self.once_counter = self.once_counter.saturating_add(1);
        let mut seed = self.path.map_or_else(
            || return self.template.to_vec(),
            |path| return path.as_bytes().to_vec(),
        );
        seed.extend_from_slice(format!(":once:{}", self.once_counter).as_bytes());
        let hex = xxh128(&seed);
        let part =
            |range: std::ops::Range<usize>| return hex.get(range).unwrap_or_default().to_owned();
        return format!(
            "{}-{}-4{}-8{}-{}",
            part(0..8),
            part(8..12),
            part(13..16),
            part(17..20),
            part(20..32)
        );
    }

    fn loops(
        &mut self,
        name: &str,
        expression: Option<&Text>,
        origin: u32,
    ) -> Result<Option<Text>, CompileError> {
        let compiled = match name {
            "forelse" => {
                self.for_else_counter = self.for_else_counter.saturating_add(1);
                let empty = format!("$__empty_{}", self.for_else_counter);
                let value = expression.cloned().unwrap_or_default();
                let Some(captures) = FORELSE.find(value.bytes(), 0)? else {
                    return Err(CompileError::Malformed {
                        directive: "forelse".to_owned(),
                        location: self.location(origin),
                    });
                };
                Build::at(origin)
                    .lit(&format!("<?php {empty} = true; $__currentLoopData = "))
                    .add(&captures.or_empty(&value, 1).trim())
                    .lit("; $__env->addLoop($__currentLoopData); foreach($__currentLoopData as ")
                    .add(&captures.or_empty(&value, 2).trim())
                    .lit(&format!("): $__env->incrementLoopIndices(); $loop = $__env->getLastLoop(); {empty} = false; ?>"))
                    .done()
            }
            "empty" => self.compile_empty(expression, origin),
            "for" => opened(origin, "<?php for", expression, ": ?>"),
            "foreach" => {
                let value = expression.cloned().unwrap_or_default();
                let Some(captures) = FOREACH.find(value.bytes(), 0)? else {
                    return Err(CompileError::Malformed {
                        directive: "foreach".to_owned(),
                        location: self.location(origin),
                    });
                };
                Build::at(origin)
                    .lit("<?php $__currentLoopData = ")
                    .add(&captures.or_empty(&value, 1).trim())
                    .lit("; $__env->addLoop($__currentLoopData); foreach($__currentLoopData as ")
                    .add(&captures.or_empty(&value, 2).trim())
                    .lit("): $__env->incrementLoopIndices(); $loop = $__env->getLastLoop(); ?>")
                    .done()
            }
            "break" => loop_exit(origin, "break", expression)?,
            "continue" => loop_exit(origin, "continue", expression)?,
            "endfor" => fixed(origin, "<?php endfor; ?>"),
            "endforeach" => fixed(
                origin,
                "<?php endforeach; $__env->popLoop(); $loop = $__env->getLastLoop(); ?>",
            ),
            "while" => opened(origin, "<?php while", expression, ": ?>"),
            "endwhile" => fixed(origin, "<?php endwhile; ?>"),
            _ => return Ok(None),
        };
        return Ok(Some(compiled));
    }

    fn layouts(&mut self, name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
        let compiled = match name {
            "extends" | "extendsfirst" => {
                let value = stripped(expression);
                let (inclusion, method, names) = if name == "extends" {
                    (
                        Inclusion::Extends,
                        "make",
                        arguments(&value)
                            .first()
                            .and_then(string_literal)
                            .into_iter()
                            .collect(),
                    )
                } else {
                    (
                        Inclusion::ExtendsFirst,
                        "first",
                        arguments(&value).first().map_or_default(literals),
                    )
                };
                self.record_inclusion(inclusion, names, &value, origin);
                let echo = Build::at(origin)
                    .lit(&format!("<?php echo $__env->{method}("))
                    .add(&value)
                    .lit(DEFINED_VARS)
                    .lit(")->render(); ?>")
                    .done();
                self.push_footer(echo);
                Text::default()
            }
            "section" => {
                let value = expression.map_or_default(Text::string);
                self.last_section = Some(super::strings::trim_chars(&value, "()'\" ").to_owned());
                opened(origin, "<?php $__env->startSection", expression, "; ?>")
            }
            "parent" => {
                let section = self
                    .last_section
                    .clone()
                    .unwrap_or_default()
                    .replace('\\', "\\\\")
                    .replace('\'', "\\'");
                fixed(
                    origin,
                    &format!(
                        "<?php echo \\Illuminate\\View\\Factory::parentPlaceholder('{section}'); ?>"
                    ),
                )
            }
            "yield" => opened(
                origin,
                "<?php echo $__env->yieldContent",
                expression,
                "; ?>",
            ),
            "show" => fixed(origin, "<?php echo $__env->yieldSection(); ?>"),
            "append" => fixed(origin, "<?php $__env->appendSection(); ?>"),
            "overwrite" => fixed(origin, "<?php $__env->stopSection(true); ?>"),
            "stop" | "endsection" => fixed(origin, "<?php $__env->stopSection(); ?>"),
            "fragment" => {
                let value = expression.map_or_default(Text::string);
                self.last_fragment = Some(super::strings::trim_chars(&value, "()'\" ").to_owned());
                opened(origin, "<?php $__env->startFragment", expression, "; ?>")
            }
            "endfragment" => fixed(origin, "<?php echo $__env->stopFragment(); ?>"),
            _ => return None,
        };
        return Some(compiled);
    }

    fn includes(&mut self, name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
        let value = stripped(expression);
        let parts = arguments(&value);
        let literal = |index: usize| {
            return parts
                .get(index)
                .and_then(string_literal)
                .into_iter()
                .collect::<Vec<_>>();
        };
        let (inclusion, names, compiled) = match name {
            "each" => {
                let mut names = literal(0);
                names.extend(
                    literal(3)
                        .into_iter()
                        .filter(|empty| return !empty.starts_with("raw|")),
                );
                (
                    Inclusion::Each,
                    names,
                    opened(origin, "<?php echo $__env->renderEach", expression, "; ?>"),
                )
            }
            "include" => (
                Inclusion::Include,
                literal(0),
                Build::at(origin)
                    .lit("<?php echo $__env->make(")
                    .add(&value)
                    .lit(DEFINED_VARS)
                    .lit(")->render(); ?>")
                    .done(),
            ),
            "includeif" => (
                Inclusion::IncludeIf,
                literal(0),
                Build::at(origin)
                    .lit("<?php if ($__env->exists(")
                    .add(&value)
                    .lit(")) echo $__env->make(")
                    .add(&value)
                    .lit(DEFINED_VARS)
                    .lit(")->render(); ?>")
                    .done(),
            ),
            "includewhen" | "includeunless" => {
                let (inclusion, method) = if name == "includewhen" {
                    (Inclusion::IncludeWhen, "renderWhen")
                } else {
                    (Inclusion::IncludeUnless, "renderUnless")
                };
                (
                    inclusion,
                    literal(1),
                    Build::at(origin)
                        .lit(&format!("<?php echo $__env->{method}("))
                        .add(&value)
                        .lit(DEFINED_VARS)
                        .lit("); ?>")
                        .done(),
                )
            }
            "includefirst" => (
                Inclusion::IncludeFirst,
                parts.first().map_or_default(literals),
                Build::at(origin)
                    .lit("<?php echo $__env->first(")
                    .add(&value)
                    .lit(DEFINED_VARS)
                    .lit(")->render(); ?>")
                    .done(),
            ),
            "includeisolated" => (
                Inclusion::IncludeIsolated,
                literal(0),
                Build::at(origin)
                    .lit("<?php echo $__env->make(")
                    .add(&value)
                    .lit(")->render(); ?>")
                    .done(),
            ),
            _ => return None,
        };
        self.record_inclusion(inclusion, names, &value, origin);
        return Some(compiled);
    }

    fn components(&mut self, name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
        let compiled = match name {
            "component" => self.compile_component(expression, origin),
            "endcomponent" | "endcomponentfirst" => {
                fixed(origin, "<?php echo $__env->renderComponent(); ?>")
            }
            "endcomponentclass" => {
                let hash = self.component_hashes.pop().unwrap_or_default();
                fixed(origin, &end_component_class(&hash))
            }
            "slot" => opened(origin, "<?php $__env->slot", expression, "; ?>"),
            "endslot" => fixed(origin, "<?php $__env->endSlot(); ?>"),
            "componentfirst" => {
                let value = stripped(expression);
                let names = arguments(&value).first().map_or_default(literals);
                self.record_inclusion(Inclusion::ComponentFirst, names, &value, origin);
                opened(
                    origin,
                    "<?php $__env->startComponentFirst",
                    expression,
                    "; ?>",
                )
            }
            "props" => Build::at(origin)
                .lit(PROPS[0])
                .maybe(expression)
                .lit(PROPS[1])
                .maybe(expression)
                .lit(PROPS[2])
                .done(),
            "aware" => Build::at(origin)
                .lit(AWARE[0])
                .maybe(expression)
                .lit(AWARE[1])
                .done(),
            _ => return None,
        };
        return Some(compiled);
    }

    fn compile_component(&mut self, expression: Option<&Text>, origin: u32) -> Text {
        let value = expression.cloned().unwrap_or_default();
        let (component, alias, data) = if value.contains(b",") {
            let mut parts = value
                .trim_with(b"()")
                .explode(b",", Some(3))
                .into_iter()
                .map(|part| return part.trim());
            (
                parts.next().unwrap_or_default(),
                parts.next().unwrap_or_default(),
                parts.next().unwrap_or_default(),
            )
        } else {
            (value.trim_with(b"()"), Text::default(), Text::default())
        };
        let component = component.trim_with(b"'\"");
        let anonymous = component.is(Components::anonymous_class().as_bytes());
        let key = if anonymous {
            format!(
                "{}:{}",
                component.string(),
                alias.trim_with(b"'\"").string()
            )
        } else {
            component.string()
        };
        let hash = xxh128(key.as_bytes());
        self.component_hashes.push(hash.clone());
        if component.contains(b"::class") || component.contains(b"\\") {
            return class_component_opening(&component, &alias, &data, &hash, origin);
        }
        if !self.generated.contains(&origin) {
            let names = arguments(&value.strip_parentheses())
                .first()
                .and_then(string_literal)
                .into_iter()
                .collect();
            self.record_inclusion(
                Inclusion::Component,
                names,
                &value.strip_parentheses(),
                origin,
            );
        }
        return opened(origin, "<?php $__env->startComponent", expression, "; ?>");
    }

    fn stacks(&mut self, name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
        let compiled = match name {
            "pushif" | "elsepushif" => {
                let (condition, stack) = split_push(expression);
                let prefix = if name == "pushif" {
                    "<?php if("
                } else {
                    "<?php $__env->stopPush(); elseif("
                };
                Build::at(origin)
                    .lit(prefix)
                    .add(&condition)
                    .lit("): $__env->startPush(")
                    .maybe(stack.as_ref())
                    .lit("); ?>")
                    .done()
            }
            "elsepush" => opened(
                origin,
                "<?php $__env->stopPush(); else: $__env->startPush",
                expression,
                "; ?>",
            ),
            "endpushif" | "endpushonce" => fixed(origin, "<?php $__env->stopPush(); endif; ?>"),
            "stack" => opened(
                origin,
                "<?php echo $__env->yieldPushContent",
                expression,
                "; ?>",
            ),
            "push" => opened(origin, "<?php $__env->startPush", expression, "; ?>"),
            "pushonce" | "prependonce" => {
                let parts = stripped(expression).explode(b",", Some(2));
                let stack = parts.first().cloned().unwrap_or_default();
                let id = parts
                    .get(1)
                    .map(Text::trim)
                    .filter(Text::truthy)
                    .unwrap_or_else(|| {
                        return Text::literal(&format!("'{}'", self.uuid()), origin);
                    });
                let method = if name == "pushonce" {
                    "startPush"
                } else {
                    "startPrepend"
                };
                Build::at(origin)
                    .lit("<?php if (! $__env->hasRenderedOnce(")
                    .add(&id)
                    .lit(")): $__env->markAsRenderedOnce(")
                    .add(&id)
                    .lit(&format!(");\n$__env->{method}("))
                    .add(&stack)
                    .lit("); ?>")
                    .done()
            }
            "endpush" => fixed(origin, "<?php $__env->stopPush(); ?>"),
            "prepend" => opened(origin, "<?php $__env->startPrepend", expression, "; ?>"),
            "endprepend" => fixed(origin, "<?php $__env->stopPrepend(); ?>"),
            "endprependonce" => fixed(origin, "<?php $__env->stopPrepend(); endif; ?>"),
            _ => return None,
        };
        return Some(compiled);
    }

    fn helpers(&mut self, name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
        let vite = "Illuminate\\Foundation\\Vite";
        let compiled = match name {
            "class" => Build::at(origin)
                .lit("class=\"<?php echo \\Illuminate\\Support\\Arr::toCssClasses")
                .add(&or_literal(expression, "([])", origin))
                .lit("; ?>\"")
                .done(),
            "style" => Build::at(origin)
                .lit("style=\"<?php echo \\Illuminate\\Support\\Arr::toCssStyles")
                .add(&or_literal(expression, "([])", origin))
                .lit(" ?>\"")
                .done(),
            "csrf" => fixed(origin, "<?php echo csrf_field(); ?>"),
            "dd" => opened(origin, "<?php dd", expression, "; ?>"),
            "dump" => opened(origin, "<?php dump", expression, "; ?>"),
            "method" => opened(origin, "<?php echo method_field", expression, "; ?>"),
            "vite" => Build::at(origin)
                .lit(&format!("<?php echo app('{vite}')"))
                .add(&or_literal(expression, "()", origin))
                .lit("; ?>")
                .done(),
            "vitereactrefresh" => fixed(
                origin,
                &format!("<?php echo app('{vite}')->reactRefresh(); ?>"),
            ),
            "fonts" => Build::at(origin)
                .lit(&format!("<?php echo app('{vite}')->fonts"))
                .add(&or_literal(expression, "()", origin))
                .lit("; ?>")
                .done(),
            "inject" => self.compile_inject(expression, origin),
            "json" => {
                let parts = stripped(expression).explode(b",", None);
                let options = parts
                    .get(1)
                    .map_or_else(|| return Text::literal("15", origin), Text::trim);
                let depth = parts
                    .get(2)
                    .map_or_else(|| return Text::literal("512", origin), Text::trim);
                Build::at(origin)
                    .lit("<?php echo json_encode(")
                    .add(&parts.first().cloned().unwrap_or_default())
                    .lit(", ")
                    .add(&options)
                    .lit(", ")
                    .add(&depth)
                    .lit(") ?>")
                    .done()
            }
            "js" => Build::at(origin)
                .lit("<?php echo \\Illuminate\\Support\\Js::from(")
                .add(&expression?.strip_parentheses())
                .lit(")->toHtml() ?>")
                .done(),
            "php" => expression
                .filter(|expression| return expression.truthy())
                .map_or_else(
                    || return fixed(origin, "@php"),
                    |expression| return opened(origin, "<?php ", Some(expression), "; ?>"),
                ),
            "unset" => opened(origin, "<?php unset", expression, "; ?>"),
            "use" => compile_use(expression, origin),
            _ => return None,
        };
        return Some(compiled);
    }

    fn compile_inject(&mut self, expression: Option<&Text>, origin: u32) -> Text {
        let value = expression.cloned().unwrap_or_default().remove_bytes(b"()");
        let segments = value.explode(b",", None);
        let variable = segments
            .first()
            .cloned()
            .unwrap_or_default()
            .trim_with(b" '\"");
        let service = segments.get(1).map_or_default(Text::trim);
        let class = class_constant(&service).or_else(|| return string_literal(&service));
        let location = self.location(origin);
        self.references.injections.push(Injection {
            variable: variable.string(),
            service: service.string(),
            class,
            location,
        });
        return Build::at(origin)
            .lit("<?php $")
            .add(&variable)
            .lit(" = app(")
            .add(&service)
            .lit("); ?>")
            .done();
    }

    fn internals(
        &mut self,
        name: &str,
        expression: Option<&Text>,
        origin: u32,
    ) -> Result<Option<Text>, CompileError> {
        let compiled = match (name, expression) {
            (
                "comments" | "echos" | "rawechos" | "regularechos" | "escapedechos" | "extensions"
                | "statements",
                None,
            ) => Text::default(),
            ("string", None) => self.compile_string(Text::default())?,
            ("componenttags" | "js", None) | ("classcomponentopening" | "statement", _) => {
                return Err(CompileError::Unsupported {
                    directive: name.to_owned(),
                    location: self.location(origin),
                });
            }
            ("comments", Some(value)) => compile_comments(value)?,
            ("echos", Some(value)) => compile_echos(value, self.echo())?,
            ("rawechos", Some(value)) => raw_echos(value, self.echo())?,
            ("escapedechos", Some(value)) => escaped_echos(value, self.echo())?,
            ("regularechos", Some(value)) => regular_echos(value, self.echo())?,
            ("extensions", Some(value)) => value.clone(),
            ("statements", Some(value)) => {
                statements(value, |statement| return self.compile_statement(statement))?
            }
            ("string", Some(value)) => self.compile_string(value.clone())?,
            ("componenttags", Some(value)) => super::components::compile(self, value)?,
            _ => return Ok(None),
        };
        return Ok(Some(compiled));
    }
}

pub(crate) fn class_component_opening(
    component: &Text,
    alias: &Text,
    data: &Text,
    hash: &str,
    origin: u32,
) -> Text {
    let data = if data.truthy() {
        data.clone()
    } else {
        Text::literal("[]", origin)
    };
    return Build::at(origin)
        .lit(&format!("<?php if (isset($component)) {{ $__componentOriginal{hash} = $component; }} ?>\n"))
        .lit(&format!("<?php if (isset($attributes)) {{ $__attributesOriginal{hash} = $attributes; }} ?>\n"))
        .lit("<?php $component = ")
        .add(component)
        .lit("::resolve(")
        .add(&data)
        .lit(" + (isset($attributes) && $attributes instanceof Illuminate\\View\\ComponentAttributeBag ? $attributes->all() : [])); ?>\n")
        .lit("<?php $component->withName(")
        .add(alias)
        .lit("); ?>\n")
        .lit("<?php if ($component->shouldRender()): ?>\n")
        .lit("<?php $__env->startComponent($component->resolveView(), $component->data()); ?>")
        .done();
}

fn end_component_class(hash: &str) -> String {
    return [
        "<?php echo $__env->renderComponent(); ?>".to_owned(),
        "<?php endif; ?>".to_owned(),
        format!("<?php if (isset($__attributesOriginal{hash})): ?>"),
        format!("<?php $attributes = $__attributesOriginal{hash}; ?>"),
        format!("<?php unset($__attributesOriginal{hash}); ?>"),
        "<?php endif; ?>".to_owned(),
        format!("<?php if (isset($__componentOriginal{hash})): ?>"),
        format!("<?php $component = $__componentOriginal{hash}; ?>"),
        format!("<?php unset($__componentOriginal{hash}); ?>"),
        "<?php endif; ?>".to_owned(),
    ]
    .join("\n");
}

fn scoped(name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
    let compiled = match name {
        "context" | "session" | "error" => {
            let value = stripped(expression);
            let opening = match name {
                "context" => "<?php $__contextArgs = [",
                "session" => "<?php $__sessionArgs = [",
                _ => "<?php $__errorArgs = [",
            };
            let closing = match name {
                "context" => {
                    "];\nif (context()->has($__contextArgs[0])) :\nif (isset($value)) { $__contextPrevious[] = $value; }\n$value = context()->get($__contextArgs[0]); ?>"
                }
                "session" => {
                    "];\nif (session()->has($__sessionArgs[0])) :\nif (isset($value)) { $__sessionPrevious[] = $value; }\n$value = session()->get($__sessionArgs[0]); ?>"
                }
                _ => {
                    "];\n$__bag = $errors->getBag($__errorArgs[1] ?? 'default');\nif ($__bag->has($__errorArgs[0])) :\nif (isset($message)) { $__messageOriginal = $message; }\n$message = $__bag->first($__errorArgs[0]); ?>"
                }
            };
            Build::at(origin)
                .lit(opening)
                .add(&value)
                .lit(closing)
                .done()
        }
        "endcontext" => fixed(
            origin,
            "<?php unset($value);\nif (isset($__contextPrevious) && !empty($__contextPrevious)) { $value = array_pop($__contextPrevious); }\nif (isset($__contextPrevious) && empty($__contextPrevious)) { unset($__contextPrevious); }\nendif;\nunset($__contextArgs); ?>",
        ),
        "endsession" => fixed(
            origin,
            "<?php unset($value);\nif (isset($__sessionPrevious) && !empty($__sessionPrevious)) { $value = array_pop($__sessionPrevious); }\nif (isset($__sessionPrevious) && empty($__sessionPrevious)) { unset($__sessionPrevious); }\nendif;\nunset($__sessionArgs); ?>",
        ),
        "enderror" => fixed(
            origin,
            "<?php unset($message);\nif (isset($__messageOriginal)) { $message = $__messageOriginal; }\nendif;\nunset($__errorArgs, $__bag); ?>",
        ),
        _ => return None,
    };
    return Some(compiled);
}

fn translations(name: &str, expression: Option<&Text>, origin: u32) -> Option<Text> {
    let compiled = match name {
        "lang" => match expression {
            None => fixed(origin, "<?php $__env->startTranslation(); ?>"),
            Some(value) if value.bytes().get(1) == Some(&b'[') => opened(
                origin,
                "<?php $__env->startTranslation",
                Some(value),
                "; ?>",
            ),
            Some(value) => opened(
                origin,
                "<?php echo app('translator')->get",
                Some(value),
                "; ?>",
            ),
        },
        "endlang" => fixed(origin, "<?php echo $__env->renderTranslation(); ?>"),
        "choice" => opened(
            origin,
            "<?php echo app('translator')->choice",
            expression,
            "; ?>",
        ),
        _ => return None,
    };
    return Some(compiled);
}

fn compile_use(expression: Option<&Text>, origin: u32) -> Text {
    let value = expression
        .cloned()
        .unwrap_or_default()
        .remove_bytes(b"()")
        .trim_with(b" '\"");
    let (path, alias) = if value.contains(b"{") {
        (value, None)
    } else {
        let segments = value.explode(b",", None);
        (
            segments
                .first()
                .cloned()
                .unwrap_or_default()
                .trim_with(b" '\""),
            segments.get(1).map(|alias| return alias.trim_with(b" '\"")),
        )
    };
    let (modifier, path) = if path.starts_with(b"function ") || path.starts_with(b"const ") {
        let modifier = if path.starts_with(b"function ") {
            "function "
        } else {
            "const "
        };
        let mut pieces = path.explode(b" ", Some(2)).into_iter();
        let first = pieces.next().unwrap_or_default();
        (modifier, pieces.next().unwrap_or(first))
    } else {
        ("", path)
    };
    let path = path.ltrim_with(b"\\");
    let build = Build::at(origin)
        .lit("<?php use ")
        .lit(modifier)
        .lit("\\")
        .add(&path);
    let build = match alias {
        Some(alias) => build.lit(" as ").add(&alias),
        None => build,
    };
    return build.lit("; ?>").done();
}
