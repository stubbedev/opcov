use std::borrow::Cow;

use mago_allocator::LocalArena;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::flags::MetadataFlags;
use mago_codex::metadata::ttype::TypeMetadata;
use mago_codex::scanner::scan_program;
use mago_codex::ttype::TType;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::union::TUnion;
use mago_database::file::{File, FileId, FileType};
use mago_names::resolver::NameResolver;
use mago_syntax::parser::parse_file;
use mago_word::Word;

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
    for atomic in stripped.types.to_mut() {
        strip(metadata, atomic);
    }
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
    if let TAtomic::Object(TObject::Named(named)) = atomic
        && let Some(parameters) = named.get_type_parameters_mut()
    {
        for parameter in parameters {
            for inner in parameter.types.to_mut() {
                strip(metadata, inner);
            }
        }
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

pub(crate) fn distrust_overridden(metadata: &mut CodebaseMetadata) {
    let asserting: Vec<(Word, Word)> = metadata
        .patch_function_likes
        .iter()
        .filter(|(_, patch)| {
            return !(patch.assertions.is_empty()
                && patch.if_true_assertions.is_empty()
                && patch.if_false_assertions.is_empty());
        })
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
    for key in asserting
        .into_iter()
        .filter(|(class, _)| return overridden.contains(class))
    {
        if let Some(function) = metadata.function_likes.get_mut(&key) {
            function.assertions.clear();
            function.if_true_assertions.clear();
            function.if_false_assertions.clear();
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
