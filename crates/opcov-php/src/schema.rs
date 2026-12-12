mod inflector;
mod migrations;
mod models;
mod sql;

use std::collections::BTreeMap;
use std::fmt;

pub(crate) use inflector::plural;
pub(crate) use migrations::built;
pub(crate) use models::{default_connection, key_of, table_of};

#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) struct Lost {
    pub(crate) path: String,
    pub(crate) line: u32,
}

impl fmt::Display for Lost {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        return write!(formatter, "line {} of {}", self.line, self.path);
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Reference {
    pub(crate) table: String,
    pub(crate) column: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct Column {
    nullable: bool,
    integer: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Foreign {
    name: String,
    column: String,
    reference: Reference,
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
struct Table {
    columns: BTreeMap<String, Column>,
    foreigns: Vec<Foreign>,
    uncertain: BTreeMap<String, Lost>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum State {
    Known(Table),
    Lost(Lost),
}

#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct Schema {
    tables: BTreeMap<String, State>,
    lost: Option<Lost>,
    unnamed: bool,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Key {
    Found { reference: Reference, integer: bool },
    Missing,
    Nullable,
    NoTable,
    NoColumn,
    Lost(Lost),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Nullability {
    NotNull,
    Nullable,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Existence {
    Present,
    Absent,
    Unknown,
}

const FOREIGN_SUFFIX: &str = "foreign";

fn foreign_name(table: &str, column: &str) -> String {
    return format!("{table}_{column}_{FOREIGN_SUFFIX}")
        .to_ascii_lowercase()
        .replace(['-', '.'], "_");
}

impl Table {
    fn meet(mut self, other: &Self, at: &Lost) -> Self {
        let names: Vec<String> = self
            .columns
            .keys()
            .chain(other.columns.keys())
            .cloned()
            .collect();
        for name in names {
            let left = self.columns.get(&name);
            let right = other.columns.get(&name);
            if left != right {
                if left.is_none()
                    && let Some(right) = right
                {
                    self.columns.insert(name.clone(), *right);
                }
                self.uncertain
                    .entry(name)
                    .or_insert_with(|| return at.clone());
            }
        }
        let shared: Vec<Foreign> = self
            .foreigns
            .iter()
            .filter(|foreign| return other.foreigns.contains(foreign))
            .cloned()
            .collect();
        for foreign in self.foreigns.iter().chain(other.foreigns.iter()) {
            if !shared.contains(foreign) {
                self.uncertain
                    .entry(foreign.column.clone())
                    .or_insert_with(|| return at.clone());
            }
        }
        self.foreigns = shared;
        for (column, lost) in &other.uncertain {
            self.uncertain
                .entry(column.clone())
                .or_insert_with(|| return lost.clone());
        }
        return self;
    }

    fn drop_column(&mut self, column: &str) {
        self.uncertain.remove(column);
        self.columns.remove(column);
        self.foreigns
            .retain(|foreign| return foreign.column != column);
    }

    fn rename_column(&mut self, from: &str, to: &str) {
        if let Some(column) = self.columns.remove(from) {
            self.columns.insert(to.to_owned(), column);
        }
        if let Some(lost) = self.uncertain.remove(from) {
            self.uncertain.insert(to.to_owned(), lost);
        }
        for foreign in &mut self.foreigns {
            if foreign.column == from {
                to.clone_into(&mut foreign.column);
            }
        }
    }

    fn drop_foreign_on(&mut self, column: &str) {
        self.foreigns
            .retain(|foreign| return foreign.column != column);
    }

    fn drop_foreign_named(&mut self, name: &str) -> bool {
        let before = self.foreigns.len();
        self.foreigns
            .retain(|foreign| return !foreign.name.eq_ignore_ascii_case(name));
        return self.foreigns.len() != before;
    }

    fn set_nullable(&mut self, column: &str, nullable: bool) -> bool {
        let Some(found) = self.columns.get_mut(column) else {
            return false;
        };
        found.nullable = nullable;
        return true;
    }
}

impl Schema {
    fn lose_all(&mut self, lost: Lost) {
        self.lost.get_or_insert(lost);
    }

    fn lose(&mut self, table: &str, lost: Lost) {
        if !matches!(self.tables.get(table), Some(State::Lost(_))) {
            self.tables.insert(table.to_owned(), State::Lost(lost));
        }
    }

    fn create(&mut self, table: &str) {
        self.tables
            .insert(table.to_owned(), State::Known(Table::default()));
    }

    fn drop(&mut self, table: &str) {
        self.tables.remove(table);
    }

    fn rename(&mut self, from: &str, to: &str) {
        if let Some(state) = self.tables.remove(from) {
            self.tables.insert(to.to_owned(), state);
        }
        for state in self.tables.values_mut() {
            if let State::Known(table) = state {
                for foreign in &mut table.foreigns {
                    if foreign.reference.table == from {
                        to.clone_into(&mut foreign.reference.table);
                    }
                }
            }
        }
    }

    fn rename_column(&mut self, table: &str, from: &str, to: &str) {
        for (name, state) in &mut self.tables {
            let State::Known(known) = state else {
                continue;
            };
            if name == table {
                known.rename_column(from, to);
            }
            for foreign in &mut known.foreigns {
                if foreign.reference.table == table && foreign.reference.column == from {
                    to.clone_into(&mut foreign.reference.column);
                }
            }
        }
    }

    fn table_mut(&mut self, table: &str, at: &Lost) -> Option<&mut Table> {
        if !self.tables.contains_key(table) {
            self.lose(table, at.clone());
            return None;
        }
        return match self.tables.get_mut(table) {
            Some(State::Known(known)) => Some(known),
            Some(State::Lost(_)) | None => None,
        };
    }

    fn has_table(&self, table: &str) -> Existence {
        if self.lost.is_some() {
            return Existence::Unknown;
        }
        return match self.tables.get(table) {
            Some(State::Known(_)) => Existence::Present,
            Some(State::Lost(_)) => Existence::Unknown,
            None if self.unnamed => Existence::Unknown,
            None => Existence::Absent,
        };
    }

    fn has_column(&self, table: &str, column: &str) -> Existence {
        if self.lost.is_some() {
            return Existence::Unknown;
        }
        return match self.tables.get(table) {
            Some(State::Known(known)) if known.uncertain.contains_key(column) => Existence::Unknown,
            Some(State::Known(known)) if known.columns.contains_key(column) => Existence::Present,
            None if self.unnamed => Existence::Unknown,
            Some(State::Known(_)) | None => Existence::Absent,
            Some(State::Lost(_)) => Existence::Unknown,
        };
    }

    fn meet(mut self, other: Self, at: &Lost) -> Self {
        let lost = self.lost.take().or(other.lost);
        let mut tables = BTreeMap::new();
        let names: Vec<String> = self
            .tables
            .keys()
            .chain(other.tables.keys())
            .cloned()
            .collect();
        for name in names {
            let left = self.tables.get(&name);
            let right = other.tables.get(&name);
            let met = match (left, right) {
                (Some(left), Some(right)) if left == right => left.clone(),
                (Some(State::Lost(lost)), _) | (_, Some(State::Lost(lost))) => {
                    State::Lost(lost.clone())
                }
                (Some(State::Known(left)), Some(State::Known(right))) => {
                    State::Known(left.clone().meet(right, at))
                }
                (None, None) => continue,
                _ => State::Lost(at.clone()),
            };
            tables.insert(name, met);
        }
        return Self {
            tables,
            lost,
            unnamed: self.unnamed || other.unnamed,
        };
    }

    fn lose_changed(&mut self, elsewhere: &Self, at: &Lost) {
        if elsewhere.lost.is_some() {
            self.lose_all(at.clone());
            return;
        }
        let names: Vec<String> = self
            .tables
            .keys()
            .chain(elsewhere.tables.keys())
            .cloned()
            .collect();
        for name in names {
            if self.tables.get(&name) != elsewhere.tables.get(&name) {
                self.lose(&name, at.clone());
            }
        }
        self.unnamed |= elsewhere.unnamed;
    }

    pub(crate) fn integer_column(&self, table: &str, column: &str) -> Option<Nullability> {
        if self.lost.is_some() {
            return None;
        }
        let Some(State::Known(known)) = self.tables.get(table) else {
            return None;
        };
        if known.uncertain.contains_key(column) {
            return None;
        }
        let found = known
            .columns
            .get(column)
            .filter(|found| return found.integer)?;
        return Some(if found.nullable {
            Nullability::Nullable
        } else {
            Nullability::NotNull
        });
    }

    pub(crate) fn integer(&self, table: &str, column: &str) -> bool {
        return self.lost.is_none()
            && matches!(self.tables.get(table), Some(State::Known(known)) if known.columns.get(column).is_some_and(|found| return found.integer));
    }

    pub(crate) fn key(&self, table: &str, column: &str) -> Key {
        if let Some(lost) = &self.lost {
            return Key::Lost(lost.clone());
        }
        let known = match self.tables.get(table) {
            None => return Key::NoTable,
            Some(State::Lost(lost)) => return Key::Lost(lost.clone()),
            Some(State::Known(known)) => known,
        };
        if let Some(lost) = known.uncertain.get(column) {
            return Key::Lost(lost.clone());
        }
        let Some(found) = known.columns.get(column) else {
            return Key::NoColumn;
        };
        let Some(foreign) = known
            .foreigns
            .iter()
            .find(|foreign| return foreign.column == column)
        else {
            return Key::Missing;
        };
        if found.nullable {
            return Key::Nullable;
        }
        return Key::Found {
            reference: foreign.reference.clone(),
            integer: found.integer,
        };
    }
}
