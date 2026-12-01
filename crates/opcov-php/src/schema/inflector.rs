const UNINFLECTED: [&str; 144] = [
    "advice",
    "aircraft",
    "amoyese",
    "art",
    "audio",
    "baggage",
    "bison",
    "borghese",
    "bream",
    "breeches",
    "britches",
    "buffalo",
    "butter",
    "cantus",
    "carp",
    "cattle",
    "chassis",
    "clippers",
    "clothing",
    "coal",
    "cod",
    "coitus",
    "compensation",
    "congoese",
    "contretemps",
    "coreopsis",
    "corps",
    "cotton",
    "data",
    "debris",
    "deer",
    "diabetes",
    "djinn",
    "education",
    "eland",
    "elk",
    "emoji",
    "equipment",
    "evidence",
    "faroese",
    "feedback",
    "fish",
    "flounder",
    "flour",
    "foochowese",
    "food",
    "furniture",
    "gallows",
    "genevese",
    "genoese",
    "gilbertese",
    "gold",
    "headquarters",
    "herpes",
    "hijinks",
    "homework",
    "hottentotese",
    "impatience",
    "information",
    "innings",
    "jackanapes",
    "jeans",
    "jedi",
    "kin",
    "kiplingese",
    "knowledge",
    "kongoese",
    "leather",
    "love",
    "lucchese",
    "luggage",
    "mackerel",
    "maltese",
    "management",
    "media",
    "metadata",
    "mews",
    "money",
    "moose",
    "mumps",
    "music",
    "nankingese",
    "news",
    "nexus",
    "niasese",
    "nutrition",
    "offspring",
    "oil",
    "patience",
    "pekingese",
    "people",
    "piedmontese",
    "pincers",
    "pistoiese",
    "plankton",
    "pliers",
    "pokemon",
    "police",
    "polish",
    "portuguese",
    "proceedings",
    "progress",
    "rabies",
    "rain",
    "research",
    "rhinoceros",
    "rice",
    "salmon",
    "sand",
    "sarawakese",
    "scissors",
    "series",
    "shavese",
    "shears",
    "sheep",
    "siemens",
    "silk",
    "sms",
    "soap",
    "social media",
    "spam",
    "species",
    "staff",
    "sugar",
    "swine",
    "talent",
    "toothpaste",
    "traffic",
    "travel",
    "trivia",
    "trousers",
    "trout",
    "tuna",
    "us",
    "vermontese",
    "vinegar",
    "weather",
    "wenchowese",
    "wheat",
    "whiting",
    "wildebeest",
    "wood",
    "wool",
    "yengeese",
];
const IRREGULAR: [(&str, &str); 89] = [
    ("abuse", "abuses"),
    ("alga", "algae"),
    ("atlas", "atlases"),
    ("avalanche", "avalanches"),
    ("axis", "axes"),
    ("axe", "axes"),
    ("beef", "beefs"),
    ("blouse", "blouses"),
    ("brother", "brothers"),
    ("brownie", "brownies"),
    ("cache", "caches"),
    ("cafe", "cafes"),
    ("canvas", "canvases"),
    ("cave", "caves"),
    ("chateau", "chateaux"),
    ("child", "children"),
    ("cookie", "cookies"),
    ("corpus", "corpuses"),
    ("cow", "cows"),
    ("criterion", "criteria"),
    ("curriculum", "curricula"),
    ("curve", "curves"),
    ("demo", "demos"),
    ("die", "dice"),
    ("domino", "dominoes"),
    ("echo", "echoes"),
    ("emphasis", "emphases"),
    ("epoch", "epochs"),
    ("foe", "foes"),
    ("foot", "feet"),
    ("fungus", "fungi"),
    ("ganglion", "ganglions"),
    ("gas", "gases"),
    ("genie", "genies"),
    ("genus", "genera"),
    ("goose", "geese"),
    ("graffito", "graffiti"),
    ("grave", "graves"),
    ("hippopotamus", "hippopotami"),
    ("hoax", "hoaxes"),
    ("hoof", "hoofs"),
    ("human", "humans"),
    ("iris", "irises"),
    ("larva", "larvae"),
    ("leaf", "leaves"),
    ("lens", "lenses"),
    ("loaf", "loaves"),
    ("man", "men"),
    ("medium", "media"),
    ("memorandum", "memoranda"),
    ("money", "monies"),
    ("mongoose", "mongooses"),
    ("motto", "mottoes"),
    ("move", "moves"),
    ("mythos", "mythoi"),
    ("neurosis", "neuroses"),
    ("niche", "niches"),
    ("niveau", "niveaux"),
    ("nucleus", "nuclei"),
    ("numen", "numina"),
    ("nursery", "nurseries"),
    ("oasis", "oases"),
    ("occiput", "occiputs"),
    ("octopus", "octopuses"),
    ("opus", "opuses"),
    ("ox", "oxen"),
    ("passerby", "passersby"),
    ("penis", "penises"),
    ("person", "people"),
    ("plateau", "plateaux"),
    ("runner-up", "runners-up"),
    ("safe", "safes"),
    ("save", "saves"),
    ("sex", "sexes"),
    ("sieve", "sieves"),
    ("soliloquy", "soliloquies"),
    ("son-in-law", "sons-in-law"),
    ("stadium", "stadiums"),
    ("syllabus", "syllabi"),
    ("testis", "testes"),
    ("thief", "thieves"),
    ("tooth", "teeth"),
    ("tornado", "tornadoes"),
    ("trilby", "trilbys"),
    ("turf", "turfs"),
    ("valve", "valves"),
    ("volcano", "volcanoes"),
    ("wave", "waves"),
    ("zombie", "zombies"),
];
const UNCOUNTABLE: [&str; 2] = ["recommended", "related"];
const WORD_SUFFIXES: [&str; 2] = ["media", "ware"];
const SEA_BASS: [&str; 2] = ["sea-bass", "sea bass"];

const fn word_character(character: u8) -> bool {
    return character.is_ascii_alphanumeric() || character == b'_';
}

fn uninflected(lower: &str) -> bool {
    if UNINFLECTED.contains(&lower) || SEA_BASS.contains(&lower) {
        return true;
    }
    return WORD_SUFFIXES.iter().any(|suffix| {
        return lower.strip_suffix(suffix).is_some_and(|stem| {
            return !stem.is_empty() && stem.bytes().all(word_character);
        });
    });
}

fn irregular(word: &str, lower: &str) -> Option<String> {
    let (_, plural) = IRREGULAR
        .iter()
        .find(|(single, _)| return *single == lower)?;
    let capitalised = word.bytes().next() != lower.bytes().next();
    if !capitalised {
        return Some((*plural).to_owned());
    }
    let mut characters = plural.chars();
    return Some(
        characters
            .next()
            .map(|first| return first.to_ascii_uppercase())
            .into_iter()
            .chain(characters)
            .collect(),
    );
}

fn kept(word: &str, cut: usize, suffix: &str) -> String {
    let stem = word
        .get(..word.len().saturating_sub(cut))
        .unwrap_or_default();
    return format!("{stem}{suffix}");
}

fn ends_with_any(lower: &str, endings: &[&str]) -> bool {
    return endings.iter().any(|ending| return lower.ends_with(ending));
}

fn before(lower: &str, ending: &str) -> Option<u8> {
    let stem = lower.strip_suffix(ending)?;
    return stem.bytes().last();
}

fn regular(word: &str, lower: &str) -> String {
    let length = lower.len();
    if lower.ends_with("status") {
        return kept(word, 5, "tatuses");
    }
    if lower.ends_with("quiz") {
        return kept(word, 0, "zes");
    }
    if lower == "ox" {
        return kept(word, 0, "en");
    }
    if let Some(letter) = before(lower, "ouse")
        && matches!(letter, b'm' | b'l' | b'|')
    {
        return kept(word, 4, "ice");
    }
    if ends_with_any(
        lower,
        &["matrix", "matrex", "vertix", "vertex", "indix", "index"],
    ) {
        return kept(word, 2, "ices");
    }
    if ends_with_any(lower, &["x", "ch", "ss", "sh"]) {
        return kept(word, 0, "es");
    }
    if let Some(letter) = before(lower, "y")
        && !b"aeiouy".contains(&letter)
    {
        return kept(word, 1, "ies");
    }
    if lower.ends_with("quy") {
        return kept(word, 1, "ies");
    }
    if ends_with_any(lower, &["hive", "gulf"]) {
        return kept(word, 0, "s");
    }
    if let Some(letter) = before(lower, "fe")
        && letter != b'f'
    {
        return kept(word, 2, "ves");
    }
    if let Some(letter) = before(lower, "f")
        && matches!(letter, b'l' | b'r')
    {
        return kept(word, 1, "ves");
    }
    if lower.ends_with("sis") {
        return kept(word, 3, "ses");
    }
    if ends_with_any(lower, &["tum", "ium"]) {
        return kept(word, 2, "a");
    }
    if lower.ends_with("taxon") {
        return kept(word, 2, "a");
    }
    if lower.ends_with("criterion") {
        return kept(word, 8, "riteria");
    }
    if lower.ends_with("person") {
        return kept(word, 5, "eople");
    }
    if lower.ends_with("man") {
        return kept(word, 2, "en");
    }
    if lower.ends_with("child") {
        return kept(word, 4, "hildren");
    }
    if lower.ends_with("foot") {
        return kept(word, 3, "eet");
    }
    if ends_with_any(lower, &["buffalo", "hero", "potato", "tomato", "volcano"]) {
        return kept(word, 0, "es");
    }
    if ends_with_any(
        lower,
        &[
            "alumnus", "bacillus", "cactus", "focus", "fungus", "nucleus", "radius", "stimulus",
            "syllabus", "terminus", "virus",
        ],
    ) {
        return kept(word, 2, "i");
    }
    if lower.ends_with("us") {
        return kept(word, 2, "uses");
    }
    if lower.ends_with("alias") {
        return kept(word, 0, "es");
    }
    if ends_with_any(lower, &["analysis", "axis", "crisis", "testis", "thesis"]) {
        return kept(word, 2, "es");
    }
    if lower.ends_with('s') || length == 0 {
        return word.to_owned();
    }
    return kept(word, 0, "s");
}

fn inflected(word: &str) -> String {
    let lower = word.to_ascii_lowercase();
    if word.is_empty() || uninflected(&lower) {
        return word.to_owned();
    }
    return irregular(word, &lower).unwrap_or_else(|| return regular(word, &lower));
}

fn upper_first(text: &str) -> String {
    let mut characters = text.chars();
    return characters.next().map_or_else(String::new, |first| {
        let mut upper = first.to_ascii_uppercase().to_string();
        upper.push_str(characters.as_str());
        return upper;
    });
}

fn upper_words(text: &str) -> String {
    let mut words = String::with_capacity(text.len());
    let mut boundary = true;
    for character in text.chars() {
        words.push(if boundary {
            character.to_ascii_uppercase()
        } else {
            character
        });
        boundary = matches!(character, ' ' | '\t' | '\r' | '\n' | '\x0c' | '\x0b');
    }
    return words;
}

fn case_matched(plural: &str, comparison: &str) -> String {
    let changes: [fn(&str) -> String; 4] = [
        str::to_ascii_lowercase,
        str::to_ascii_uppercase,
        upper_first,
        upper_words,
    ];
    for change in changes {
        if change(comparison) == comparison {
            return change(plural);
        }
    }
    return plural.to_owned();
}

pub(crate) fn plural(value: &str) -> Option<String> {
    if !value.is_ascii() {
        return None;
    }
    if UNCOUNTABLE.contains(&value.to_ascii_lowercase().as_str())
        || !value
            .bytes()
            .last()
            .is_some_and(|last| return last.is_ascii_alphanumeric())
    {
        return Some(value.to_owned());
    }
    return Some(case_matched(&inflected(value), value));
}

pub(crate) fn plural_studly(value: &str) -> Option<String> {
    let split = value
        .char_indices()
        .skip(1)
        .filter(|(_, character)| return character.is_ascii_uppercase())
        .map(|(position, _)| return position)
        .last()
        .unwrap_or(0);
    let (head, last) = value.split_at(split);
    return plural(last).map(|last| return format!("{head}{last}"));
}
