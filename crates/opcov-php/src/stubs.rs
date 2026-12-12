use std::borrow::Cow;
use std::collections::{BTreeMap, HashMap, HashSet};

use mago_allocator::LocalArena;
use mago_analyzer::plugin::context::{InvocationInfo, ProviderContext};
use mago_analyzer::plugin::provider::assertion::{InvocationAssertions, MethodAssertionProvider};
use mago_analyzer::plugin::provider::{MethodTarget, Provider, ProviderMeta};
use mago_analyzer::settings::Settings;
use mago_codex::assertion::Assertion;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::flags::MetadataFlags;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::scanner::scan_program;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::callable::TCallable;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::expander::StaticClassType;
use mago_codex::ttype::union::TUnion;
use mago_database::file::{File, FileId, FileType};
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;
use mago_word::{Word, ascii_lowercase_word};

use crate::consumers::Untyped;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Role {
    Declaration,
    Patch,
}

struct Stub {
    name: &'static str,
    contents: &'static [u8],
    role: Role,
}

const STUBS: [Stub; 6] = [
    Stub {
        name: "<opcov stub laravel/NonEmptyCollection.php>",
        contents: include_bytes!("../stubs/laravel/NonEmptyCollection.php"),
        role: Role::Declaration,
    },
    Stub {
        name: "<opcov stub laravel/NonEmptyLazyCollection.php>",
        contents: include_bytes!("../stubs/laravel/NonEmptyLazyCollection.php"),
        role: Role::Declaration,
    },
    Stub {
        name: "<opcov stub laravel/patches/Collection.php>",
        contents: include_bytes!("../stubs/laravel/patches/Collection.php"),
        role: Role::Patch,
    },
    Stub {
        name: "<opcov stub laravel/patches/LazyCollection.php>",
        contents: include_bytes!("../stubs/laravel/patches/LazyCollection.php"),
        role: Role::Patch,
    },
    Stub {
        name: "<opcov stub laravel/patches/BuildsQueries.php>",
        contents: include_bytes!("../stubs/laravel/patches/BuildsQueries.php"),
        role: Role::Patch,
    },
    Stub {
        name: "<opcov stub stdlib/patches/array.php>",
        contents: include_bytes!("../stubs/stdlib/patches/array.php"),
        role: Role::Patch,
    },
];

const fn file_type(role: Role) -> FileType {
    return match role {
        Role::Declaration => FileType::Vendored,
        Role::Patch => FileType::Patch,
    };
}

fn scanned(stub: &Stub, settings: &Settings) -> CodebaseMetadata {
    let file = File::new(
        Cow::Borrowed(stub.name.as_bytes()),
        file_type(stub.role),
        None,
        Cow::Borrowed(stub.contents),
    );
    let arena = LocalArena::new();
    let program = parse_file(&arena, &file);
    let names = NameResolver::new(&arena).resolve(program);
    let mut metadata = scan_program(&arena, &file, program, &names, settings.version);
    if stub.role == Role::Patch {
        metadata.convert_partial_to_patch();
    }
    return metadata;
}

pub(crate) fn declare(metadata: &mut CodebaseMetadata, settings: &Settings) {
    for stub in &STUBS {
        metadata.extend(scanned(stub, settings));
    }
}

fn declared_by_stub(file: FileId) -> bool {
    return STUBS.iter().any(|stub| {
        return stub.role == Role::Declaration && FileId::new(stub.name.as_bytes()) == file;
    });
}

pub(crate) fn is_promise(metadata: &CodebaseMetadata, object: &TNamedObject) -> bool {
    return metadata
        .get_class_like(object.name.as_bytes())
        .is_some_and(|class| return declared_by_stub(class.span.file_id));
}

pub(crate) fn promised_methods(metadata: &CodebaseMetadata) -> HashSet<Word> {
    return metadata
        .class_likes
        .values()
        .filter(|class| return declared_by_stub(class.span.file_id))
        .flat_map(|class| return class.methods.iter().copied())
        .collect();
}

pub(crate) fn promises_items(metadata: &CodebaseMetadata, object: &TNamedObject) -> bool {
    return promises(metadata, object).next().is_some();
}

pub(crate) fn promises<'a>(
    metadata: &CodebaseMetadata,
    object: &'a TNamedObject,
) -> impl Iterator<Item = &'a TNamedObject> {
    return std::iter::once(object)
        .chain(
            object
                .get_intersection_types()
                .into_iter()
                .flatten()
                .filter_map(|atomic| {
                    return match atomic {
                        TAtomic::Object(TObject::Named(named)) => Some(named),
                        _ => None,
                    };
                }),
        )
        .filter(|candidate| return is_promise(metadata, candidate));
}

pub(crate) fn without_promises(metadata: &CodebaseMetadata, union: &TUnion) -> TUnion {
    let mut stripped = union.clone();
    strip_union(metadata, &mut stripped);
    return stripped;
}

fn strip(metadata: &CodebaseMetadata, atomic: &mut TAtomic) {
    if let Some(intersected) = atomic.get_intersection_types_mut() {
        intersected.retain(|member| {
            return !matches!(member, TAtomic::Object(TObject::Named(named)) if is_promise(metadata, named));
        });
        for member in intersected.iter_mut() {
            strip(metadata, member);
        }
    }
    if let TAtomic::Object(TObject::Named(named)) = atomic {
        if named
            .intersection_types
            .as_ref()
            .is_some_and(|intersected| return intersected.is_empty())
        {
            named.intersection_types = None;
        }
        if let Some(parameters) = named.get_type_parameters_mut() {
            for parameter in parameters {
                strip_union(metadata, parameter);
            }
        }
    }
    if let TAtomic::Callable(TCallable::Signature(signature)) = atomic {
        for parameter in signature.get_parameters_mut() {
            if let Some(typed) = parameter.get_type_signature_mut() {
                strip_union(metadata, typed);
            }
        }
        if let Some(returned) = signature.get_return_type_mut() {
            strip_union(metadata, returned);
        }
    }
}

fn strip_union(metadata: &CodebaseMetadata, union: &mut TUnion) {
    for inner in union.types.to_mut() {
        strip(metadata, inner);
    }
}

pub(crate) fn apply(metadata: &mut CodebaseMetadata) -> Vec<Untyped> {
    let patched_classes = &metadata.patch_class_likes;
    let host_classes: Vec<Word> = metadata
        .class_likes
        .iter_mut()
        .filter_map(|(name, class)| {
            return (patched_classes.contains_key(name) && host(&mut class.flags)).then_some(*name);
        })
        .collect();
    let patched_functions = &metadata.patch_function_likes;
    let host_functions: Vec<(Word, Word)> = metadata
        .function_likes
        .iter_mut()
        .filter_map(|(key, function)| {
            return (patched_functions.contains_key(key) && host(&mut function.flags))
                .then_some(*key);
        })
        .collect();
    metadata.apply_patches_pass();
    carry_this_out(metadata);
    for name in &host_classes {
        if let Some(class) = metadata.class_likes.get_mut(name) {
            class.flags.insert(MetadataFlags::USER_DEFINED);
        }
    }
    for key in &host_functions {
        if let Some(function) = metadata.function_likes.get_mut(key) {
            function.flags.insert(MetadataFlags::USER_DEFINED);
        }
    }
    return rejected(metadata);
}

static GUARDS: ProviderMeta = ProviderMeta::new(
    "opcov-guards",
    "Narrowing of a receiver an opcov stub asserts on",
    "A call to a method an opcov patch gives an assertion on $this, such as Collection::isEmpty() narrowing to NonEmptyCollection, narrows the receiver only when its class can be extended, since mago makes a final class intersected with an interface it does not implement never",
);
static ANY_METHOD: [MethodTarget; 1] = [MethodTarget::any_class(b"*")];

#[derive(Debug, Default)]
pub(crate) struct Guards {
    asserted: HashMap<(Word, Word), InvocationAssertions>,
}

impl Provider for Guards {
    fn meta() -> &'static ProviderMeta {
        return &GUARDS;
    }
}

fn extendable(codebase: &CodebaseMetadata, called_on: Word, class_type: &StaticClassType) -> bool {
    let named = match class_type {
        StaticClassType::Object(TObject::Named(object)) => Some(object.name),
        StaticClassType::Exact(name) | StaticClassType::Name(name) => Some(*name),
        StaticClassType::None | StaticClassType::Object(_) | StaticClassType::Generic(_) => None,
    };
    return codebase.is_inheritable(called_on.as_bytes())
        && named.is_none_or(|name| return codebase.is_inheritable(name.as_bytes()));
}

impl MethodAssertionProvider for Guards {
    fn targets() -> &'static [MethodTarget] {
        return &ANY_METHOD;
    }

    fn get_assertions(
        &self,
        context: &ProviderContext<'_, '_, '_>,
        _class_name: &[u8],
        _method_name: &[u8],
        invocation: &InvocationInfo<'_, '_, '_>,
    ) -> Option<InvocationAssertions> {
        let codebase = context.codebase();
        let target = invocation.inner().target.get_method_context()?;
        let declaring = codebase.get_declaring_method_identifier(&target.declaring_method_id?);
        let asserted = self.asserted.get(&(
            ascii_lowercase_word(declaring.get_class_name().as_bytes()),
            ascii_lowercase_word(declaring.get_method_name().as_bytes()),
        ))?;
        return extendable(
            codebase,
            target.class_like_metadata.name,
            &target.class_type,
        )
        .then(|| return asserted.clone());
    }
}

fn take_receiver(
    assertions: &mut BTreeMap<Word, Vec<Assertion>>,
) -> BTreeMap<Word, Vec<Assertion>> {
    let receiver = Word::new(InvocationAssertions::RECEIVER);
    return assertions
        .remove(&receiver)
        .map_or_else(BTreeMap::new, |taken| {
            return BTreeMap::from([(receiver, taken)]);
        });
}

const fn asserts(function: &FunctionLikeMetadata) -> bool {
    return !(function.assertions.is_empty()
        && function.if_true_assertions.is_empty()
        && function.if_false_assertions.is_empty());
}

pub(crate) fn guards(metadata: &mut CodebaseMetadata) -> Guards {
    let asserting: Vec<(Word, Word)> = metadata
        .patch_function_likes
        .iter()
        .filter(|(_, patch)| return asserts(patch))
        .map(|(key, _)| return *key)
        .collect();
    let overridden: Vec<Word> = asserting
        .iter()
        .filter(|(class, method)| {
            return metadata.class_likes.values().any(|candidate| {
                return candidate.name != *class
                    && metadata.is_instance_of(candidate.name.as_bytes(), class.as_bytes())
                    && metadata
                        .get_declaring_method_class(candidate.name.as_bytes(), method.as_bytes())
                        .is_some_and(|declaring| {
                            return !declaring.as_bytes().eq_ignore_ascii_case(class.as_bytes());
                        });
            });
        })
        .map(|(class, _)| return *class)
        .collect();
    let mut guards = Guards::default();
    for key in asserting {
        let Some(function) = metadata.function_likes.get_mut(&key) else {
            continue;
        };
        if overridden.contains(&key.0) {
            function.assertions.clear();
            function.if_true_assertions.clear();
            function.if_false_assertions.clear();
            continue;
        }
        let taken = InvocationAssertions {
            type_assertions: take_receiver(&mut function.assertions),
            if_true: take_receiver(&mut function.if_true_assertions),
            if_false: take_receiver(&mut function.if_false_assertions),
        };
        if !taken.is_empty() {
            guards.asserted.insert(key, taken);
        }
    }
    return guards;
}

type Stripped = ((Word, Word), Vec<Option<TUnion>>, Option<TUnion>);

pub(crate) fn distrust_shadowed(
    metadata: &mut CodebaseMetadata,
    shadowed: impl Fn(&CodebaseMetadata, &[u8]) -> bool,
) {
    let mut stripped: Vec<Stripped> = Vec::new();
    #[expect(
        clippy::iter_over_hash_type,
        reason = "each patched method is stripped on its own, so no order changes the result"
    )]
    for key in metadata.patch_function_likes.keys() {
        let Some(function) = metadata.function_likes.get(key) else {
            continue;
        };
        if !shadowed(metadata, function.original_name.as_bytes()) {
            continue;
        }
        let parameters = function
            .parameters
            .iter()
            .map(|parameter| {
                return parameter
                    .type_metadata
                    .as_ref()
                    .map(|declared| return without_promises(metadata, &declared.type_union));
            })
            .collect();
        let returned = function
            .return_type_metadata
            .as_ref()
            .map(|declared| return without_promises(metadata, &declared.type_union));
        stripped.push((*key, parameters, returned));
    }
    for (key, parameters, returned) in stripped {
        let Some(function) = metadata.function_likes.get_mut(&key) else {
            continue;
        };
        for (parameter, kept) in function.parameters.iter_mut().zip(parameters) {
            if let (Some(declared), Some(kept)) = (parameter.type_metadata.as_mut(), kept) {
                declared.type_union = kept;
            }
        }
        if let (Some(declared), Some(kept)) = (function.return_type_metadata.as_mut(), returned) {
            declared.type_union = kept;
        }
    }
}

fn carry_this_out(metadata: &mut CodebaseMetadata) {
    let outs: Vec<((Word, Word), TypeMetadata)> = metadata
        .patch_function_likes
        .iter()
        .filter(|(_, patch)| return patch.issues.is_empty())
        .filter_map(|(key, patch)| {
            return patch
                .method_metadata
                .as_ref()?
                .this_out_type
                .clone()
                .map(|out| return (*key, out));
        })
        .collect();
    for (key, out) in outs {
        if let Some(method) = metadata
            .function_likes
            .get_mut(&key)
            .and_then(|function| return function.method_metadata.as_mut())
        {
            method.this_out_type = Some(out);
        }
    }
}

const fn host(flags: &mut MetadataFlags) -> bool {
    if !flags.is_user_defined() {
        return false;
    }
    flags.remove(MetadataFlags::USER_DEFINED);
    return true;
}

fn rejected(metadata: &CodebaseMetadata) -> Vec<Untyped> {
    let stub_name = |file: FileId| {
        return STUBS
            .iter()
            .find(|stub| return FileId::new(stub.name.as_bytes()) == file)
            .map_or_else(String::new, |stub| return stub.name.to_owned());
    };
    let classes = metadata
        .patch_class_likes
        .values()
        .filter(|patch| return metadata.class_likes.contains_key(&patch.name))
        .flat_map(|patch| {
            return patch
                .issues
                .iter()
                .map(move |issue| return (patch.span.file_id, issue.message.to_string()));
        });
    let functions = metadata.patch_function_likes.values().flat_map(|patch| {
        return patch
            .issues
            .iter()
            .map(move |issue| return (patch.span.file_id, issue.message.to_string()));
    });
    let mut found: Vec<Untyped> = classes
        .chain(functions)
        .map(|(file, message)| {
            return Untyped {
                path: stub_name(file),
                error: format!("opcov's stub does not fit the installed library, so its types are left out: {message}"),
            };
        })
        .collect();
    found.sort_by(|left, right| {
        return (&left.path, &left.error).cmp(&(&right.path, &right.error));
    });
    found.dedup();
    return found;
}
