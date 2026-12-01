use std::collections::BTreeSet;

const SLASH: char = '/';
const OPEN: char = '{';
const CLOSE: char = '}';
const OPTIONAL: char = '?';
const FALLBACK: &str = "{fallbackPlaceholder}";

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Piece {
    Text(String),
    Hole,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Label {
    Char(char),
    NonSlash,
    Any,
}

impl Label {
    const fn meets(self, other: Self) -> bool {
        return match (self, other) {
            (Self::Char(left), Self::Char(right)) => left == right,
            (Self::Char(single), Self::NonSlash) | (Self::NonSlash, Self::Char(single)) => {
                single != SLASH
            }
            (Self::NonSlash | Self::Any, _) | (Self::Char(_), Self::Any) => true,
        };
    }
}

#[derive(Debug, Default)]
struct Automaton {
    edges: Vec<Vec<(Label, usize)>>,
    empty: Vec<Vec<usize>>,
}

impl Automaton {
    fn state(&mut self) -> usize {
        self.edges.push(Vec::new());
        self.empty.push(Vec::new());
        return self.edges.len().saturating_sub(1);
    }

    fn edge(&mut self, from: usize, label: Label, to: usize) {
        if let Some(edges) = self.edges.get_mut(from) {
            edges.push((label, to));
        }
    }

    fn skip(&mut self, from: usize, to: usize) {
        if let Some(empty) = self.empty.get_mut(from) {
            empty.push(to);
        }
    }

    fn literal(&mut self, from: usize, text: &str) -> usize {
        let mut current = from;
        for character in text.chars() {
            let next = self.state();
            self.edge(current, Label::Char(character), next);
            current = next;
        }
        return current;
    }

    fn parameter(&mut self, from: usize) -> usize {
        let inside = self.state();
        self.edge(from, Label::NonSlash, inside);
        self.edge(inside, Label::NonSlash, inside);
        return inside;
    }

    fn closure(&self, states: impl IntoIterator<Item = usize>) -> BTreeSet<usize> {
        let mut reached = BTreeSet::new();
        let mut pending: Vec<usize> = states.into_iter().collect();
        while let Some(state) = pending.pop() {
            if !reached.insert(state) {
                continue;
            }
            pending.extend(self.empty.get(state).into_iter().flatten().copied());
        }
        return reached;
    }
}

fn route_automaton(uri: &str) -> (Automaton, usize) {
    let mut automaton = Automaton::default();
    let start = automaton.state();
    if uri == FALLBACK {
        automaton.edge(start, Label::Any, start);
        return (automaton, start);
    }
    let mut current = start;
    let mut rest = uri;
    while let Some(open) = rest.find(OPEN) {
        let (before, after) = rest.split_at(open);
        let Some(close) = after.find(CLOSE) else {
            break;
        };
        let parameter = after.get(1..close).unwrap_or_default();
        rest = after.get(close.saturating_add(1)..).unwrap_or_default();
        if parameter.ends_with(OPTIONAL) {
            let required = before.strip_suffix(SLASH);
            current = automaton.literal(current, required.unwrap_or(before));
            let end = automaton.state();
            automaton.skip(current, end);
            let separated = if required.is_some() {
                automaton.literal(current, "/")
            } else {
                current
            };
            let inside = automaton.parameter(separated);
            automaton.skip(inside, end);
            current = end;
        } else {
            current = automaton.literal(current, before);
            current = automaton.parameter(current);
        }
    }
    current = automaton.literal(current, rest);
    return (automaton, current);
}

fn request_automaton(pieces: &[Piece]) -> (Automaton, usize) {
    let mut automaton = Automaton::default();
    let mut current = automaton.state();
    for piece in pieces {
        match piece {
            Piece::Text(text) => current = automaton.literal(current, text),
            Piece::Hole => {
                let next = automaton.state();
                automaton.edge(current, Label::Any, current);
                automaton.skip(current, next);
                current = next;
            }
        }
    }
    return (automaton, current);
}

pub(crate) fn admits(uri: &str, pieces: &[Piece]) -> bool {
    let route_uri = uri.trim_matches(SLASH);
    let (route, route_end) = route_automaton(route_uri);
    let (request, request_end) = request_automaton(pieces);
    let mut seen: BTreeSet<(usize, usize)> = BTreeSet::new();
    let mut pending: Vec<(usize, usize)> = Vec::new();
    for left in route.closure([0]) {
        for right in request.closure([0]) {
            pending.push((left, right));
        }
    }
    while let Some((left, right)) = pending.pop() {
        if !seen.insert((left, right)) {
            continue;
        }
        if left == route_end && right == request_end {
            return true;
        }
        for (left_label, left_next) in route.edges.get(left).into_iter().flatten() {
            for (right_label, right_next) in request.edges.get(right).into_iter().flatten() {
                if !left_label.meets(*right_label) {
                    continue;
                }
                for left_reached in route.closure([*left_next]) {
                    for right_reached in request.closure([*right_next]) {
                        pending.push((left_reached, right_reached));
                    }
                }
            }
        }
    }
    return false;
}

pub(crate) fn literal(pieces: &[Piece]) -> bool {
    return pieces
        .iter()
        .all(|piece| return matches!(piece, Piece::Text(_)));
}

pub(crate) fn normalized(pieces: Vec<Piece>) -> Vec<Piece> {
    let mut merged: Vec<Piece> = Vec::new();
    for piece in pieces {
        match (merged.last_mut(), piece) {
            (Some(Piece::Text(last)), Piece::Text(text)) => last.push_str(&text),
            (Some(Piece::Hole), Piece::Hole) => {}
            (_, piece) => merged.push(piece),
        }
    }
    let mut kept: Vec<Piece> = Vec::new();
    for piece in merged {
        match piece {
            Piece::Text(text) => {
                if let Some(cut) = text.find(['?', '#']) {
                    kept.push(Piece::Text(text.get(..cut).unwrap_or_default().to_owned()));
                    break;
                }
                kept.push(Piece::Text(text));
            }
            Piece::Hole => kept.push(Piece::Hole),
        }
    }
    let host = match kept.first() {
        Some(Piece::Text(first)) => first.split_once("://").map(|(_, after)| {
            return after
                .find(SLASH)
                .map(|slash| return after.get(slash..).unwrap_or_default().to_owned());
        }),
        Some(Piece::Hole) | None => None,
    };
    match host {
        Some(Some(path)) => {
            if let Some(first) = kept.first_mut() {
                *first = Piece::Text(path);
            }
        }
        Some(None) => {
            kept.remove(0);
            if kept.first() == Some(&Piece::Hole) {
                kept.remove(0);
            }
            if !kept.is_empty() {
                kept.insert(0, Piece::Hole);
            }
        }
        None => {}
    }
    if let Some(Piece::Text(first)) = kept
        .iter_mut()
        .find(|piece| return matches!(piece, Piece::Text(_)))
    {
        *first = first.trim_start_matches(SLASH).to_owned();
    }
    if let Some(Piece::Text(last)) = kept.last_mut() {
        *last = last.trim_end_matches(SLASH).to_owned();
    }
    kept.retain(|piece| return !matches!(piece, Piece::Text(text) if text.is_empty()));
    return kept;
}
