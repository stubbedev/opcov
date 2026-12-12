use std::borrow::Cow;

use mago_codex::metadata::CodebaseMetadata;
use mago_codex::metadata::attribute::AttributeMetadata;
use mago_codex::metadata::function_like::FunctionLikeMetadata;
use mago_codex::metadata::parameter::FunctionLikeParameterMetadata;
use mago_codex::metadata::property::PropertyMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::comparator::ComparisonResult;
use mago_codex::ttype::comparator::union_comparator::is_contained_by;
use mago_codex::ttype::union::TUnion;
use mago_codex::visibility::Visibility;
use mago_word::word;

use super::models::declares;
use super::{Feature, Framework, Member, listed, same};
use crate::facts::{CONSTRUCTOR, flattened_atomics};
use crate::hierarchy::{Access, Hierarchy};
use crate::laravel::{Mapping, descendants};
use crate::sites::{Arity, Calling};
use crate::syntax::short_name;
use crate::target::{Resolution, Unknown};
use crate::triggers::{Cause, Edge, Moment, Occasion, Occurrence, Passes, Trigger};
use crate::types::{Classes, literal_strings, union_of};

const BASE_DATA: &str = "Spatie\\LaravelData\\Contracts\\BaseData";
const CREATION_CONTEXT: &str = "Spatie\\LaravelData\\Support\\Creation\\CreationContext";
const REQUEST: &str = "Illuminate\\Http\\Request";
const CAST: &str = "Spatie\\LaravelData\\Casts\\Cast";
const CASTABLE: &str = "Spatie\\LaravelData\\Casts\\Castable";
const TRANSFORMER: &str = "Spatie\\LaravelData\\Transformers\\Transformer";
const WITH_CAST: &str = "Spatie\\LaravelData\\Attributes\\WithCast";
const WITH_CASTABLE: &str = "Spatie\\LaravelData\\Attributes\\WithCastable";
const WITH_TRANSFORMER: &str = "Spatie\\LaravelData\\Attributes\\WithTransformer";
const WITH_CAST_AND_TRANSFORMER: &str = "Spatie\\LaravelData\\Attributes\\WithCastAndTransformer";
const DATA_COLLECTION_OF: &str = "Spatie\\LaravelData\\Attributes\\DataCollectionOf";

const FROM: &str = "from";
const OPTIONAL: &str = "optional";
const VALIDATE_AND_CREATE: &str = "validateAndCreate";
const COLLECT: &str = "collect";
const COLLECTION: &str = "collection";
const FACTORY: &str = "factory";
const VALIDATES: [&str; 2] = ["validate", "getValidationRules"];
const CREATES: [&str; 4] = [FROM, OPTIONAL, VALIDATE_AND_CREATE, COLLECT];
const UNMAGICAL: [&str; 3] = [FROM, COLLECT, COLLECTION];
const TO_RESPONSE: &str = "toResponse";
const TRANSFORMS: [&str; 6] = [
    "transform",
    "toArray",
    "toJson",
    "jsonSerialize",
    "all",
    TO_RESPONSE,
];
const CAST_METHODS: [&str; 2] = ["cast", CONSTRUCTOR];
const CASTABLE_METHODS: [&str; 1] = ["dataCastUsing"];
const TRANSFORMER_METHODS: [&str; 2] = ["transform", CONSTRUCTOR];

pub(super) static PASSED: &[&[&str]] = &[&CREATES];

static STAGES: [(&[&str], Stage); 7] = [
    (&["pipeline", "normalizers"], Stage::Resolved),
    (&["prepareForPipeline"], Stage::Piped),
    (&[CONSTRUCTOR], Stage::Constructed),
    (&["authorize"], Stage::Authorized),
    (
        &[
            "rules",
            "messages",
            "attributes",
            "stopOnFirstFailure",
            "withValidator",
            "redirect",
            "redirectRoute",
            "errorBag",
        ],
        Stage::Validated,
    ),
    (
        &[
            "with",
            "defaultWrap",
            "includeProperties",
            "excludeProperties",
            "onlyProperties",
            "exceptProperties",
        ],
        Stage::Transformed,
    ),
    (
        &[
            "allowedRequestIncludes",
            "allowedRequestExcludes",
            "allowedRequestOnly",
            "allowedRequestExcept",
            "calculateResponseStatus",
        ],
        Stage::Responded,
    ),
];

pub(super) static FEATURE: Feature = Feature {
    rules: &[hooks, casts],
    creators: &[],
    callers: &[],
};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Stage {
    Magic,
    Collecting,
    Resolved,
    Piped,
    Constructed,
    Authorized,
    Validated,
    Transformed,
    Responded,
}

impl Stage {
    const fn nests(self) -> bool {
        return !matches!(self, Self::Authorized | Self::Responded);
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Depth {
    Direct,
    Nested,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct DataUse {
    data: String,
    method: Option<String>,
    stage: Stage,
    depth: Depth,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum Acceptance {
    Never,
    Maybe,
    Sure,
}

impl Acceptance {
    const fn resolution(self) -> Option<Resolution> {
        return match self {
            Self::Never => None,
            Self::Maybe => Some(Resolution::ByName),
            Self::Sure => Some(Resolution::Typed),
        };
    }
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Validation {
    OnRequest,
    Always,
}

struct Payloads<'p> {
    types: Vec<Option<Cow<'p, TUnion>>>,
    arity: Arity,
}

impl Payloads<'_> {
    const fn unknown() -> Self {
        return Self {
            types: Vec::new(),
            arity: Arity::AtLeast,
        };
    }
}

enum Entry<'e> {
    Creating {
        payloads: Payloads<'e>,
        validation: Validation,
    },
    Collecting {
        items: Option<&'e TUnion>,
        into: bool,
    },
    Validating,
    Transforming {
        responds: bool,
    },
}

impl Entry<'_> {
    const fn edge(&self) -> Edge {
        return match self {
            Self::Creating { .. } | Self::Collecting { .. } | Self::Validating => Edge::Class,
            Self::Transforming { .. } => Edge::Both,
        };
    }

    const fn opens_to(&self, call: Option<Calling>) -> bool {
        return self.edge().opens(call);
    }
}

fn both(left: Option<Resolution>, right: Option<Resolution>) -> Option<Resolution> {
    return Some(left?.max(right?));
}

fn object(class: &str) -> TUnion {
    return TUnion::from_atomic(TAtomic::Object(TObject::Named(TNamedObject::new(word(
        class,
    )))));
}

fn accepts(
    codebase: &CodebaseMetadata,
    argument: Option<&TUnion>,
    parameter: Option<&TUnion>,
) -> Acceptance {
    let Some(parameter) = parameter else {
        return Acceptance::Sure;
    };
    let Some(argument) = argument else {
        return Acceptance::Maybe;
    };
    let mut accepted = Acceptance::Never;
    let mut all = true;
    for atomic in argument.types.iter() {
        if matches!(atomic, TAtomic::Mixed(_) | TAtomic::GenericParameter(_)) {
            accepted = accepted.max(Acceptance::Maybe);
            all = false;
            continue;
        }
        let mut comparison = ComparisonResult::new();
        let single = TUnion::from_atomic(atomic.clone());
        if is_contained_by(
            codebase,
            &single,
            parameter,
            false,
            false,
            false,
            &mut comparison,
        ) {
            accepted = Acceptance::Sure.max(accepted);
            continue;
        }
        all = false;
        if comparison.type_coerced == Some(true) {
            accepted = accepted.max(Acceptance::Maybe);
        }
    }
    return if all || accepted == Acceptance::Never {
        accepted
    } else {
        Acceptance::Maybe
    };
}

fn declared(parameter: &FunctionLikeParameterMetadata) -> Option<&TUnion> {
    return parameter
        .type_declaration_metadata
        .as_ref()
        .map(|declared| return &declared.type_union);
}

fn contextual(parameter: &FunctionLikeParameterMetadata) -> bool {
    return declared(parameter).is_some_and(|union| {
        return union.types.iter().all(|atomic| {
            return matches!(
                atomic,
                TAtomic::Object(TObject::Named(named))
                    if same(&named.name.to_string(), CREATION_CONTEXT)
            );
        });
    });
}

fn takes(
    codebase: &CodebaseMetadata,
    function: &FunctionLikeMetadata,
    payloads: &Payloads<'_>,
) -> Acceptance {
    let parameters: Vec<&FunctionLikeParameterMetadata> = function
        .parameters
        .iter()
        .filter(|parameter| return !contextual(parameter))
        .collect();
    if payloads.types.len() > parameters.len() {
        return Acceptance::Never;
    }
    let mut acceptance = match payloads.arity {
        Arity::Exact => Acceptance::Sure,
        Arity::AtLeast => Acceptance::Maybe,
    };
    for (position, parameter) in parameters.iter().enumerate() {
        let taken = match (payloads.types.get(position), payloads.arity) {
            (Some(payload), _) => accepts(codebase, payload.as_deref(), declared(parameter)),
            (None, Arity::AtLeast) => Acceptance::Maybe,
            (None, Arity::Exact) if parameter.flags.has_default() => Acceptance::Sure,
            (None, Arity::Exact) => Acceptance::Never,
        };
        acceptance = acceptance.min(taken);
    }
    return acceptance;
}

fn magical(function: &FunctionLikeMetadata, prefix: &str) -> bool {
    let name = function.original_name.to_string();
    let callable = function
        .method_metadata
        .as_ref()
        .is_some_and(|method| return method.is_static && method.visibility == Visibility::Public);
    let typed = same(prefix, FROM) || function.return_type_declaration_metadata.is_some();
    return callable && typed && name.starts_with(prefix) && !UNMAGICAL.contains(&name.as_str());
}

fn depth(hierarchy: Hierarchy<'_>, class: &str, declaring: &str) -> usize {
    let codebase = hierarchy.codebase();
    let mut current = Some(class.to_owned());
    let mut level = 0_usize;
    while let Some(at) = current {
        if same(&at, declaring) || hierarchy.uses_trait(&at, declaring) {
            return level;
        }
        level = level.saturating_add(1);
        current = codebase
            .get_class_like(at.as_bytes())
            .and_then(|metadata| return metadata.direct_parent_class)
            .map(|parent| return parent.to_string());
    }
    return level;
}

fn creators<'c>(
    hierarchy: Hierarchy<'c>,
    class: &str,
    prefix: &str,
) -> Vec<&'c FunctionLikeMetadata> {
    let codebase = hierarchy.codebase();
    let Some(metadata) = codebase.get_class_like(class.as_bytes()) else {
        return Vec::new();
    };
    let mut found: Vec<(usize, u32, &FunctionLikeMetadata)> = metadata
        .declaring_method_ids
        .values()
        .filter_map(|identifier| {
            let function = codebase.get_method_by_id(identifier)?;
            if !magical(function, prefix) {
                return None;
            }
            let declaring = identifier.get_class_name().to_string();
            return Some((
                depth(hierarchy, class, &declaring),
                function.span.start.offset,
                function,
            ));
        })
        .collect();
    found.sort_by(|left, right| {
        return (left.0, left.1, left.2.name).cmp(&(right.0, right.1, right.2.name));
    });
    return found
        .into_iter()
        .map(|(_, _, function)| return function)
        .collect();
}

fn selected(
    hierarchy: Hierarchy<'_>,
    class: &str,
    prefix: &str,
    payloads: &Payloads<'_>,
) -> Vec<(String, Acceptance)> {
    let codebase = hierarchy.codebase();
    let mut chosen = Vec::new();
    for function in creators(hierarchy, class, prefix) {
        let acceptance = takes(codebase, function, payloads);
        if acceptance == Acceptance::Never {
            continue;
        }
        chosen.push((function.original_name.to_string(), acceptance));
        if acceptance == Acceptance::Sure {
            break;
        }
    }
    return chosen;
}

fn chosen(selection: &[(String, Acceptance)], method: Option<&str>) -> Option<Resolution> {
    let method = method?;
    return selection
        .iter()
        .find(|(name, _)| return same(name, method))
        .and_then(|(_, acceptance)| return acceptance.resolution());
}

fn request(codebase: &CodebaseMetadata, payloads: &Payloads<'_>) -> Acceptance {
    let request = object(REQUEST);
    let given = payloads
        .types
        .iter()
        .map(|payload| return accepts(codebase, payload.as_deref(), Some(&request)))
        .max()
        .unwrap_or(Acceptance::Never);
    return match payloads.arity {
        Arity::Exact => given,
        Arity::AtLeast => given.max(Acceptance::Maybe),
    };
}

impl DataUse {
    fn subject(&self, hierarchy: Hierarchy<'_>, class: &str) -> bool {
        let method = match self.depth {
            Depth::Direct => self.method.as_deref(),
            Depth::Nested => None,
        };
        return declares(hierarchy, class, &self.data, method);
    }

    fn creation(
        &self,
        hierarchy: Hierarchy<'_>,
        class: &str,
        payloads: &Payloads<'_>,
        validation: Validation,
    ) -> Option<Resolution> {
        let selection = selected(hierarchy, class, FROM, payloads);
        let magic = selection
            .iter()
            .map(|(_, acceptance)| return *acceptance)
            .max()
            .unwrap_or(Acceptance::Never);
        let request = request(hierarchy.codebase(), payloads);
        let piped = match (magic, request) {
            (Acceptance::Sure, _) => request.resolution(),
            (Acceptance::Maybe, Acceptance::Sure) | (Acceptance::Never, _) => {
                Some(Resolution::Typed)
            }
            (Acceptance::Maybe, _) => Some(Resolution::ByName),
        };
        return match self.stage {
            Stage::Magic => chosen(&selection, self.method.as_deref()),
            Stage::Resolved => Some(Resolution::Typed),
            Stage::Piped => piped,
            Stage::Constructed => match magic {
                Acceptance::Sure => None,
                Acceptance::Maybe => Some(Resolution::ByName),
                Acceptance::Never => Some(Resolution::Typed),
            },
            Stage::Authorized => both(piped, request.resolution()),
            Stage::Validated => both(
                piped,
                match validation {
                    Validation::Always => Some(Resolution::Typed),
                    Validation::OnRequest => request.resolution().or(Some(Resolution::ByName)),
                },
            ),
            Stage::Collecting | Stage::Transformed | Stage::Responded => None,
        };
    }

    fn collection(
        &self,
        hierarchy: Hierarchy<'_>,
        class: &str,
        items: Option<&TUnion>,
        into: bool,
    ) -> Option<Resolution> {
        if self.stage == Stage::Collecting {
            let payloads = Payloads {
                types: vec![items.map(Cow::Borrowed)],
                arity: Arity::Exact,
            };
            let mut selection = selected(hierarchy, class, COLLECT, &payloads);
            if into {
                for (_, acceptance) in &mut selection {
                    *acceptance = (*acceptance).min(Acceptance::Maybe);
                }
            }
            return chosen(&selection, self.method.as_deref());
        }
        let item = items.and_then(|items| {
            let mut atomics = Vec::new();
            flattened_atomics(items, &mut atomics);
            return union_of(atomics).map(Cow::Owned);
        });
        let payloads = Payloads {
            types: vec![item],
            arity: Arity::Exact,
        };
        return self.creation(hierarchy, class, &payloads, Validation::OnRequest);
    }

    fn entered(
        &self,
        hierarchy: Hierarchy<'_>,
        class: &str,
        entry: &Entry<'_>,
    ) -> Option<Resolution> {
        return match entry {
            Entry::Creating {
                payloads,
                validation,
            } => self.creation(hierarchy, class, payloads, *validation),
            Entry::Collecting { items, into } => self.collection(hierarchy, class, *items, *into),
            Entry::Validating => (self.stage == Stage::Validated).then_some(Resolution::Typed),
            Entry::Transforming { responds } => match self.stage {
                Stage::Transformed => Some(Resolution::Typed),
                Stage::Responded => responds.then_some(Resolution::Typed),
                Stage::Magic
                | Stage::Collecting
                | Stage::Resolved
                | Stage::Piped
                | Stage::Constructed
                | Stage::Authorized
                | Stage::Validated => None,
            },
        };
    }

    fn over(
        &self,
        hierarchy: Hierarchy<'_>,
        subjects: &Classes,
        entry: &Entry<'_>,
        call: Option<Calling>,
    ) -> Option<Resolution> {
        if !entry.opens_to(call) {
            return None;
        }
        let reached = subjects
            .known()
            .iter()
            .filter(|class| return self.subject(hierarchy, class))
            .filter_map(|class| return self.entered(hierarchy, class, entry))
            .min();
        if reached.is_some() || !subjects.is_open() {
            return reached;
        }
        return self
            .entered(hierarchy, &self.data, entry)
            .map(|_| return Resolution::Unresolved(Unknown::Receiver));
    }

    fn passed(&self, hierarchy: Hierarchy<'_>, passes: &Passes<'_>) -> Option<Resolution> {
        let member = passes.member;
        let entry =
            if same(member, FROM) || same(member, OPTIONAL) || same(member, VALIDATE_AND_CREATE) {
                Entry::Creating {
                    payloads: Payloads {
                        types: passes
                            .arguments
                            .iter()
                            .map(|argument| return argument.value.as_ref().map(Cow::Borrowed))
                            .collect(),
                        arity: passes.arity,
                    },
                    validation: if same(member, VALIDATE_AND_CREATE) {
                        Validation::Always
                    } else {
                        Validation::OnRequest
                    },
                }
            } else if same(member, COLLECT) {
                Entry::Collecting {
                    items: passes
                        .arguments
                        .first()
                        .and_then(|items| return items.value.as_ref()),
                    into: passes.arguments.len() > 1 || passes.arity == Arity::AtLeast,
                }
            } else {
                return None;
            };
        return self.over(hierarchy, passes.receivers, &entry, Some(passes.calling));
    }

    fn called(
        &self,
        hierarchy: Hierarchy<'_>,
        member: &str,
        calling: Calling,
        receivers: &Classes,
    ) -> Option<Resolution> {
        return match calling {
            Calling::Class if same(member, FACTORY) => self
                .over(
                    hierarchy,
                    receivers,
                    &Entry::Creating {
                        payloads: Payloads::unknown(),
                        validation: Validation::OnRequest,
                    },
                    Some(calling),
                )
                .map(|_| return Resolution::ByName),
            Calling::Class if listed(&VALIDATES, member) => {
                self.over(hierarchy, receivers, &Entry::Validating, Some(calling))
            }
            Calling::Object if listed(&TRANSFORMS, member) => self.over(
                hierarchy,
                receivers,
                &Entry::Transforming {
                    responds: same(member, TO_RESPONSE),
                },
                Some(calling),
            ),
            Calling::Class | Calling::Object => None,
        };
    }

    fn met(
        &self,
        hierarchy: Hierarchy<'_>,
        moment: Moment,
        classes: &Classes,
    ) -> Option<Resolution> {
        let request = object(REQUEST);
        let entry = match moment {
            Moment::Resolved => Entry::Creating {
                payloads: Payloads {
                    types: vec![Some(Cow::Borrowed(&request))],
                    arity: Arity::Exact,
                },
                validation: Validation::OnRequest,
            },
            Moment::Responded => Entry::Transforming { responds: true },
            Moment::Thrown | Moment::Reported | Moment::Collected => return None,
        };
        return self.over(hierarchy, classes, &entry, None);
    }

    pub(crate) fn reached(
        &self,
        hierarchy: Hierarchy<'_>,
        occurrence: &Occurrence<'_>,
        scope: Option<&str>,
    ) -> Option<Resolution> {
        let reached = match occurrence {
            Occurrence::Met { .. }
                if scope.is_some_and(|scope| return implements_data(hierarchy, scope)) =>
            {
                None
            }
            Occurrence::Passed(passes) => self.passed(hierarchy, passes),
            Occurrence::Called {
                member,
                calling,
                receivers,
                ..
            } => self.called(hierarchy, member, *calling, receivers),
            Occurrence::Met {
                moment,
                classes,
                resolution,
            } => self
                .met(hierarchy, *moment, classes)
                .map(|reached| return reached.max(*resolution)),
            Occurrence::Created(_)
            | Occurrence::Named { .. }
            | Occurrence::Implied(_)
            | Occurrence::Read { .. }
            | Occurrence::Forwarded { .. }
            | Occurrence::Requested(_) => None,
        }?;
        return Some(match self.depth {
            Depth::Direct => reached,
            Depth::Nested if reached.unknown().is_some() => reached,
            Depth::Nested => Resolution::ByName,
        });
    }

    pub(crate) fn needles(&self, codebase: &CodebaseMetadata) -> Vec<String> {
        return CREATES
            .iter()
            .chain(&VALIDATES)
            .chain(&TRANSFORMS)
            .chain(&[FACTORY])
            .chain(Moment::Responded.words())
            .map(|needle| return (*needle).to_owned())
            .chain(std::iter::once(short_name(&self.data).to_owned()))
            .chain(
                descendants(codebase, self.data.as_bytes())
                    .into_iter()
                    .map(|descendant| return short_name(&descendant.to_string()).to_owned()),
            )
            .collect();
    }
}

fn implements_data(hierarchy: Hierarchy<'_>, class: &str) -> bool {
    return hierarchy.exists(BASE_DATA)
        && hierarchy
            .codebase()
            .class_implements(class.as_bytes(), BASE_DATA.as_bytes());
}

fn stage_of(function: &FunctionLikeMetadata) -> Option<Stage> {
    if magical(function, FROM) {
        return Some(Stage::Magic);
    }
    if magical(function, COLLECT) {
        return Some(Stage::Collecting);
    }
    let name = function.original_name.to_string();
    return STAGES
        .iter()
        .find(|(members, _)| return listed(members, &name))
        .map(|(_, stage)| return *stage);
}

fn public_properties<'c>(codebase: &'c CodebaseMetadata, class: &str) -> Vec<&'c PropertyMetadata> {
    let Some(metadata) = codebase.get_class_like(class.as_bytes()) else {
        return Vec::new();
    };
    return metadata
        .declaring_property_ids
        .keys()
        .filter_map(|name| {
            return codebase.get_declaring_property(class.as_bytes(), name.as_bytes());
        })
        .filter(|property| {
            return property.read_visibility == Visibility::Public && !property.flags.is_static();
        })
        .collect();
}

fn attributed(attributes: &[AttributeMetadata], names: &[&str]) -> Vec<String> {
    return attributes
        .iter()
        .filter(|attribute| {
            return names
                .iter()
                .any(|name| return same(&attribute.name.to_string(), name));
        })
        .filter_map(|attribute| return attribute.arguments.first()?.value_type.as_ref())
        .flat_map(literal_strings)
        .collect();
}

fn named_classes(union: &TUnion, found: &mut Vec<String>) {
    let mut atomics = Vec::new();
    flattened_atomics(union, &mut atomics);
    for atomic in atomics {
        if let TAtomic::Object(TObject::Named(named)) = atomic {
            found.push(named.name.to_string());
            for parameter in named.get_type_parameters().into_iter().flatten() {
                named_classes(parameter, found);
            }
        }
    }
}

fn nested(framework: Framework<'_>, class: &str) -> Vec<String> {
    let mut found = Vec::new();
    for property in public_properties(framework.codebase(), class) {
        if let Some(typed) = property
            .type_metadata
            .as_ref()
            .or(property.type_declaration_metadata.as_ref())
        {
            named_classes(&typed.type_union, &mut found);
        }
        found.extend(attributed(&property.attributes, &[DATA_COLLECTION_OF]));
    }
    found.retain(|name| return implements_data(framework.hierarchy, name));
    found.sort();
    found.dedup();
    return found;
}

fn data_classes(codebase: &CodebaseMetadata) -> Vec<String> {
    return descendants(codebase, BASE_DATA.as_bytes())
        .into_iter()
        .map(|class| return class.to_string())
        .collect();
}

fn outers(framework: Framework<'_>, class: &str, method: Option<&str>) -> Vec<String> {
    let hierarchy = framework.hierarchy;
    let nesting: Vec<(String, Vec<String>)> = data_classes(framework.codebase())
        .into_iter()
        .map(|outer| {
            let inner = nested(framework, &outer);
            return (outer, inner);
        })
        .collect();
    let mut found: Vec<String> = Vec::new();
    let mut frontier: Vec<(String, Option<String>)> =
        vec![(class.to_owned(), method.map(str::to_owned))];
    while let Some((inner, method)) = frontier.pop() {
        for (outer, types) in &nesting {
            if found.contains(outer) {
                continue;
            }
            if types
                .iter()
                .any(|nested| return declares(hierarchy, nested, &inner, method.as_deref()))
            {
                found.push(outer.clone());
                frontier.push((outer.clone(), None));
            }
        }
    }
    found.sort();
    return found;
}

fn uses(framework: Framework<'_>, data: &str, method: Option<&str>, stage: Stage) -> Vec<Occasion> {
    let mut occasions = vec![Occasion::Data(DataUse {
        data: data.to_owned(),
        method: method.map(str::to_owned),
        stage,
        depth: Depth::Direct,
    })];
    if stage.nests() {
        occasions.extend(outers(framework, data, method).into_iter().map(|outer| {
            return Occasion::Data(DataUse {
                data: outer,
                method: None,
                stage,
                depth: Depth::Nested,
            });
        }));
    }
    return occasions;
}

fn lifecycle(occasions: Vec<Occasion>) -> Vec<Trigger> {
    return vec![Trigger {
        cause: Cause::Lifecycle,
        occasions,
        resolution: Resolution::Typed,
    }];
}

fn hooks(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared || !implements_data(framework.hierarchy, member.class) {
        return Vec::new();
    }
    let Some(stage) = framework
        .codebase()
        .get_declaring_method(member.class.as_bytes(), member.method.as_bytes())
        .and_then(stage_of)
    else {
        return Vec::new();
    };
    return lifecycle(uses(framework, member.class, Some(member.method), stage));
}

fn owners(framework: Framework<'_>, member: &Member<'_>, attributes: &[&str]) -> Vec<String> {
    let hierarchy = framework.hierarchy;
    let codebase = framework.codebase();
    let mut found: Vec<String> = data_classes(codebase)
        .into_iter()
        .filter(|data| {
            return public_properties(codebase, data).iter().any(|property| {
                return attributed(&property.attributes, attributes)
                    .iter()
                    .any(|named| {
                        return declares(hierarchy, named, member.class, Some(member.method));
                    });
            });
        })
        .collect();
    found.sort();
    return found;
}

fn typed_owners(framework: Framework<'_>, from: &str) -> Vec<String> {
    let hierarchy = framework.hierarchy;
    let codebase = framework.codebase();
    if !hierarchy.exists(from) {
        return Vec::new();
    }
    let mut found: Vec<String> = data_classes(codebase)
        .into_iter()
        .filter(|data| {
            return public_properties(codebase, data).iter().any(|property| {
                let mut types = Vec::new();
                if let Some(declared) = &property.type_declaration_metadata {
                    named_classes(&declared.type_union, &mut types);
                }
                return types
                    .iter()
                    .any(|typed| return hierarchy.exists(typed) && hierarchy.is(typed, from));
            });
        })
        .collect();
    found.sort();
    return found;
}

fn casts(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared {
        return Vec::new();
    }
    let codebase = framework.codebase();
    let implements = |interface: &str| {
        return codebase.class_implements(member.class.as_bytes(), interface.as_bytes());
    };
    let mut occasions = Vec::new();
    let mut reach = |attributes: &[&str], global: &[Mapping], stage: Stage| {
        for owner in owners(framework, member, attributes) {
            occasions.extend(uses(framework, &owner, None, stage));
        }
        for mapping in global {
            if !declares(
                framework.hierarchy,
                &mapping.to,
                member.class,
                Some(member.method),
            ) {
                continue;
            }
            let Some(from) = &mapping.from else {
                occasions.push(Occasion::Data(DataUse {
                    data: BASE_DATA.to_owned(),
                    method: None,
                    stage,
                    depth: Depth::Nested,
                }));
                continue;
            };
            for owner in typed_owners(framework, from) {
                occasions.extend(uses(framework, &owner, None, stage));
            }
        }
    };
    if implements(CAST) && listed(&CAST_METHODS, member.method) {
        reach(
            &[WITH_CAST, WITH_CAST_AND_TRANSFORMER],
            framework.packages.casts(),
            Stage::Piped,
        );
    }
    if implements(CASTABLE) && listed(&CASTABLE_METHODS, member.method) {
        reach(&[WITH_CASTABLE], &[], Stage::Piped);
    }
    if implements(TRANSFORMER) && listed(&TRANSFORMER_METHODS, member.method) {
        reach(
            &[WITH_TRANSFORMER, WITH_CAST_AND_TRANSFORMER],
            framework.packages.transformers(),
            Stage::Transformed,
        );
    }
    if occasions.is_empty() {
        return Vec::new();
    }
    return lifecycle(occasions);
}
