use std::collections::{BTreeMap, BTreeSet};
use std::fmt;
use std::os::unix::ffi::OsStrExt as _;
use std::path::{Component, Path, PathBuf};

use opcov_core::cfg::Line;
use opcov_core::report::{PathBase, SourcePath};

use crate::failure::Failure;

mod diff;
mod lines;
mod list;
mod revert;

pub(crate) use diff::{Content, FilePatch, Hunk, HunkLine, LineKind, Patch, parse_diff};
pub(crate) use lines::hunks;
pub(crate) use list::parse_list;
pub(crate) use revert::original;

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct LineRange {
    first: Line,
    last: Line,
}

impl LineRange {
    pub(crate) fn new(first: Line, last: Line) -> Option<Self> {
        return (first <= last).then_some(Self { first, last });
    }

    pub(crate) const fn single(line: Line) -> Self {
        return Self {
            first: line,
            last: line,
        };
    }

    pub(crate) const fn first(self) -> Line {
        return self.first;
    }

    pub(crate) const fn last(self) -> Line {
        return self.last;
    }

    pub(crate) fn lines(self) -> impl Iterator<Item = Line> {
        return (self.first.get()..=self.last.get()).filter_map(Line::new);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Change {
    Lines(LineRange),
    Deletion { before: Line, attribute_only: bool },
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum FileChange {
    Whole,
    Parts(BTreeSet<Change>),
}

impl FileChange {
    fn absorb(&mut self, other: Self) {
        match (self, other) {
            (Self::Whole, _) => {}
            (this @ Self::Parts(_), Self::Whole) => *this = Self::Whole,
            (Self::Parts(mine), Self::Parts(theirs)) => mine.extend(theirs),
        }
    }
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct ChangeSet(BTreeMap<PathBuf, FileChange>);

impl ChangeSet {
    pub(crate) fn add(&mut self, path: PathBuf, change: FileChange) {
        match self.0.get_mut(&path) {
            Some(existing) => existing.absorb(change),
            None => {
                self.0.insert(path, change);
            }
        }
    }

    pub(crate) fn merge(&mut self, other: Self) {
        for (path, change) in other.0 {
            self.add(path, change);
        }
    }

    pub(crate) fn of_patch(diff: &Patch) -> Self {
        let mut set = Self::default();
        for file in diff.files() {
            let (Some(path), Content::Text(hunks)) = (&file.new, &file.content) else {
                continue;
            };
            let changes: BTreeSet<Change> = hunks.iter().flat_map(hunk_changes).collect();
            if !changes.is_empty() {
                set.add(path.clone(), FileChange::Parts(changes));
            }
        }
        return set;
    }

    pub(crate) fn of_base_patch(diff: &Patch) -> Self {
        let mut set = Self::default();
        for file in diff.files() {
            let (Some(path), Content::Text(hunks)) = (&file.old, &file.content) else {
                continue;
            };
            let change = base_change(hunks);
            if change != FileChange::Parts(BTreeSet::new()) {
                set.add(path.clone(), change);
            }
        }
        return set;
    }

    pub(crate) fn files(&self) -> impl Iterator<Item = (&Path, &FileChange)> {
        return self
            .0
            .iter()
            .map(|(path, change)| return (path.as_path(), change));
    }
}

#[derive(Debug, Clone, Copy)]
enum Block {
    Unchanged,
    Removed { before: Line },
    Added,
}

fn bracket_depth(depth: usize, text: &[u8]) -> usize {
    return text.iter().fold(depth, |depth, byte| {
        return match *byte {
            b'[' | b'(' | b'{' => depth.saturating_add(1),
            b']' | b')' | b'}' => depth.saturating_sub(1),
            _ => depth,
        };
    });
}

fn attribute_only<'l>(lines: impl IntoIterator<Item = &'l HunkLine>) -> bool {
    let mut depth = 0_usize;
    let mut seen = false;
    for line in lines {
        let text = line.text.trim_ascii();
        if depth == 0 && !text.starts_with(b"#[") {
            return false;
        }
        seen = true;
        depth = bracket_depth(depth, text);
    }
    return seen && depth == 0;
}

fn close_block(block: Block, removed: &mut Vec<&HunkLine>, changes: &mut Vec<Change>) {
    if let Block::Removed { before } = block {
        changes.push(Change::Deletion {
            before,
            attribute_only: attribute_only(removed.iter().copied()),
        });
    }
    removed.clear();
}

fn hunk_changes(hunk: &Hunk) -> Vec<Change> {
    let mut changes = Vec::new();
    let mut next = hunk.new_first;
    let mut block = Block::Unchanged;
    let mut removed: Vec<&HunkLine> = Vec::new();
    for line in &hunk.lines {
        match line.kind {
            LineKind::Added => {
                changes.push(Change::Lines(LineRange::single(next)));
                block = Block::Added;
                removed.clear();
                next = Line::new(next.get().saturating_add(1)).unwrap_or(next);
            }
            LineKind::Removed => {
                removed.push(line);
                if matches!(block, Block::Unchanged) {
                    block = Block::Removed { before: next };
                }
            }
            LineKind::Context => {
                close_block(block, &mut removed, &mut changes);
                block = Block::Unchanged;
                next = Line::new(next.get().saturating_add(1)).unwrap_or(next);
            }
        }
    }
    close_block(block, &mut removed, &mut changes);
    return changes;
}

fn flush_added(added: &mut Vec<&HunkLine>, old: Line, changes: &mut BTreeSet<Change>) {
    if added.is_empty() {
        return;
    }
    changes.insert(Change::Deletion {
        before: old,
        attribute_only: attribute_only(added.iter().copied()),
    });
    added.clear();
}

pub(crate) fn base_change(hunks: &[Hunk]) -> FileChange {
    let mut changes = BTreeSet::new();
    for hunk in hunks {
        let mut old = hunk.old_first;
        let mut replacing = false;
        let mut added: Vec<&HunkLine> = Vec::new();
        for line in &hunk.lines {
            match line.kind {
                LineKind::Removed => {
                    flush_added(&mut added, old, &mut changes);
                    changes.insert(Change::Lines(LineRange::single(old)));
                    replacing = true;
                    old = Line::new(old.get().saturating_add(1)).unwrap_or(old);
                }
                LineKind::Added => {
                    if !replacing {
                        added.push(line);
                    }
                }
                LineKind::Context => {
                    flush_added(&mut added, old, &mut changes);
                    replacing = false;
                    old = Line::new(old.get().saturating_add(1)).unwrap_or(old);
                }
            }
        }
        flush_added(&mut added, old, &mut changes);
    }
    return FileChange::Parts(changes);
}

pub(crate) fn rebuild_base(
    old: &dyn fmt::Display,
    current: &[u8],
    hunks: &[Hunk],
) -> Result<Vec<u8>, Failure> {
    return original(current, hunks).map_err(|error| {
        return Failure::failed(format!(
            "cannot rebuild the base version of {old} from the diff: {error}"
        ));
    });
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct ChangeError {
    pub(crate) source: String,
    pub(crate) line: usize,
    pub(crate) message: String,
}

impl fmt::Display for ChangeError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(
            formatter,
            "{} line {}: {}",
            self.source, self.line, self.message
        );
    }
}

pub(crate) fn normalize(path: &Path) -> PathBuf {
    let mut normal = PathBuf::new();
    for component in path.components() {
        match component {
            Component::CurDir => {}
            Component::ParentDir => {
                normal.pop();
            }
            other @ (Component::Prefix(_) | Component::RootDir | Component::Normal(_)) => {
                normal.push(other);
            }
        }
    }
    return normal;
}

pub(crate) fn resolve(paths: &PathBase, base: &Path, changed: &Path) -> Option<SourcePath> {
    let absolute = normalize(&base.join(changed));
    let relative = match paths {
        PathBase::Absolute => absolute.as_path(),
        PathBase::Relative(root) => absolute.strip_prefix(root.to_path_buf()).ok()?,
    };
    return SourcePath::from_bytes(relative.as_os_str().as_bytes()).ok();
}

#[cfg(test)]
mod tests {
    use std::collections::BTreeSet;

    use opcov_core::cfg::Line;

    use super::{Change, FileChange, base_change, hunk_changes};
    use crate::changes::diff::{Hunk, HunkLine, LineKind};

    fn line(kind: LineKind, text: &str) -> HunkLine {
        return HunkLine {
            kind,
            text: text.as_bytes().to_vec(),
            terminated: true,
        };
    }

    fn hunk(old_first: u32, new_first: u32, lines: Vec<HunkLine>) -> Hunk {
        return Hunk {
            old_first: Line::new(old_first).unwrap(),
            new_first: Line::new(new_first).unwrap(),
            lines,
        };
    }

    fn deletion(before: u32, attribute_only: bool) -> Change {
        return Change::Deletion {
            before: Line::new(before).unwrap(),
            attribute_only,
        };
    }

    #[test]
    fn a_removed_attribute_line_is_attribute_only() {
        let removed = hunk(8, 8, vec![line(LineKind::Removed, "    #[Response]")]);
        assert_eq!(
            hunk_changes(&removed),
            [deletion(8, true)],
            "a removed attribute line is attribute-only"
        );
    }

    #[test]
    fn a_removed_multi_line_attribute_is_attribute_only() {
        let removed = hunk(
            8,
            8,
            vec![
                line(LineKind::Removed, "    #[Route("),
                line(LineKind::Removed, "        path: '/a',"),
                line(LineKind::Removed, "    )]"),
            ],
        );
        assert_eq!(
            hunk_changes(&removed),
            [deletion(8, true)],
            "a removed multi-line attribute is attribute-only"
        );
    }

    #[test]
    fn a_removed_run_with_a_code_line_is_not_attribute_only() {
        let removed = hunk(
            8,
            8,
            vec![line(LineKind::Removed, "    private function m(): void")],
        );
        assert_eq!(
            hunk_changes(&removed),
            [deletion(8, false)],
            "removed code is not attribute-only"
        );
        let mixed = hunk(
            8,
            8,
            vec![
                line(LineKind::Removed, "    #[Response]"),
                line(LineKind::Removed, "    private int $count = 0;"),
            ],
        );
        assert_eq!(
            hunk_changes(&mixed),
            [deletion(8, false)],
            "an attribute followed by removed code is not attribute-only"
        );
    }

    #[test]
    fn a_removed_continuation_line_alone_is_not_attribute_only() {
        let removed = hunk(8, 8, vec![line(LineKind::Removed, "        path: '/a',")]);
        assert_eq!(
            hunk_changes(&removed),
            [deletion(8, false)],
            "a continuation line seen alone is not attribute-only"
        );
    }

    #[test]
    fn the_base_of_an_added_attribute_run_is_attribute_only() {
        let hunks = [hunk(8, 8, vec![line(LineKind::Added, "    #[Response]")])];
        assert_eq!(
            base_change(&hunks),
            FileChange::Parts(BTreeSet::from([deletion(8, true)])),
            "the added attribute lines are attribute-only"
        );
        let code = [hunk(
            8,
            8,
            vec![line(LineKind::Added, "    private function m(): void")],
        )];
        assert_eq!(
            base_change(&code),
            FileChange::Parts(BTreeSet::from([deletion(8, false)])),
            "added code is not attribute-only"
        );
    }
}
