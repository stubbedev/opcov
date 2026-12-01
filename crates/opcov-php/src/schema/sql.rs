use super::{Column, Foreign, Lost, Reference, Schema, Table};

#[derive(Debug, Clone, PartialEq, Eq)]
enum Token {
    Word(String),
    Quoted(String),
    Text(String),
    Symbol(char),
}

impl Token {
    fn is(&self, keyword: &str) -> bool {
        return matches!(self, Self::Word(word) if word.eq_ignore_ascii_case(keyword));
    }

    fn name(&self) -> Option<&str> {
        return match self {
            Self::Word(name) | Self::Quoted(name) => Some(name),
            Self::Text(_) | Self::Symbol(_) => None,
        };
    }
}

const INTEGERS: [&str; 14] = [
    "int",
    "integer",
    "bigint",
    "smallint",
    "tinyint",
    "mediumint",
    "serial",
    "bigserial",
    "smallserial",
    "int2",
    "int4",
    "int8",
    "serial4",
    "serial8",
];
const SERIALS: [&str; 5] = ["serial", "bigserial", "smallserial", "serial4", "serial8"];
const NEUTRAL_STATEMENTS: [&str; 22] = [
    "insert",
    "update",
    "delete",
    "select",
    "set",
    "lock",
    "unlock",
    "begin",
    "commit",
    "start",
    "use",
    "comment",
    "grant",
    "revoke",
    "with",
    "analyze",
    "optimize",
    "truncate",
    "rollback",
    "savepoint",
    "release",
    "vacuum",
];
const NEUTRAL_CREATES: [&str; 13] = [
    "index",
    "unique",
    "view",
    "or",
    "trigger",
    "function",
    "procedure",
    "sequence",
    "type",
    "extension",
    "schema",
    "database",
    "fulltext",
];
const NEUTRAL_ALTERS: [&str; 6] = ["sequence", "schema", "type", "function", "view", "database"];
const NEUTRAL_TABLE_CHANGES: [&str; 17] = [
    "engine",
    "auto_increment",
    "default",
    "character",
    "charset",
    "convert",
    "comment",
    "row_format",
    "algorithm",
    "lock",
    "owner",
    "enable",
    "disable",
    "validate",
    "collate",
    "force",
    "replica",
];
const NEUTRAL_ADDITIONS: [&str; 9] = [
    "index",
    "key",
    "unique",
    "fulltext",
    "spatial",
    "check",
    "exclude",
    "primary",
    "constraint",
];
const NEUTRAL_DROPS: [&str; 4] = ["index", "key", "primary", "check"];
const MIGRATIONS_TABLE: &str = "migrations";
const DATA_STATEMENTS: [&str; 4] = ["insert", "update", "delete", "select"];

fn after(text: &str, length: usize) -> &str {
    return text.get(length..).unwrap_or_default();
}

fn quoted(rest: &str, quote: char) -> (String, &str) {
    let mut text = String::new();
    let mut characters = rest.char_indices().skip(1).peekable();
    while let Some((at, character)) = characters.next() {
        if character == '\\' && quote == '\'' {
            if let Some((_, escaped)) = characters.next() {
                text.push(escaped);
            }
            continue;
        }
        if character != quote {
            text.push(character);
            continue;
        }
        if characters
            .peek()
            .is_some_and(|(_, next)| return *next == quote)
        {
            characters.next();
            text.push(quote);
            continue;
        }
        return (text, after(rest, at.saturating_add(1)));
    }
    return (text, "");
}

fn dollar_quoted(rest: &str) -> Option<(String, &str)> {
    let close = after(rest, 1).find('$')?;
    let tag = rest.get(..close.saturating_add(2))?;
    if !tag
        .bytes()
        .all(|tagged| return tagged.is_ascii_alphanumeric() || tagged == b'_' || tagged == b'$')
    {
        return None;
    }
    let body = after(rest, tag.len());
    return Some(body.find(tag).map_or_else(
        || return (body.to_owned(), ""),
        |end| {
            return (
                body.get(..end).unwrap_or_default().to_owned(),
                after(body, end.saturating_add(tag.len())),
            );
        },
    ));
}

fn lex(sql: &str) -> Vec<Vec<Token>> {
    let mut statements = Vec::new();
    let mut current: Vec<Token> = Vec::new();
    let mut rest = sql;
    while let Some(character) = rest.chars().next() {
        if character.is_whitespace() {
            rest = after(rest, character.len_utf8());
        } else if rest.starts_with("--") || character == '#' {
            rest = after(rest, rest.find('\n').unwrap_or(rest.len()));
        } else if rest.starts_with("/*") {
            rest = after(
                rest,
                rest.find("*/")
                    .map_or(rest.len(), |end| return end.saturating_add(2)),
            );
        } else if character == ';' {
            rest = after(rest, 1);
            if current.last().is_some_and(|last| return last.is("stdin")) {
                let end = rest.find("\n\\.").unwrap_or(rest.len());
                current.push(Token::Text(rest.get(..end).unwrap_or_default().to_owned()));
                rest = after(rest, end.saturating_add(3));
            }
            statements.push(std::mem::take(&mut current));
        } else if matches!(character, '\'' | '"' | '`') {
            let (text, remaining) = quoted(rest, character);
            current.push(if character == '\'' {
                Token::Text(text)
            } else {
                Token::Quoted(text)
            });
            rest = remaining;
        } else if character == '$'
            && let Some((text, remaining)) = dollar_quoted(rest)
        {
            current.push(Token::Text(text));
            rest = remaining;
        } else if character.is_alphanumeric() || character == '_' {
            let length = rest
                .find(|next: char| return !(next.is_alphanumeric() || next == '_' || next == '$'))
                .unwrap_or(rest.len());
            current.push(Token::Word(
                rest.get(..length).unwrap_or_default().to_owned(),
            ));
            rest = after(rest, length);
        } else {
            current.push(Token::Symbol(character));
            rest = after(rest, character.len_utf8());
        }
    }
    if !current.is_empty() {
        statements.push(current);
    }
    return statements;
}

struct Cursor<'t> {
    tokens: &'t [Token],
    at: usize,
}

impl<'t> Cursor<'t> {
    const fn new(tokens: &'t [Token]) -> Self {
        return Self { tokens, at: 0 };
    }

    fn peek(&self) -> Option<&'t Token> {
        return self.tokens.get(self.at);
    }

    fn next(&mut self) -> Option<&'t Token> {
        let token = self.tokens.get(self.at);
        self.at = self.at.saturating_add(1);
        return token;
    }

    fn eat(&mut self, keyword: &str) -> bool {
        if self.peek().is_some_and(|token| return token.is(keyword)) {
            self.at = self.at.saturating_add(1);
            return true;
        }
        return false;
    }

    fn eat_all(&mut self, keywords: &[&str]) -> bool {
        let start = self.at;
        for keyword in keywords {
            if !self.eat(keyword) {
                self.at = start;
                return false;
            }
        }
        return true;
    }

    fn symbol(&mut self, wanted: char) -> bool {
        if self.peek() == Some(&Token::Symbol(wanted)) {
            self.at = self.at.saturating_add(1);
            return true;
        }
        return false;
    }

    fn name(&mut self) -> Option<String> {
        let mut name = self.next()?.name()?.to_owned();
        while self.symbol('.') {
            self.next()?.name()?.clone_into(&mut name);
        }
        return Some(name);
    }

    fn names(&mut self) -> Option<Vec<String>> {
        if !self.symbol('(') {
            return None;
        }
        let mut names = Vec::new();
        loop {
            names.push(self.name()?);
            if self
                .peek()
                .is_some_and(|token| return token.is("asc") || token.is("desc"))
            {
                self.at = self.at.saturating_add(1);
            }
            if self.symbol(')') {
                return Some(names);
            }
            if !self.symbol(',') {
                return None;
            }
        }
    }

    fn rest(&self) -> &'t [Token] {
        return self.tokens.get(self.at..).unwrap_or_default();
    }
}

fn split(tokens: &[Token]) -> Vec<&[Token]> {
    let mut parts = Vec::new();
    let mut depth = 0_usize;
    let mut start = 0;
    for (position, token) in tokens.iter().enumerate() {
        match token {
            Token::Symbol('(') => depth = depth.saturating_add(1),
            Token::Symbol(')') => depth = depth.saturating_sub(1),
            Token::Symbol(',') if depth == 0 => {
                parts.push(tokens.get(start..position).unwrap_or_default());
                start = position.saturating_add(1);
            }
            _ => {}
        }
    }
    parts.push(tokens.get(start..).unwrap_or_default());
    return parts;
}

fn contains(tokens: &[Token], keywords: &[&str]) -> bool {
    return tokens.windows(keywords.len()).any(|window| {
        return window
            .iter()
            .zip(keywords)
            .all(|(token, keyword)| return token.is(keyword));
    });
}

fn reference(tokens: &[Token]) -> Option<Reference> {
    let at = tokens
        .iter()
        .position(|token| return token.is("references"))?;
    let mut cursor = Cursor::new(tokens.get(at.saturating_add(1)..)?);
    let table = cursor.name()?;
    let [column] = cursor.names()?.try_into().ok()?;
    return Some(Reference { table, column });
}

struct Defined {
    name: String,
    column: Column,
    reference: Option<Reference>,
}

fn column(tokens: &[Token]) -> Option<Defined> {
    let mut cursor = Cursor::new(tokens);
    let name = cursor.name()?;
    let kind = cursor.next()?.name()?.to_ascii_lowercase();
    let rest = cursor.rest();
    let serial = SERIALS.contains(&kind.as_str());
    let required =
        serial || contains(rest, &["not", "null"]) || contains(rest, &["primary", "key"]);
    return Some(Defined {
        name,
        column: Column {
            nullable: !required,
            integer: INTEGERS.contains(&kind.as_str()),
        },
        reference: reference(rest),
    });
}

fn define(table: &mut Table, defined: Defined) {
    if let Some(reference) = defined.reference {
        table.foreigns.push(Foreign {
            name: String::new(),
            column: defined.name.clone(),
            reference,
        });
    }
    table.columns.insert(defined.name, defined.column);
}

fn constraint(table: &mut Table, name: Option<String>, tokens: &[Token]) -> Option<()> {
    let mut cursor = Cursor::new(tokens);
    if cursor.eat_all(&["primary", "key"]) {
        for column in cursor.names()? {
            table.set_nullable(&column, false);
        }
        return Some(());
    }
    if cursor.eat_all(&["foreign", "key"]) {
        let columns = cursor.names()?;
        let reference = reference(cursor.rest())?;
        if let [column] = columns.as_slice() {
            table.foreigns.push(Foreign {
                name: name.unwrap_or_default(),
                column: column.clone(),
                reference,
            });
        }
        return Some(());
    }
    return NEUTRAL_ADDITIONS
        .iter()
        .any(|keyword| return cursor.peek().is_some_and(|token| return token.is(keyword)))
        .then_some(());
}

fn create_table(schema: &mut Schema, tokens: &[Token], at: &Lost) -> Option<()> {
    let mut cursor = Cursor::new(tokens);
    let guarded = cursor.eat_all(&["if", "not", "exists"]);
    let name = cursor.name()?;
    if guarded && schema.tables.contains_key(&name) {
        return Some(());
    }
    if !cursor.symbol('(') {
        schema.lose(&name, at.clone());
        return Some(());
    }
    let body_end = {
        let mut depth = 1_usize;
        let mut end = None;
        for (position, token) in cursor.rest().iter().enumerate() {
            match token {
                Token::Symbol('(') => depth = depth.saturating_add(1),
                Token::Symbol(')') => {
                    depth = depth.saturating_sub(1);
                    if depth == 0 {
                        end = Some(position);
                        break;
                    }
                }
                _ => {}
            }
        }
        end?
    };
    let body = cursor.rest().get(..body_end)?;
    let mut table = Table::default();
    let mut primaries = Vec::new();
    for item in split(body) {
        let mut item_cursor = Cursor::new(item);
        let named = if item_cursor.eat("constraint") {
            Some(item_cursor.name()?)
        } else {
            None
        };
        let rest = item_cursor.rest();
        if named.is_some()
            || rest.first().is_some_and(|token| {
                return [
                    "primary", "foreign", "unique", "key", "index", "fulltext", "spatial", "check",
                    "exclude",
                ]
                .iter()
                .any(|keyword| return token.is(keyword));
            })
        {
            if rest.first().is_some_and(|token| return token.is("primary")) {
                primaries.push(rest);
                continue;
            }
            if constraint(&mut table, named, rest).is_none() {
                schema.lose(&name, at.clone());
                return Some(());
            }
            continue;
        }
        let Some(defined) = column(rest) else {
            schema.lose(&name, at.clone());
            return Some(());
        };
        define(&mut table, defined);
    }
    for primary in primaries {
        if constraint(&mut table, None, primary).is_none() {
            schema.lose(&name, at.clone());
            return Some(());
        }
    }
    schema.tables.insert(name, super::State::Known(table));
    return Some(());
}

fn alter_add(schema: &mut Schema, name: &str, cursor: &mut Cursor<'_>, at: &Lost) -> Option<()> {
    let named = if cursor.eat("constraint") {
        Some(cursor.name()?)
    } else {
        None
    };
    if named.is_some()
        || NEUTRAL_ADDITIONS
            .iter()
            .chain(std::iter::once(&"foreign"))
            .any(|keyword| return cursor.peek().is_some_and(|token| return token.is(keyword)))
    {
        let table = schema.table_mut(name, at)?;
        return constraint(table, named, cursor.rest());
    }
    cursor.eat("column");
    cursor.eat_all(&["if", "not", "exists"]);
    let defined = column(cursor.rest())?;
    let table = schema.table_mut(name, at)?;
    define(table, defined);
    return Some(());
}

fn alter_drop(schema: &mut Schema, name: &str, cursor: &mut Cursor<'_>, at: &Lost) -> Option<()> {
    if cursor.eat_all(&["drop", "foreign", "key"]) {
        let foreign = cursor.name()?;
        let table = schema.table_mut(name, at)?;
        return table.drop_foreign_named(&foreign).then_some(());
    }
    if cursor.eat_all(&["drop", "constraint"]) {
        cursor.eat_all(&["if", "exists"]);
        let constraint = cursor.name()?;
        let table = schema.table_mut(name, at)?;
        if table.drop_foreign_named(&constraint) {
            return Some(());
        }
        return table
            .foreigns
            .iter()
            .all(|foreign| return !foreign.name.is_empty())
            .then_some(());
    }
    if cursor.eat("drop") {
        if NEUTRAL_DROPS
            .iter()
            .any(|keyword| return cursor.peek().is_some_and(|token| return token.is(keyword)))
        {
            return Some(());
        }
        cursor.eat("column");
        cursor.eat_all(&["if", "exists"]);
        let column = cursor.name()?;
        schema.table_mut(name, at)?.drop_column(&column);
        return Some(());
    }
    return None;
}

fn alter_action(schema: &mut Schema, name: &str, tokens: &[Token], at: &Lost) -> Option<()> {
    let mut cursor = Cursor::new(tokens);
    if cursor.eat("add") {
        return alter_add(schema, name, &mut cursor, at);
    }
    if cursor.peek().is_some_and(|token| return token.is("drop")) {
        return alter_drop(schema, name, &mut cursor, at);
    }
    if cursor.eat("modify") {
        cursor.eat("column");
        let defined = column(cursor.rest())?;
        let table = schema.table_mut(name, at)?;
        define(table, defined);
        return Some(());
    }
    if cursor.eat("change") {
        cursor.eat("column");
        let old = cursor.name()?;
        let defined = column(cursor.rest())?;
        schema.rename_column(name, &old, &defined.name);
        let table = schema.table_mut(name, at)?;
        define(table, defined);
        return Some(());
    }
    if cursor.eat("alter") {
        cursor.eat("column");
        let column = cursor.name()?;
        let table = schema.table_mut(name, at)?;
        if cursor.eat_all(&["set", "not", "null"]) {
            return table.set_nullable(&column, false).then_some(());
        }
        if cursor.eat_all(&["drop", "not", "null"]) {
            return table.set_nullable(&column, true).then_some(());
        }
        if cursor.eat("type") || cursor.eat_all(&["set", "data", "type"]) {
            let kind = cursor.next()?.name()?.to_ascii_lowercase();
            let found = table.columns.get_mut(&column)?;
            found.integer = INTEGERS.contains(&kind.as_str());
            return Some(());
        }
        return (cursor.eat("set") || cursor.eat("drop")).then_some(());
    }
    if cursor.eat("rename") {
        if cursor.eat("column") {
            let from = cursor.name()?;
            if !cursor.eat("to") {
                return None;
            }
            let to = cursor.name()?;
            schema.rename_column(name, &from, &to);
            return Some(());
        }
        if cursor.eat("index") || cursor.eat("key") {
            return Some(());
        }
        if !(cursor.eat("to") || cursor.eat("as")) {
            return None;
        }
        let to = cursor.name()?;
        schema.rename(name, &to);
        return Some(());
    }
    return NEUTRAL_TABLE_CHANGES
        .iter()
        .any(|keyword| return cursor.peek().is_some_and(|token| return token.is(keyword)))
        .then_some(());
}

fn alter_table(schema: &mut Schema, tokens: &[Token], at: &Lost) -> Option<()> {
    let mut cursor = Cursor::new(tokens);
    cursor.eat("only");
    cursor.eat_all(&["if", "exists"]);
    cursor.eat("only");
    let name = cursor.name()?;
    for action in split(cursor.rest()) {
        if alter_action(schema, &name, action, at).is_none() {
            schema.lose(&name, at.clone());
            return Some(());
        }
    }
    return Some(());
}

fn listed(tokens: &[Token], ran: &mut Vec<String>) {
    let mut depth = 0_usize;
    let mut field = 0_usize;
    for token in tokens {
        match token {
            Token::Symbol('(') => {
                depth = depth.saturating_add(1);
                field = 0;
            }
            Token::Symbol(')') => depth = depth.saturating_sub(1),
            Token::Symbol(',') if depth == 1 => field = field.saturating_add(1),
            Token::Text(text) if depth == 1 && field == 1 => ran.push(text.clone()),
            _ => {}
        }
    }
}

fn copied(tokens: &[Token], ran: &mut Vec<String>) {
    let Some(Token::Text(data)) = tokens.last() else {
        return;
    };
    for line in data.lines() {
        if let Some(migration) = line.split('\t').nth(1) {
            ran.push(migration.to_owned());
        }
    }
}

fn statement(schema: &mut Schema, tokens: &[Token], at: &Lost, ran: &mut Vec<String>) {
    let mut cursor = Cursor::new(tokens);
    let Some(first) = cursor.next() else {
        return;
    };
    if first.is("create") {
        cursor.eat("temporary");
        if cursor.eat("table") {
            if create_table(schema, cursor.rest(), at).is_none() {
                schema.lose_all(at.clone());
            }
            return;
        }
        if NEUTRAL_CREATES
            .iter()
            .any(|keyword| return cursor.peek().is_some_and(|token| return token.is(keyword)))
        {
            return;
        }
        schema.lose_all(at.clone());
        return;
    }
    if first.is("alter") {
        if cursor.eat("table") {
            if alter_table(schema, cursor.rest(), at).is_none() {
                schema.lose_all(at.clone());
            }
            return;
        }
        if NEUTRAL_ALTERS
            .iter()
            .any(|keyword| return cursor.peek().is_some_and(|token| return token.is(keyword)))
        {
            return;
        }
        schema.lose_all(at.clone());
        return;
    }
    if first.is("drop") {
        if !cursor.eat("table") {
            if NEUTRAL_CREATES
                .iter()
                .any(|keyword| return cursor.peek().is_some_and(|token| return token.is(keyword)))
            {
                return;
            }
            schema.lose_all(at.clone());
            return;
        }
        cursor.eat_all(&["if", "exists"]);
        for part in split(cursor.rest()) {
            match Cursor::new(part).name() {
                Some(name) => schema.drop(&name),
                None => schema.lose_all(at.clone()),
            }
        }
        return;
    }
    if first.is("rename") && cursor.eat("table") {
        for part in split(cursor.rest()) {
            let mut pair = Cursor::new(part);
            match (pair.name(), pair.eat("to"), pair.name()) {
                (Some(from), true, Some(to)) => schema.rename(&from, &to),
                _ => schema.lose_all(at.clone()),
            }
        }
        return;
    }
    if first.is("insert") {
        cursor.eat("into");
        if cursor
            .name()
            .is_some_and(|name| return name == MIGRATIONS_TABLE)
        {
            listed(cursor.rest(), ran);
        }
        return;
    }
    if first.is("copy") {
        if cursor
            .name()
            .is_some_and(|name| return name == MIGRATIONS_TABLE)
        {
            copied(tokens, ran);
        }
        return;
    }
    if NEUTRAL_STATEMENTS
        .iter()
        .any(|keyword| return first.is(keyword))
    {
        return;
    }
    schema.lose_all(at.clone());
}

pub(super) fn data_only(prefix: &str) -> bool {
    return lex(prefix)
        .first()
        .and_then(|tokens| return tokens.first())
        .is_some_and(|first| {
            return DATA_STATEMENTS
                .iter()
                .any(|keyword| return first.is(keyword));
        });
}

pub(super) fn apply(schema: &mut Schema, sql: &str, at: &Lost) -> Vec<String> {
    let mut ran = Vec::new();
    for tokens in lex(sql) {
        statement(schema, &tokens, at, &mut ran);
    }
    return ran;
}
