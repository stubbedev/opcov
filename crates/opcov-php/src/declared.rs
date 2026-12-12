use std::borrow::Cow;

use mago_allocator::LocalArena;
use mago_analyzer::settings::Settings;
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::scanner::scan_program;
use mago_database::file::File;
use mago_names::ResolvedNames;
use mago_names::resolver::NameResolver;
use mago_span::Span;
use mago_syntax::cst::{Program, TriviaKind};
use mago_syntax::parser::parse_file;

const TAG: u8 = b'@';
const NEWLINE: u8 = b'\n';
const BLANK: u8 = b' ';

fn shadowing_tags(program: &Program<'_>, metadata: &CodebaseMetadata) -> Vec<Span> {
    let docblocks: Vec<Span> = program
        .trivia
        .iter()
        .filter(|trivia| return trivia.kind == TriviaKind::DocBlockComment)
        .map(|trivia| return trivia.span)
        .collect();
    let mut tags: Vec<Span> = metadata
        .function_likes
        .values()
        .filter(|function| {
            return function.method_metadata.is_some() && !function.flags.is_magic_method();
        })
        .map(|function| return function.span)
        .filter(|span| {
            return docblocks.iter().any(|docblock| {
                return docblock.start.offset <= span.start.offset
                    && span.end.offset <= docblock.end.offset;
            });
        })
        .collect();
    tags.sort_by_key(|span| return span.start.offset);
    return tags;
}

fn blanked(contents: &[u8], tags: &[Span]) -> Vec<u8> {
    let mut blanked = contents.to_vec();
    for tag in tags {
        let (Ok(start), Ok(end)) = (
            usize::try_from(tag.start.offset),
            usize::try_from(tag.end.offset),
        ) else {
            continue;
        };
        let line = contents
            .get(..start)
            .and_then(|before| return before.iter().rposition(|&byte| return byte == NEWLINE))
            .map_or(0, |newline| return newline.saturating_add(1));
        let from = contents
            .get(line..start)
            .and_then(|before| return before.iter().rposition(|&byte| return byte == TAG))
            .map_or(start, |at| return line.saturating_add(at));
        if let Some(span) = blanked.get_mut(from..end) {
            for byte in span.iter_mut().filter(|byte| return **byte != NEWLINE) {
                *byte = BLANK;
            }
        }
    }
    return blanked;
}

pub(crate) fn scan_declared<'arena>(
    arena: &'arena LocalArena,
    file: &File,
    program: &'arena Program<'arena>,
    names: &ResolvedNames<'arena>,
    settings: &Settings,
) -> CodebaseMetadata {
    let metadata = scan_program(arena, file, program, names, settings.version);
    let tags = shadowing_tags(program, &metadata);
    if tags.is_empty() {
        return metadata;
    }
    let declared = File::new(
        file.name.clone(),
        file.file_type,
        file.path.clone(),
        Cow::Owned(blanked(file.contents.as_ref(), &tags)),
    );
    let rescanned = LocalArena::new();
    let program = parse_file(&rescanned, &declared);
    let names = NameResolver::new(&rescanned).resolve(program);
    return scan_program(&rescanned, &declared, program, &names, settings.version);
}
