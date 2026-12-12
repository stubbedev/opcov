use std::borrow::Cow;
use std::collections::BTreeSet;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::class_like::ClassLikeMetadata;
use mago_codex::ttype::TType;
use mago_database::file::File;
use mago_syntax::cst::{DirectVariable, Program};
use mago_syntax::walker::Walker;

use super::data::ViewData;
use super::{BLADE_COMPONENT, LIVEWIRE_COMPONENT};
use crate::blade::{Compiled, ComponentTarget, Invocation, WireDirective, WireKind};
use crate::facts::Reference;
use crate::hierarchy::Hierarchy;
use crate::laravel::public_method;
use crate::types::{Classes, Dispatch};

pub(super) const PROLOGUE: &str = "<?php /** @var \\Illuminate\\View\\Factory $__env */ ?>";
const SEPARATOR: &str = "?>";
const THIS: &[u8] = b"$this";
const ATTRIBUTES: &str = "\\Illuminate\\View\\ComponentAttributeBag";
const COMPONENT_NAME: &str = "string";
const MAKE: &str = "make";
const DISPATCH: &str = "dispatch";
const DISPATCHERS: [&str; 3] = ["$dispatch", "$dispatchSelf", "$dispatchTo"];
const SETTERS: [&str; 2] = ["$set", "$toggle"];
const MOUNTING: [&str; 8] = [
    "boot",
    "mount",
    "booted",
    "rendering",
    "render",
    "rendered",
    "dehydrate",
    "exception",
];
const REQUESTING: [&str; 8] = [
    "boot",
    "hydrate",
    "booted",
    "rendering",
    "render",
    "rendered",
    "dehydrate",
    "exception",
];
const TRAIT_MOUNTING: [&str; 8] = [
    "boot",
    "initialize",
    "mount",
    "booted",
    "rendering",
    "rendered",
    "dehydrate",
    "exception",
];
const TRAIT_REQUESTING: [&str; 9] = [
    "boot",
    "initialize",
    "hydrate",
    "booted",
    "rendering",
    "rendered",
    "dehydrate",
    "exception",
    "call",
];
const UPDATING: [&str; 2] = ["updating", "updated"];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) struct ClassPortion {
    pub(super) length: usize,
    pub(super) template_offset: u32,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Segment {
    pub(super) start: usize,
    pub(super) compiled: Compiled,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Mounted {
    Class(String),
    Dynamic,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Mount {
    pub(super) line: u32,
    pub(super) mounted: Mounted,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Template {
    pub(super) class_portion: Option<ClassPortion>,
    pub(super) segments: Vec<Segment>,
    pub(super) names: Vec<String>,
    pub(super) owners: Vec<String>,
    pub(super) mounts: Vec<Mount>,
}

pub(crate) struct Prepared<'t> {
    pub(crate) file: File,
    template: &'t Template,
    inserted: usize,
    shift: usize,
    livewire: Vec<String>,
    blade: Vec<String>,
}

fn studly(name: &str) -> String {
    return crate::blade::studly(name);
}

fn known(class: &str) -> Classes {
    return Classes::Known(vec![class.to_owned()]);
}

fn method(member: &str, class: &str) -> Reference {
    return Reference::Method {
        member: member.to_owned(),
        receivers: known(class),
        query: known(class),
        through_this: false,
        names: Vec::new(),
        objects: Vec::new(),
        dispatch: Dispatch::Late,
    };
}

fn named(member: &str, class: &str, names: Vec<String>) -> Reference {
    return Reference::Method {
        member: member.to_owned(),
        receivers: known(class),
        query: known(class),
        through_this: false,
        names,
        objects: Vec::new(),
        dispatch: Dispatch::Late,
    };
}

fn property(member: &str, class: &str) -> Reference {
    return Reference::Property {
        member: member.to_owned(),
        receivers: known(class),
        dispatch: Dispatch::Late,
    };
}

pub(super) struct Public {
    pub(super) name: String,
    pub(super) type_id: Option<String>,
    pub(super) class: Option<String>,
    pub(super) union: Option<mago_codex::ttype::union::TUnion>,
    pub(super) declaring: String,
}

pub(super) fn public_properties(codebase: &CodebaseMetadata, class: &str) -> Vec<Public> {
    let Some(metadata) = codebase.get_class_like(class.as_bytes()) else {
        return Vec::new();
    };
    let mut found: Vec<Public> = metadata
        .declaring_property_ids
        .iter()
        .filter_map(|(name, declaring)| {
            let property = codebase.get_property(declaring.as_bytes(), name.as_bytes())?;
            if property.read_visibility != mago_codex::visibility::Visibility::Public
                || property.flags.is_static()
            {
                return None;
            }
            let union = property
                .type_metadata
                .as_ref()
                .or(property.type_declaration_metadata.as_ref())
                .map(|declared| return &declared.type_union);
            let type_id = union.and_then(docblock_type);
            let class = union.and_then(|union| {
                let [
                    mago_codex::ttype::atomic::TAtomic::Object(
                        mago_codex::ttype::atomic::object::TObject::Named(named),
                    ),
                ] = union.types.as_ref()
                else {
                    return None;
                };
                return Some(named.name.to_string());
            });
            return Some(Public {
                name: name.to_string().trim_start_matches('$').to_owned(),
                type_id,
                class,
                union: union.cloned(),
                declaring: declaring.to_string(),
            });
        })
        .collect();
    found.sort_by(|left, right| return left.name.cmp(&right.name));
    return found;
}

pub(super) fn docblock_type(union: &mago_codex::ttype::union::TUnion) -> Option<String> {
    let mut parts = Vec::with_capacity(union.types.len());
    for atomic in union.types.iter() {
        match atomic {
            mago_codex::ttype::atomic::TAtomic::Object(
                mago_codex::ttype::atomic::object::TObject::Named(_),
            ) => parts.push(format!("\\{}", atomic.get_id())),
            mago_codex::ttype::atomic::TAtomic::Null => parts.push("null".to_owned()),
            _ => return None,
        }
    }
    return (!parts.is_empty()).then(|| return parts.join("|"));
}

fn is_class_name(class: &str) -> bool {
    return class.bytes().all(|byte| {
        return byte.is_ascii_alphanumeric() || byte == b'_' || byte == b'\\' || byte >= 0x80;
    });
}

fn traits(codebase: &CodebaseMetadata, class: &ClassLikeMetadata, found: &mut BTreeSet<String>) {
    let mut used_traits: Vec<String> = class.used_traits.iter().map(ToString::to_string).collect();
    used_traits.sort();
    for used in used_traits {
        let Some(metadata) = codebase.get_class_like(used.as_bytes()) else {
            continue;
        };
        if found.insert(metadata.original_name.to_string()) {
            traits(codebase, metadata, found);
        }
    }
}

fn trait_basenames(codebase: &CodebaseMetadata, class: &str) -> Vec<String> {
    let Some(metadata) = codebase.get_class_like(class.as_bytes()) else {
        return Vec::new();
    };
    let mut found = BTreeSet::new();
    traits(codebase, metadata, &mut found);
    let mut parents: Vec<String> = metadata
        .all_parent_classes
        .iter()
        .map(ToString::to_string)
        .collect();
    parents.sort();
    for parent in parents {
        if let Some(parent) = codebase.get_class_like(parent.as_bytes()) {
            traits(codebase, parent, &mut found);
        }
    }
    return found
        .iter()
        .map(|used| return crate::syntax::short_name(used).to_owned())
        .collect();
}

fn declares_method(codebase: &CodebaseMetadata, class: &str, member: &str) -> bool {
    return codebase
        .get_declaring_method_class(class.as_bytes(), member.as_bytes())
        .is_some();
}

fn declares_property(codebase: &CodebaseMetadata, class: &str, member: &str) -> bool {
    return codebase
        .get_declaring_property_class(class.as_bytes(), format!("${member}").as_bytes())
        .is_some();
}

fn quoted_arguments(value: &str, callee: &str) -> Vec<String> {
    let mut found = Vec::new();
    let mut rest = value;
    while let Some(at) = rest.find(callee) {
        rest = rest
            .get(at.saturating_add(callee.len())..)
            .unwrap_or_default();
        let after = rest.trim_start();
        let Some(inside) = after.strip_prefix('(') else {
            continue;
        };
        let inside = inside.trim_start();
        let Some(quote) = inside
            .chars()
            .next()
            .filter(|quote| return *quote == '\'' || *quote == '"')
        else {
            continue;
        };
        let body = inside.get(1..).unwrap_or_default();
        if let Some(end) = body.find(quote) {
            found.push(body.get(..end).unwrap_or_default().to_owned());
        }
    }
    return found;
}

fn lifecycle(
    codebase: &CodebaseMetadata,
    class: &str,
    hooks: &[&str],
    trait_hooks: &[&str],
    per_property: &[&str],
) -> Vec<Reference> {
    let mut found: Vec<Reference> = hooks
        .iter()
        .map(|hook| return method(hook, class))
        .collect();
    for basename in trait_basenames(codebase, class) {
        found.extend(
            trait_hooks
                .iter()
                .map(|hook| return method(&format!("{hook}{basename}"), class)),
        );
    }
    for public in public_properties(codebase, class) {
        found.extend(
            per_property
                .iter()
                .map(|hook| return method(&format!("{hook}{}", studly(&public.name)), class)),
        );
    }
    return found;
}

fn updates(codebase: &CodebaseMetadata, class: &str, path: &[String]) -> Vec<Reference> {
    let Some(first) = path.first() else {
        return Vec::new();
    };
    let mut found: Vec<Reference> = UPDATING
        .iter()
        .map(|hook| return method(hook, class))
        .collect();
    for basename in trait_basenames(codebase, class) {
        found.extend(
            UPDATING
                .iter()
                .map(|hook| return method(&format!("{hook}{basename}"), class)),
        );
    }
    found.extend(
        UPDATING
            .iter()
            .map(|hook| return method(&format!("{hook}{}", studly(first)), class)),
    );
    if path.len() > 1 {
        let nested = studly(&path.join("_"));
        found.extend(
            UPDATING
                .iter()
                .map(|hook| return method(&format!("{hook}{nested}"), class)),
        );
    }
    if declares_property(codebase, class, first) {
        found.push(property(first, class));
        if let (Some(second), Some(owner)) = (
            path.get(1),
            public_properties(codebase, class)
                .into_iter()
                .find(|public| return public.name == *first)
                .and_then(|public| return public.class),
        ) && declares_property(codebase, &owner, second)
        {
            found.push(property(second, &owner));
        }
    }
    return found;
}

fn wired(codebase: &CodebaseMetadata, class: &str, directive: &WireDirective) -> Vec<Reference> {
    let mut found = Vec::new();
    let requests = matches!(directive.kind, WireKind::Action | WireKind::Model);
    if requests {
        found.extend(lifecycle(
            codebase,
            class,
            &REQUESTING,
            &TRAIT_REQUESTING,
            &["hydrate", "dehydrate"],
        ));
    }
    if directive.kind == WireKind::Model {
        for reference in &directive.references {
            found.extend(updates(codebase, class, &reference.path));
        }
        return found;
    }
    let value = directive.value.as_deref().unwrap_or_default();
    for reference in &directive.references {
        let Some(first) = reference.path.first() else {
            continue;
        };
        if DISPATCHERS.contains(&first.as_str()) {
            let names = quoted_arguments(value, first);
            if !names.is_empty() {
                found.push(named(DISPATCH, class, names));
            }
            continue;
        }
        if SETTERS.contains(&first.as_str()) {
            for set in quoted_arguments(value, first) {
                let path: Vec<String> = set.split('.').map(str::to_owned).collect();
                found.extend(updates(codebase, class, &path));
            }
            continue;
        }
        if declares_method(codebase, class, first)
            && (reference.invocation == Invocation::Call || directive.kind == WireKind::Action)
        {
            found.push(method(first, class));
        } else if declares_property(codebase, class, first) {
            found.push(property(first, class));
        } else if declares_method(codebase, class, first) {
            found.push(method(first, class));
        }
    }
    return found;
}

struct Variables(Vec<(Vec<u8>, u32)>);

struct Collector;

impl<'ast, 'arena> Walker<'ast, 'arena, Variables> for Collector {
    fn walk_in_direct_variable(
        &self,
        variable: &'ast DirectVariable<'arena>,
        found: &mut Variables,
    ) {
        if variable.name != THIS {
            found
                .0
                .push((variable.name.to_vec(), variable.span.start.offset));
        }
    }
}

impl Template {
    fn prologue(
        &self,
        codebase: &CodebaseMetadata,
        data: &ViewData,
        livewire: &[String],
        blade: &[String],
    ) -> String {
        let mut declared: Vec<String> = Vec::new();
        let typed = |declared: &mut Vec<String>, class: &str| {
            for public in public_properties(codebase, class) {
                if let Some(type_id) = public.type_id {
                    declared.push(format!("/** @var {type_id} ${} */ ", public.name));
                }
            }
        };
        match (livewire, blade) {
            ([class], []) => {
                if is_class_name(class) {
                    declared.push(format!("/** @var \\{class} $this */ "));
                }
                typed(&mut declared, class);
            }
            ([], [class]) => {
                typed(&mut declared, class);
                declared.push(format!("/** @var {ATTRIBUTES} $attributes */ "));
                declared.push(format!("/** @var {COMPONENT_NAME} $componentName */ "));
            }
            ([], []) => {
                for (variable, types) in data.variables(&self.names) {
                    let union: Vec<&str> = types.iter().map(String::as_str).collect();
                    declared.push(format!("/** @var {} ${variable} */ ", union.join("|")));
                }
            }
            _ => {}
        }
        if declared.is_empty() {
            return String::new();
        }
        let prologue = declared.concat();
        return format!("<?php {prologue}{SEPARATOR}");
    }

    pub(crate) fn primary_name(&self) -> Option<&str> {
        return self
            .names
            .iter()
            .find(|name| return !name.contains("::"))
            .or_else(|| return self.names.first())
            .map(String::as_str);
    }

    pub(crate) fn class_lines(&self) -> Option<u32> {
        let portion = self.class_portion?;
        let segment = self.segments.first()?;
        let end = u32::try_from(portion.length).ok()?;
        return Some(
            segment
                .compiled
                .template_location(portion.template_offset.saturating_add(end))
                .line,
        );
    }

    pub(crate) fn lines(&self) -> u32 {
        return self
            .segments
            .first()
            .map_or(1, |segment| return segment.compiled.line_count());
    }

    pub(crate) fn prepare<'t>(
        &'t self,
        file: &File,
        codebase: &CodebaseMetadata,
        data: &ViewData,
    ) -> Prepared<'t> {
        let hierarchy = Hierarchy(codebase);
        let owned = |base: &str| {
            return self
                .owners
                .iter()
                .filter(|owner| return hierarchy.exists(owner) && hierarchy.is(owner, base))
                .cloned()
                .collect::<Vec<String>>();
        };
        let livewire = owned(LIVEWIRE_COMPONENT);
        let blade = owned(BLADE_COMPONENT);
        let prologue = self.prologue(codebase, data, &livewire, &blade);
        let shift = prologue.len();
        let stored: &[u8] = file.contents.as_ref();
        let inserted = self
            .class_portion
            .map_or(0, |portion| return portion.length)
            .min(stored.len());
        let (class, view) = stored.split_at(inserted);
        let mut contents = Vec::with_capacity(stored.len().saturating_add(shift));
        contents.extend_from_slice(class);
        contents.extend_from_slice(prologue.as_bytes());
        contents.extend_from_slice(view);
        return Prepared {
            file: File::ephemeral(Cow::Owned(file.name.to_vec()), Cow::Owned(contents)),
            template: self,
            inserted,
            shift,
            livewire,
            blade,
        };
    }
}

impl Prepared<'_> {
    pub(crate) fn line(&self, offset: u32) -> u32 {
        let Ok(at) = usize::try_from(offset) else {
            return 1;
        };
        if at < self.inserted {
            let (Some(portion), Some(segment)) =
                (self.template.class_portion, self.template.segments.first())
            else {
                return 1;
            };
            return segment
                .compiled
                .template_location(portion.template_offset.saturating_add(offset))
                .line;
        }
        let Some(within) = at.checked_sub(self.shift) else {
            return 1;
        };
        if within < self.inserted {
            return 1;
        }
        let index = self
            .template
            .segments
            .partition_point(|segment| return segment.start <= within);
        return index
            .checked_sub(1)
            .and_then(|index| return self.template.segments.get(index))
            .and_then(|segment| {
                return segment
                    .compiled
                    .locate(within.saturating_sub(segment.start));
            })
            .map_or(1, |location| return location.line);
    }

    pub(crate) fn this(&self) -> Option<&str> {
        return match self.livewire.as_slice() {
            [class] => Some(class),
            _ => None,
        };
    }

    pub(crate) fn implied(
        &self,
        program: &Program<'_>,
        codebase: &CodebaseMetadata,
    ) -> Vec<(u32, Reference)> {
        let mut found: Vec<(u32, Reference)> = Vec::new();
        for segment in &self.template.segments {
            let references = segment.compiled.references();
            for component in &references.components {
                if let ComponentTarget::View(name) = &component.target {
                    found.push((
                        component.location.line,
                        named(MAKE, super::FACTORY, vec![name.clone()]),
                    ));
                }
            }
            for directive in &references.wire {
                for class in &self.livewire {
                    found.extend(
                        wired(codebase, class, directive)
                            .into_iter()
                            .map(|reference| return (directive.location.line, reference)),
                    );
                }
            }
        }
        for mount in &self.template.mounts {
            let mounted = match &mount.mounted {
                Mounted::Class(class) => {
                    lifecycle(codebase, class, &MOUNTING, &TRAIT_MOUNTING, &["dehydrate"])
                }
                Mounted::Dynamic => vec![Reference::Any {
                    kind: crate::target::Kind::Method,
                    receivers: known(LIVEWIRE_COMPONENT),
                    dispatch: Dispatch::Late,
                }],
            };
            found.extend(
                mounted
                    .into_iter()
                    .map(|reference| return (mount.line, reference)),
            );
        }
        found.extend(self.variables(program, codebase));
        return found;
    }

    fn variables(
        &self,
        program: &Program<'_>,
        codebase: &CodebaseMetadata,
    ) -> Vec<(u32, Reference)> {
        if self.livewire.is_empty() && self.blade.is_empty() {
            return Vec::new();
        }
        let mut variables = Variables(Vec::new());
        Collector.walk_program(program, &mut variables);
        let hierarchy = Hierarchy(codebase);
        let properties = |classes: &[String]| {
            return classes
                .iter()
                .map(|class| {
                    let names: BTreeSet<String> = public_properties(codebase, class)
                        .into_iter()
                        .map(|public| return public.name)
                        .collect();
                    return (class.clone(), names);
                })
                .collect::<Vec<_>>();
        };
        let (blade, livewire) = (properties(&self.blade), properties(&self.livewire));
        let mut found = Vec::new();
        for (name, offset) in variables.0 {
            let name =
                String::from_utf8_lossy(name.strip_prefix(b"$").unwrap_or(&name)).into_owned();
            let line = self.line(offset);
            for (class, names) in &blade {
                let base = codebase
                    .get_declaring_method_class(class.as_bytes(), name.as_bytes())
                    .is_some_and(|declaring| {
                        return declaring
                            .as_bytes()
                            .eq_ignore_ascii_case(BLADE_COMPONENT.as_bytes());
                    });
                if !base && public_method(hierarchy, class, &name) {
                    found.push((line, method(&name, class)));
                } else if names.contains(&name) {
                    found.push((line, property(&name, class)));
                }
            }
            for (class, names) in &livewire {
                if names.contains(&name) {
                    found.push((line, property(&name, class)));
                }
            }
        }
        return found;
    }
}
