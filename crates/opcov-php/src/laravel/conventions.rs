use crate::eloquent::MODEL;
use crate::facts::NEW;
use crate::hierarchy::Hierarchy;

pub(crate) const INVOKE: &str = "__invoke";
pub(crate) const HANDLE: &str = "handle";
pub(crate) const VIA: &str = "via";
pub(crate) const CALL: &str = "call";
pub(crate) const ENUMERABLE: &str = "Illuminate\\Support\\Enumerable";
pub(crate) const VALUE_TEMPLATE: &str = "TValue";
const CONSTRUCTOR: &str = "__construct";
const TO_STRING: &str = "__toString";
const TO_JSON: &str = "toJson";
const TO_ARRAY: &str = "toArray";
const JSON_SERIALIZE: &str = "jsonSerialize";
const RENDER: &str = "render";
const JSONABLE: &str = "Illuminate\\Contracts\\Support\\Jsonable";
const ARRAYABLE: &str = "Illuminate\\Contracts\\Support\\Arrayable";
const RENDERABLE: &str = "Illuminate\\Contracts\\Support\\Renderable";
const RESPONSABLE: &str = "Illuminate\\Contracts\\Support\\Responsable";
const JSON_SERIALIZABLE: &str = "JsonSerializable";
const ARRAY_OBJECT: &str = "ArrayObject";
const STANDARD_OBJECT: &str = "stdClass";
const SYMFONY_RESPONSE: &str = "Symfony\\Component\\HttpFoundation\\Response";
const PSR_RESPONSE: &str = "Psr\\Http\\Message\\ResponseInterface";
const ENUMERATES_VALUES: &str = "Illuminate\\Support\\Traits\\EnumeratesValues";

const ROUTER: &str = "Illuminate\\Routing\\Router";
const CONTAINERS: &[&str] = &[
    "Illuminate\\Container\\Container",
    "Illuminate\\Contracts\\Container\\Container",
];
const SCHEDULE: &str = "Illuminate\\Console\\Scheduling\\Schedule";
const GATES: &[&str] = &[
    "Illuminate\\Auth\\Access\\Gate",
    "Illuminate\\Contracts\\Auth\\Access\\Gate",
];
const VALIDATION_FACTORIES: &[&str] = &[
    "Illuminate\\Validation\\Factory",
    "Illuminate\\Contracts\\Validation\\Factory",
];
const VIEW_FACTORIES: &[&str] = &[
    "Illuminate\\View\\Factory",
    "Illuminate\\Contracts\\View\\Factory",
];
const PIPELINES: &[&str] = &[
    "Illuminate\\Pipeline\\Pipeline",
    "Illuminate\\Contracts\\Pipeline\\Pipeline",
];
const BUS_DISPATCHERS: &[&str] = &[
    "Illuminate\\Bus\\Dispatcher",
    "Illuminate\\Contracts\\Bus\\Dispatcher",
];
const RESPONSE_FACTORIES: &[&str] = &[
    "Illuminate\\Routing\\ResponseFactory",
    "Illuminate\\Contracts\\Routing\\ResponseFactory",
];
const JSON_RESPONSE: &str = "Illuminate\\Http\\JsonResponse";
const RESPONSE: &str = "Illuminate\\Http\\Response";
const ROUTE_ACTIONS: &[&str] = &[
    "get", "post", "put", "patch", "delete", "options", "any", "match", "fallback", "addRoute",
];

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Encoding {
    Data,
    Content,
    Route,
    Items,
    Arrayed,
    Encoded,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Invokable {
    Callback {
        default: &'static str,
        method: Option<&'static str>,
    },
    Action,
    Pipe,
    Handler,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Handling {
    Invokes(Invokable),
    Encodes(Encoding),
}

pub(crate) enum Owner {
    Function(&'static str),
    Methods {
        classes: &'static [&'static str],
        members: &'static [&'static str],
    },
}

pub(crate) struct Convention {
    pub(crate) owner: Owner,
    pub(crate) parameter: &'static str,
    pub(crate) handling: Handling,
}

const fn methods(
    classes: &'static [&'static str],
    members: &'static [&'static str],
    parameter: &'static str,
    handling: Handling,
) -> Convention {
    return Convention {
        owner: Owner::Methods { classes, members },
        parameter,
        handling,
    };
}

const fn callback(default: &'static str) -> Handling {
    return Handling::Invokes(Invokable::Callback {
        default,
        method: None,
    });
}

pub(crate) static CONVENTIONS: [Convention; 17] = [
    methods(
        &[ROUTER],
        ROUTE_ACTIONS,
        "action",
        Handling::Invokes(Invokable::Action),
    ),
    methods(&[ROUTER], &["bind"], "binder", callback("bind")),
    methods(
        CONTAINERS,
        &[CALL],
        "callback",
        Handling::Invokes(Invokable::Callback {
            default: INVOKE,
            method: Some("defaultmethod"),
        }),
    ),
    methods(&[SCHEDULE], &[CALL], "callback", callback(INVOKE)),
    methods(GATES, &["define"], "callback", callback(INVOKE)),
    methods(
        VALIDATION_FACTORIES,
        &["extend", "extendImplicit", "extendDependent"],
        "extension",
        callback("validate"),
    ),
    methods(
        VALIDATION_FACTORIES,
        &["replacer"],
        "replacer",
        callback("replace"),
    ),
    methods(
        VIEW_FACTORIES,
        &["composer"],
        "callback",
        callback("compose"),
    ),
    methods(VIEW_FACTORIES, &["creator"], "callback", callback("create")),
    methods(
        PIPELINES,
        &["through", "pipe"],
        "pipes",
        Handling::Invokes(Invokable::Pipe),
    ),
    methods(
        BUS_DISPATCHERS,
        &["pipeThrough"],
        "pipes",
        Handling::Invokes(Invokable::Pipe),
    ),
    methods(
        BUS_DISPATCHERS,
        &["map"],
        "map",
        Handling::Invokes(Invokable::Handler),
    ),
    methods(
        RESPONSE_FACTORIES,
        &["json", "jsonp"],
        "data",
        Handling::Encodes(Encoding::Data),
    ),
    methods(
        RESPONSE_FACTORIES,
        &["make"],
        "content",
        Handling::Encodes(Encoding::Content),
    ),
    methods(
        &[JSON_RESPONSE],
        &[CONSTRUCTOR, "setData"],
        "data",
        Handling::Encodes(Encoding::Data),
    ),
    methods(
        &[RESPONSE],
        &[CONSTRUCTOR, "setContent"],
        "content",
        Handling::Encodes(Encoding::Content),
    ),
    Convention {
        owner: Owner::Function("response"),
        parameter: "content",
        handling: Handling::Encodes(Encoding::Content),
    },
];

pub(crate) fn names_member(member: &str) -> bool {
    return member.eq_ignore_ascii_case(CONSTRUCTOR)
        || CONVENTIONS.iter().any(|convention| {
            return matches!(
                convention.owner,
                Owner::Methods { members, .. }
                    if members.iter().any(|listed| return listed.eq_ignore_ascii_case(member))
            );
        });
}

pub(crate) fn names_function(function: &str) -> bool {
    return CONVENTIONS.iter().any(|convention| {
        return matches!(
            convention.owner,
            Owner::Function(name) if name.eq_ignore_ascii_case(function)
        );
    });
}

fn serialises(member: &str) -> bool {
    let encodings = [
        Encoding::Data,
        Encoding::Content,
        Encoding::Route,
        Encoding::Items,
        Encoding::Arrayed,
        Encoding::Encoded,
    ];
    return encodings
        .iter()
        .flat_map(|encoding| return possible(*encoding).iter())
        .chain(CHAINS.iter().flat_map(|chain| return chain.callees.iter()))
        .any(|serialiser| return serialiser.eq_ignore_ascii_case(member));
}

const fn reaches(handling: Handling, member: &str, serialiser: bool) -> bool {
    return match handling {
        Handling::Invokes(Invokable::Callback { default, .. }) => {
            default.eq_ignore_ascii_case(member)
        }
        Handling::Invokes(Invokable::Action) => INVOKE.eq_ignore_ascii_case(member),
        Handling::Invokes(Invokable::Pipe | Invokable::Handler) => {
            HANDLE.eq_ignore_ascii_case(member) || INVOKE.eq_ignore_ascii_case(member)
        }
        Handling::Encodes(_) => serialiser,
    };
}

pub(crate) fn words(member: &str, responded: &[&'static str]) -> Vec<&'static str> {
    let serialiser = serialises(member);
    let mut words = Vec::new();
    for convention in CONVENTIONS
        .iter()
        .filter(|convention| return reaches(convention.handling, member, serialiser))
    {
        match convention.owner {
            Owner::Function(name) => words.push(name),
            Owner::Methods { members, .. } => words.extend(members.iter().map(|listed| {
                if listed.eq_ignore_ascii_case(CONSTRUCTOR) {
                    return NEW;
                }
                return *listed;
            })),
        }
    }
    if serialiser {
        words.extend(responded);
    }
    return words;
}

pub(crate) fn pipes(member: &str) -> bool {
    return CONVENTIONS.iter().any(|convention| {
        return convention.handling == Handling::Invokes(Invokable::Pipe)
            && matches!(
                convention.owner,
                Owner::Methods { members, .. }
                    if members.iter().any(|listed| return listed.eq_ignore_ascii_case(member))
            );
    });
}

struct Chain {
    declaring: &'static str,
    caller: &'static str,
    callees: &'static [&'static str],
}

const CHAINS: [Chain; 8] = [
    Chain {
        declaring: MODEL,
        caller: "toPrettyJson",
        callees: &[TO_JSON],
    },
    Chain {
        declaring: MODEL,
        caller: TO_STRING,
        callees: &[TO_JSON],
    },
    Chain {
        declaring: MODEL,
        caller: TO_JSON,
        callees: &[JSON_SERIALIZE],
    },
    Chain {
        declaring: MODEL,
        caller: JSON_SERIALIZE,
        callees: &[TO_ARRAY],
    },
    Chain {
        declaring: MODEL,
        caller: TO_ARRAY,
        callees: &["attributesToArray", "relationsToArray"],
    },
    Chain {
        declaring: ENUMERATES_VALUES,
        caller: "toPrettyJson",
        callees: &[TO_JSON],
    },
    Chain {
        declaring: ENUMERATES_VALUES,
        caller: TO_STRING,
        callees: &[TO_JSON],
    },
    Chain {
        declaring: ENUMERATES_VALUES,
        caller: TO_JSON,
        callees: &[JSON_SERIALIZE],
    },
];

fn declares(hierarchy: Hierarchy<'_>, class: &str, member: &str, declaring: &str) -> bool {
    return hierarchy
        .codebase()
        .get_declaring_method_class(class.as_bytes(), member.as_bytes())
        .is_some_and(|found| return found.as_bytes().eq_ignore_ascii_case(declaring.as_bytes()));
}

pub(crate) fn chained(hierarchy: Hierarchy<'_>, class: &str, members: &[&str]) -> Vec<String> {
    let mut reached: Vec<String> = members
        .iter()
        .map(|member| return (*member).to_owned())
        .collect();
    let mut index = 0;
    while let Some(member) = reached.get(index).cloned() {
        index = index.saturating_add(1);
        for chain in CHAINS.iter().filter(|chain| {
            return chain.caller.eq_ignore_ascii_case(&member)
                && declares(hierarchy, class, chain.caller, chain.declaring);
        }) {
            for callee in chain.callees {
                if !reached
                    .iter()
                    .any(|known| return known.eq_ignore_ascii_case(callee))
                {
                    reached.push((*callee).to_owned());
                }
            }
        }
    }
    return reached;
}

pub(crate) fn callers(hierarchy: Hierarchy<'_>, class: &str, member: &str) -> Vec<String> {
    let mut callers: Vec<String> = CHAINS
        .iter()
        .map(|chain| return chain.caller)
        .filter(|caller| return !caller.eq_ignore_ascii_case(member))
        .filter(|caller| {
            return chained(hierarchy, class, &[caller])
                .iter()
                .any(|reached| return reached.eq_ignore_ascii_case(member));
        })
        .map(str::to_owned)
        .collect();
    callers.sort();
    callers.dedup();
    return callers;
}

pub(crate) const fn possible(encoding: Encoding) -> &'static [&'static str] {
    return match encoding {
        Encoding::Data | Encoding::Items => &[TO_JSON, JSON_SERIALIZE, TO_ARRAY],
        Encoding::Content | Encoding::Route => {
            &[TO_JSON, JSON_SERIALIZE, TO_ARRAY, RENDER, TO_STRING]
        }
        Encoding::Arrayed => &[TO_ARRAY],
        Encoding::Encoded => &[JSON_SERIALIZE],
    };
}

fn stringable(hierarchy: Hierarchy<'_>, class: &str) -> bool {
    return hierarchy
        .codebase()
        .method_exists(class.as_bytes(), TO_STRING.as_bytes());
}

pub(crate) fn entries(
    hierarchy: Hierarchy<'_>,
    class: &str,
    encoding: Encoding,
) -> Vec<&'static str> {
    let is = |family: &str| return hierarchy.is(class, family);
    let data = || {
        if is(JSONABLE) {
            return vec![TO_JSON];
        }
        if is(JSON_SERIALIZABLE) {
            return vec![JSON_SERIALIZE];
        }
        if is(ARRAYABLE) {
            return vec![TO_ARRAY];
        }
        return Vec::new();
    };
    let content = || {
        if is(JSONABLE) {
            return vec![TO_JSON];
        }
        if is(ARRAYABLE) {
            return vec![TO_ARRAY];
        }
        if is(JSON_SERIALIZABLE) {
            return vec![JSON_SERIALIZE];
        }
        if is(ARRAY_OBJECT) {
            return Vec::new();
        }
        if is(RENDERABLE) {
            return vec![RENDER];
        }
        if stringable(hierarchy, class) {
            return vec![TO_STRING];
        }
        return Vec::new();
    };
    return match encoding {
        Encoding::Data => data(),
        Encoding::Content => content(),
        Encoding::Route => {
            if is(RESPONSABLE) || is(PSR_RESPONSE) {
                Vec::new()
            } else if is(MODEL) {
                vec![TO_JSON, TO_STRING]
            } else if stringable(hierarchy, class) {
                vec![TO_STRING]
            } else if is(SYMFONY_RESPONSE) {
                Vec::new()
            } else if is(ARRAYABLE)
                || is(JSONABLE)
                || is(ARRAY_OBJECT)
                || is(JSON_SERIALIZABLE)
                || is(STANDARD_OBJECT)
            {
                data()
            } else {
                content()
            }
        }
        Encoding::Items => {
            if is(JSON_SERIALIZABLE) {
                vec![JSON_SERIALIZE]
            } else if is(JSONABLE) {
                vec![TO_JSON]
            } else if is(ARRAYABLE) {
                vec![TO_ARRAY]
            } else {
                Vec::new()
            }
        }
        Encoding::Arrayed => {
            if is(ARRAYABLE) {
                vec![TO_ARRAY]
            } else {
                Vec::new()
            }
        }
        Encoding::Encoded => {
            if is(JSON_SERIALIZABLE) {
                vec![JSON_SERIALIZE]
            } else {
                Vec::new()
            }
        }
    };
}

pub(crate) fn item_encoding(reached: &[String]) -> Option<Encoding> {
    let named = |member: &str| {
        return reached
            .iter()
            .any(|reached| return reached.eq_ignore_ascii_case(member));
    };
    if named(JSON_SERIALIZE) {
        return Some(Encoding::Items);
    }
    if named(TO_ARRAY) {
        return Some(Encoding::Arrayed);
    }
    return None;
}
