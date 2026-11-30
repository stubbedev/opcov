fn mb_ucfirst(word: &str) -> String {
    let mut characters = word.chars();
    return characters.next().map_or_else(String::new, |first| {
        return first.to_uppercase().chain(characters).collect();
    });
}

fn mb_lcfirst(word: &str) -> String {
    let mut characters = word.chars();
    return characters.next().map_or_else(String::new, |first| {
        return first.to_lowercase().chain(characters).collect();
    });
}

pub(crate) fn ucfirst(word: &str) -> String {
    let mut bytes = word.as_bytes().to_vec();
    if let Some(first) = bytes.first_mut() {
        first.make_ascii_uppercase();
    }
    return String::from_utf8(bytes).unwrap_or_else(|_unchanged| return word.to_owned());
}

pub(crate) fn studly(value: &str) -> String {
    return value
        .replace(['-', '_'], " ")
        .split_whitespace()
        .map(mb_ucfirst)
        .collect();
}

pub(crate) fn camel(value: &str) -> String {
    return mb_lcfirst(&studly(value));
}

fn ucwords(value: &str) -> String {
    let mut capitalised = String::with_capacity(value.len());
    let mut boundary = true;
    for character in value.chars() {
        if boundary {
            capitalised.push(character.to_ascii_uppercase());
        } else {
            capitalised.push(character);
        }
        boundary = matches!(character, ' ' | '\t' | '\r' | '\n' | '\x0C' | '\x0B');
    }
    return capitalised;
}

pub(crate) fn snake(value: &str, delimiter: char) -> String {
    if !value.is_empty() && value.bytes().all(|byte| return byte.is_ascii_lowercase()) {
        return value.to_owned();
    }
    let joined: String = ucwords(value)
        .chars()
        .filter(|character| return !character.is_whitespace())
        .collect();
    let characters: Vec<char> = joined.chars().collect();
    let mut snaked = String::with_capacity(joined.len());
    for (index, character) in characters.iter().enumerate() {
        snaked.push(*character);
        if characters
            .get(index.saturating_add(1))
            .is_some_and(|next| return next.is_ascii_uppercase())
        {
            snaked.push(delimiter);
        }
    }
    return snaked.to_lowercase();
}

pub(crate) fn kebab(value: &str) -> String {
    return snake(value, '-');
}

pub(crate) fn after<'v>(subject: &'v str, search: &str) -> &'v str {
    if search.is_empty() {
        return subject;
    }
    return subject
        .split_once(search)
        .map_or(subject, |(_, rest)| return rest);
}

pub(crate) fn after_last<'v>(subject: &'v str, search: &str) -> &'v str {
    if search.is_empty() {
        return subject;
    }
    return subject
        .rsplit_once(search)
        .map_or(subject, |(_, rest)| return rest);
}

pub(crate) fn trim_chars<'v>(value: &'v str, characters: &str) -> &'v str {
    return value.trim_matches(|character| return characters.contains(character));
}

pub(crate) fn strip_quotes(value: &str) -> &str {
    if value.starts_with(['"', '\'']) {
        let end = value.len().saturating_sub(1).max(1);
        return value.get(1..end).unwrap_or_default();
    }
    return value;
}

pub(crate) fn is_numeric(value: &[u8]) -> bool {
    let whitespace = |byte: &u8| return b" \t\n\r\x0B\x0C".contains(byte);
    let start = value.iter().position(|byte| return !whitespace(byte));
    let Some(start) = start else {
        return false;
    };
    let end = value
        .iter()
        .rposition(|byte| return !whitespace(byte))
        .map_or(start, |last| return last.saturating_add(1));
    let mut body = value.get(start..end).unwrap_or_default();
    if let Some((sign, rest)) = body.split_first()
        && (*sign == b'+' || *sign == b'-')
    {
        body = rest;
    }
    let digits = |part: &[u8]| {
        return part
            .iter()
            .take_while(|byte| return byte.is_ascii_digit())
            .count();
    };
    let integral = digits(body);
    let mut rest = body.get(integral..).unwrap_or_default();
    let mut fraction = 0;
    if let Some((b'.', after_dot)) = rest.split_first() {
        fraction = digits(after_dot);
        rest = after_dot.get(fraction..).unwrap_or_default();
    }
    if integral == 0 && fraction == 0 {
        return false;
    }
    if let Some((b'e' | b'E', after_e)) = rest.split_first() {
        let unsigned = match after_e.split_first() {
            Some((b'+' | b'-', after_sign)) => after_sign,
            _ => after_e,
        };
        let exponent = digits(unsigned);
        if exponent == 0 {
            return false;
        }
        rest = unsigned.get(exponent..).unwrap_or_default();
    }
    return rest.is_empty();
}
