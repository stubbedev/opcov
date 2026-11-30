use std::cell::Cell;
use std::ops::Range;

use super::text::Text;

const BUDGET: u64 = 20_000_000;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Exhausted;

type Outcome = Result<bool, Exhausted>;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct Set([u64; 4]);

impl Set {
    const fn empty() -> Self {
        return Self([0; 4]);
    }

    fn with(mut self, byte: u8) -> Self {
        let lane = usize::from(byte >> 6_u32);
        if let Some(word) = self.0.get_mut(lane) {
            *word |= 1_u64 << (byte & 63);
        }
        return self;
    }

    pub(crate) fn of(bytes: &[u8]) -> Self {
        return bytes
            .iter()
            .fold(Self::empty(), |set, byte| return set.with(*byte));
    }

    fn range(self, from: u8, to: u8) -> Self {
        return (from..=to).fold(self, |set, byte| return set.with(byte));
    }

    pub(crate) fn word() -> Self {
        return Self::empty()
            .range(b'a', b'z')
            .range(b'A', b'Z')
            .range(b'0', b'9')
            .with(b'_');
    }

    pub(crate) fn space() -> Self {
        return Self::of(b" \t\n\x0B\x0C\r");
    }

    pub(crate) fn digit() -> Self {
        return Self::empty().range(b'0', b'9');
    }

    pub(crate) fn alpha() -> Self {
        return Self::empty().range(b'a', b'z').range(b'A', b'Z');
    }

    pub(crate) fn union(self, other: Self) -> Self {
        let mut lanes = self.0;
        for (lane, extra) in lanes.iter_mut().zip(other.0) {
            *lane |= extra;
        }
        return Self(lanes);
    }

    pub(crate) fn negate(self) -> Self {
        let mut lanes = self.0;
        for lane in &mut lanes {
            *lane = !*lane;
        }
        return Self(lanes);
    }

    pub(crate) fn folded(self) -> Self {
        let mut set = self;
        for byte in b'a'..=b'z' {
            if self.has(byte) || self.has(byte.to_ascii_uppercase()) {
                set = set.with(byte).with(byte.to_ascii_uppercase());
            }
        }
        return set;
    }

    pub(crate) fn has(self, byte: u8) -> bool {
        let lane = usize::from(byte >> 6_u32);
        return self
            .0
            .get(lane)
            .is_some_and(|word| return word & (1_u64 << (byte & 63)) != 0);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Greed {
    Greedy,
    Lazy,
    Possessive,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Polarity {
    Positive,
    Negative,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Anchor {
    InputStart,
    LineStart,
    SubjectEnd,
    WordBoundary,
    NonWordBoundary,
}

#[derive(Debug, Clone)]
pub(crate) enum Node {
    Bytes(Vec<u8>),
    Folded(Vec<u8>),
    Class(Set),
    Seq(Vec<Self>),
    Alt(Vec<Self>),
    Repeat(Box<Repeat>),
    Group(usize, Box<Self>),
    Atomic(Box<Self>),
    Ahead(Polarity, Box<Self>),
    Behind(Polarity, Box<Self>, usize),
    Recurse(usize),
    Anchor(Anchor),
}

#[derive(Debug, Clone)]
pub(crate) struct Repeat {
    node: Node,
    min: usize,
    max: Option<usize>,
    greed: Greed,
}

pub(crate) fn lit(value: &str) -> Node {
    return Node::Bytes(value.as_bytes().to_vec());
}

pub(crate) fn ilit(value: &str) -> Node {
    return Node::Folded(value.to_ascii_lowercase().into_bytes());
}

pub(crate) const fn class(set: Set) -> Node {
    return Node::Class(set);
}

pub(crate) fn one_of(bytes: &str) -> Node {
    return Node::Class(Set::of(bytes.as_bytes()));
}

pub(crate) fn none_of(bytes: &str) -> Node {
    return Node::Class(Set::of(bytes.as_bytes()).negate());
}

pub(crate) fn space() -> Node {
    return Node::Class(Set::space());
}

pub(crate) fn word() -> Node {
    return Node::Class(Set::word());
}

pub(crate) fn any() -> Node {
    return Node::Class(Set::empty().negate());
}

pub(crate) fn dot() -> Node {
    return Node::Class(Set::of(b"\n").negate());
}

pub(crate) fn seq<const N: usize>(nodes: [Node; N]) -> Node {
    return Node::Seq(nodes.into());
}

pub(crate) fn alt<const N: usize>(nodes: [Node; N]) -> Node {
    return Node::Alt(nodes.into());
}

pub(crate) fn group(index: usize, node: Node) -> Node {
    return Node::Group(index, Box::new(node));
}

pub(crate) fn atomic(node: Node) -> Node {
    return Node::Atomic(Box::new(node));
}

pub(crate) fn not_ahead(node: Node) -> Node {
    return Node::Ahead(Polarity::Negative, Box::new(node));
}

pub(crate) fn behind(node: Node, width: usize) -> Node {
    return Node::Behind(Polarity::Positive, Box::new(node), width);
}

pub(crate) fn not_behind(node: Node, width: usize) -> Node {
    return Node::Behind(Polarity::Negative, Box::new(node), width);
}

pub(crate) const fn recurse(index: usize) -> Node {
    return Node::Recurse(index);
}

pub(crate) const fn anchor(anchor: Anchor) -> Node {
    return Node::Anchor(anchor);
}

pub(crate) fn repeat(node: Node, min: usize, max: Option<usize>, greed: Greed) -> Node {
    return Node::Repeat(Box::new(Repeat {
        node,
        min,
        max,
        greed,
    }));
}

pub(crate) fn star(node: Node) -> Node {
    return repeat(node, 0, None, Greed::Greedy);
}

pub(crate) fn plus(node: Node) -> Node {
    return repeat(node, 1, None, Greed::Greedy);
}

pub(crate) fn opt(node: Node) -> Node {
    return repeat(node, 0, Some(1), Greed::Greedy);
}

pub(crate) fn lazy_star(node: Node) -> Node {
    return repeat(node, 0, None, Greed::Lazy);
}

pub(crate) fn lazy_plus(node: Node) -> Node {
    return repeat(node, 1, None, Greed::Lazy);
}

pub(crate) fn possessive_plus(node: Node) -> Node {
    return repeat(node, 1, None, Greed::Possessive);
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Captures(Vec<Option<(usize, usize)>>);

impl Captures {
    pub(crate) fn range(&self, index: usize) -> Option<Range<usize>> {
        return self
            .0
            .get(index)
            .copied()
            .flatten()
            .map(|(start, end)| return start..end);
    }

    pub(crate) fn whole(&self) -> Range<usize> {
        return self.range(0).unwrap_or(0..0);
    }

    pub(crate) fn text(&self, text: &Text, index: usize) -> Option<Text> {
        return self.range(index).map(|range| return text.slice(range));
    }

    pub(crate) fn or_empty(&self, text: &Text, index: usize) -> Text {
        return self.text(text, index).unwrap_or_default();
    }

    pub(crate) fn matched(&self, index: usize) -> bool {
        return self
            .range(index)
            .is_some_and(|range| return !range.is_empty());
    }
}

#[derive(Debug, Clone)]
pub(crate) struct Pattern {
    root: Node,
    groups: Vec<Option<Node>>,
    first: Option<Set>,
}

impl Pattern {
    pub(crate) fn new(root: Node) -> Self {
        let mut groups = Vec::new();
        collect(&root, &mut groups);
        let first = first(&root).and_then(|(set, nullable)| return (!nullable).then_some(set));
        return Self {
            root,
            groups,
            first,
        };
    }

    pub(crate) fn at(&self, haystack: &[u8], start: usize) -> Result<Option<Captures>, Exhausted> {
        let engine = Matcher {
            haystack,
            groups: &self.groups,
            budget: Cell::new(BUDGET),
        };
        let mut found = None;
        let mut captures = Captures(vec![None; self.groups.len().max(1)]);
        let matched = engine.run(&self.root, start, &mut captures, &mut |end, captures| {
            let mut complete = captures.clone();
            if let Some(slot) = complete.0.get_mut(0) {
                *slot = Some((start, end));
            }
            found = Some(complete);
            return Ok(true);
        })?;
        return Ok(if matched { found } else { None });
    }

    pub(crate) fn find(&self, haystack: &[u8], from: usize) -> Result<Option<Captures>, Exhausted> {
        let mut start = from;
        while start <= haystack.len() {
            let candidate = self.first.map_or(Some(start), |set| {
                return haystack
                    .get(start..)
                    .and_then(|rest| return rest.iter().position(|byte| return set.has(*byte)))
                    .map(|offset| return start.saturating_add(offset));
            });
            let Some(candidate) = candidate else {
                return Ok(None);
            };
            if let Some(captures) = self.at(haystack, candidate)? {
                return Ok(Some(captures));
            }
            start = candidate.saturating_add(1);
        }
        return Ok(None);
    }

    pub(crate) fn is_match(&self, haystack: &[u8]) -> Result<bool, Exhausted> {
        return Ok(self.find(haystack, 0)?.is_some());
    }

    pub(crate) fn all(&self, haystack: &[u8]) -> Result<Vec<Captures>, Exhausted> {
        let mut found = Vec::new();
        let mut start = 0;
        while let Some(captures) = self.find(haystack, start)? {
            let whole = captures.whole();
            start = if whole.is_empty() {
                whole.end.saturating_add(1)
            } else {
                whole.end
            };
            found.push(captures);
        }
        return Ok(found);
    }

    pub(crate) fn replace<E: From<Exhausted>>(
        &self,
        text: &Text,
        mut replacement: impl FnMut(&Captures) -> Result<Text, E>,
    ) -> Result<Text, E> {
        let mut replaced = Text::default();
        let mut copied = 0;
        for captures in self.all(text.bytes())? {
            let whole = captures.whole();
            replaced.push(&text.slice(copied..whole.start));
            replaced.push(&replacement(&captures)?);
            copied = whole.end;
        }
        replaced.push(&text.from(copied));
        return Ok(replaced);
    }
}

fn collect(node: &Node, groups: &mut Vec<Option<Node>>) {
    match node {
        Node::Group(index, inner) => {
            if groups.len() <= *index {
                groups.resize(index.saturating_add(1), None);
            }
            if let Some(slot) = groups.get_mut(*index) {
                *slot = Some(inner.as_ref().clone());
            }
            collect(inner, groups);
        }
        Node::Seq(nodes) | Node::Alt(nodes) => {
            for inner in nodes {
                collect(inner, groups);
            }
        }
        Node::Repeat(repeat) => collect(&repeat.node, groups),
        Node::Atomic(inner) | Node::Ahead(_, inner) | Node::Behind(_, inner, _) => {
            collect(inner, groups);
        }
        Node::Bytes(_) | Node::Folded(_) | Node::Class(_) | Node::Recurse(_) | Node::Anchor(_) => {}
    }
}

fn first(node: &Node) -> Option<(Set, bool)> {
    return match node {
        Node::Bytes(bytes) => Some(bytes.first().map_or((Set::empty(), true), |byte| {
            return (Set::of(&[*byte]), false);
        })),
        Node::Folded(bytes) => Some(bytes.first().map_or((Set::empty(), true), |byte| {
            return (Set::of(&[*byte]).folded(), false);
        })),
        Node::Class(set) => Some((*set, false)),
        Node::Seq(nodes) => {
            let mut set = Set::empty();
            for inner in nodes {
                let (inner_set, nullable) = first(inner)?;
                set = set.union(inner_set);
                if !nullable {
                    return Some((set, false));
                }
            }
            Some((set, true))
        }
        Node::Alt(nodes) => {
            let mut set = Set::empty();
            let mut any_nullable = false;
            for inner in nodes {
                let (inner_set, nullable) = first(inner)?;
                set = set.union(inner_set);
                any_nullable |= nullable;
            }
            Some((set, any_nullable))
        }
        Node::Repeat(repeat) => {
            let (set, nullable) = first(&repeat.node)?;
            Some((set, nullable || repeat.min == 0))
        }
        Node::Group(_, inner) | Node::Atomic(inner) => first(inner),
        Node::Ahead(..) | Node::Behind(..) | Node::Anchor(_) => Some((Set::empty(), true)),
        Node::Recurse(_) => None,
    };
}

fn is_word(haystack: &[u8], at: Option<usize>) -> bool {
    return at
        .and_then(|at| return haystack.get(at))
        .is_some_and(|byte| return Set::word().has(*byte));
}

struct Matcher<'h> {
    haystack: &'h [u8],
    groups: &'h [Option<Node>],
    budget: Cell<u64>,
}

impl Matcher<'_> {
    fn tick(&self) -> Result<(), Exhausted> {
        let left = self.budget.get();
        if left == 0 {
            return Err(Exhausted);
        }
        self.budget.set(left.saturating_sub(1));
        return Ok(());
    }

    fn run(
        &self,
        node: &Node,
        at: usize,
        captures: &mut Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        self.tick()?;
        return match node {
            Node::Bytes(bytes) => {
                let end = at.saturating_add(bytes.len());
                if self.haystack.get(at..end) == Some(bytes.as_slice()) {
                    next(end, captures)
                } else {
                    Ok(false)
                }
            }
            Node::Folded(bytes) => {
                let end = at.saturating_add(bytes.len());
                if self
                    .haystack
                    .get(at..end)
                    .is_some_and(|slice| return slice.eq_ignore_ascii_case(bytes))
                {
                    next(end, captures)
                } else {
                    Ok(false)
                }
            }
            Node::Class(set) => {
                if self
                    .haystack
                    .get(at)
                    .is_some_and(|byte| return set.has(*byte))
                {
                    next(at.saturating_add(1), captures)
                } else {
                    Ok(false)
                }
            }
            Node::Seq(nodes) => self.sequence(nodes, at, captures, next),
            Node::Alt(nodes) => {
                for inner in nodes {
                    if self.run(inner, at, captures, next)? {
                        return Ok(true);
                    }
                }
                Ok(false)
            }
            Node::Repeat(repeat) => match (&repeat.node, repeat.greed) {
                (Node::Class(set), Greed::Greedy | Greed::Lazy) => {
                    self.repeat_class(*set, repeat, at, captures, next)
                }
                (_, Greed::Possessive) => self.possessive(repeat, at, captures, next),
                _ => self.repeat(repeat, 0, at, captures, next),
            },
            Node::Group(index, inner) => self.group(*index, inner, at, captures, next),
            Node::Atomic(inner) => self.atomic(inner, at, captures, next),
            Node::Ahead(polarity, inner) => self.ahead(*polarity, inner, at, captures, next),
            Node::Behind(polarity, inner, width) => {
                self.behind(*polarity, inner, *width, at, captures, next)
            }
            Node::Recurse(index) => {
                self.groups
                    .get(*index)
                    .and_then(Option::as_ref)
                    .map_or(Ok(false), |inner| {
                        return self.run(inner, at, captures, next);
                    })
            }
            Node::Anchor(kind) => {
                if self.anchored(*kind, at) {
                    next(at, captures)
                } else {
                    Ok(false)
                }
            }
        };
    }

    fn atomic(
        &self,
        inner: &Node,
        at: usize,
        captures: &Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        let mut found = None;
        let mut scratch = captures.clone();
        self.run(inner, at, &mut scratch, &mut |end, inner_captures| {
            found = Some((end, inner_captures.clone()));
            return Ok(true);
        })?;
        return match found {
            Some((end, mut inner_captures)) => next(end, &mut inner_captures),
            None => Ok(false),
        };
    }

    fn ahead(
        &self,
        polarity: Polarity,
        inner: &Node,
        at: usize,
        captures: &mut Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        let mut scratch = captures.clone();
        let matched = self.run(inner, at, &mut scratch, &mut |_, _| return Ok(true))?;
        if matched == (polarity == Polarity::Positive) {
            return next(at, captures);
        }
        return Ok(false);
    }

    fn behind(
        &self,
        polarity: Polarity,
        inner: &Node,
        width: usize,
        at: usize,
        captures: &mut Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        let matched = match at.checked_sub(width) {
            Some(start) => {
                let mut scratch = captures.clone();
                self.run(inner, start, &mut scratch, &mut |end, _| {
                    return Ok(end == at);
                })?
            }
            None => false,
        };
        if matched == (polarity == Polarity::Positive) {
            return next(at, captures);
        }
        return Ok(false);
    }

    fn anchored(&self, kind: Anchor, at: usize) -> bool {
        let len = self.haystack.len();
        return match kind {
            Anchor::InputStart => at == 0,
            Anchor::SubjectEnd => {
                at == len || (at.saturating_add(1) == len && self.haystack.get(at) == Some(&b'\n'))
            }
            Anchor::LineStart => at == 0 || self.haystack.get(at.saturating_sub(1)) == Some(&b'\n'),
            Anchor::WordBoundary | Anchor::NonWordBoundary => {
                let boundary =
                    is_word(self.haystack, at.checked_sub(1)) != is_word(self.haystack, Some(at));
                boundary == (kind == Anchor::WordBoundary)
            }
        };
    }

    fn sequence(
        &self,
        nodes: &[Node],
        at: usize,
        captures: &mut Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        return match nodes.split_first() {
            None => next(at, captures),
            Some((head, rest)) => self.run(head, at, captures, &mut |end, inner| {
                return self.sequence(rest, end, inner, next);
            }),
        };
    }

    fn group(
        &self,
        index: usize,
        inner: &Node,
        at: usize,
        captures: &mut Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        return self.run(inner, at, captures, &mut |end, inner_captures| {
            let previous = inner_captures.0.get(index).copied().flatten();
            if let Some(slot) = inner_captures.0.get_mut(index) {
                *slot = Some((at, end));
            }
            if next(end, inner_captures)? {
                return Ok(true);
            }
            if let Some(slot) = inner_captures.0.get_mut(index) {
                *slot = previous;
            }
            return Ok(false);
        });
    }

    fn repeat_class(
        &self,
        set: Set,
        repeat: &Repeat,
        at: usize,
        captures: &mut Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        let rest = self.haystack.get(at..).unwrap_or_default();
        let limit = repeat.max.unwrap_or(usize::MAX);
        let accepts =
            |count: usize| return rest.get(count).is_some_and(|byte| return set.has(*byte));
        if repeat.greed == Greed::Lazy {
            if (0..repeat.min).any(|count| return !accepts(count)) {
                return Ok(false);
            }
            let mut count = repeat.min;
            loop {
                self.tick()?;
                if next(at.saturating_add(count), captures)? {
                    return Ok(true);
                }
                if count >= limit || !accepts(count) {
                    return Ok(false);
                }
                count = count.saturating_add(1);
            }
        }
        let available = rest
            .iter()
            .take(limit)
            .take_while(|byte| return set.has(**byte))
            .count();
        if available < repeat.min {
            return Ok(false);
        }
        for count in (repeat.min..=available).rev() {
            self.tick()?;
            if next(at.saturating_add(count), captures)? {
                return Ok(true);
            }
        }
        return Ok(false);
    }

    fn possessive(
        &self,
        repeat: &Repeat,
        at: usize,
        captures: &Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        let mut position = at;
        let mut count = 0_usize;
        let mut current = captures.clone();
        while repeat.max.is_none_or(|max| return count < max) {
            let mut found = None;
            let mut scratch = current.clone();
            self.run(&repeat.node, position, &mut scratch, &mut |end, inner| {
                found = Some((end, inner.clone()));
                return Ok(true);
            })?;
            match found {
                Some((end, inner)) if end != position => {
                    position = end;
                    current = inner;
                    count = count.saturating_add(1);
                }
                _ => break,
            }
        }
        if count < repeat.min {
            return Ok(false);
        }
        return next(position, &mut current);
    }

    fn repeat(
        &self,
        repeat: &Repeat,
        count: usize,
        at: usize,
        captures: &mut Captures,
        next: &mut dyn FnMut(usize, &mut Captures) -> Outcome,
    ) -> Outcome {
        let more = repeat.max.is_none_or(|max| return count < max);
        let enough = count >= repeat.min;
        if repeat.greed == Greed::Lazy {
            if enough && next(at, captures)? {
                return Ok(true);
            }
            if !more {
                return Ok(false);
            }
            return self.run(&repeat.node, at, captures, &mut |end, inner| {
                if end == at && enough {
                    return Ok(false);
                }
                return self.repeat(repeat, count.saturating_add(1), end, inner, next);
            });
        }
        if more
            && self.run(&repeat.node, at, captures, &mut |end, inner| {
                if end == at && enough {
                    return Ok(false);
                }
                return self.repeat(repeat, count.saturating_add(1), end, inner, next);
            })?
        {
            return Ok(true);
        }
        if enough {
            return next(at, captures);
        }
        return Ok(false);
    }
}
