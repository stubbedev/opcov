use std::borrow::Cow;

use mago_codex::visibility::Visibility;
use mago_word::ascii_lowercase_word;

use super::console::COMMAND;
use super::queue::{BUS_DISPATCHABLE, SHOULD_QUEUE};
use super::{Base, Callee, Feature, Framework, HANDLE, Hooked, INVOKE, Member, listed, same};
use crate::facts::{CONSTRUCTOR, Reference};
use crate::hierarchy::{Access, Hierarchy};
use crate::laravel::{Action, CONTAINER, rule_spellings};
use crate::routes::{RouteTable, Runs};
use crate::sites::Enclosing;
use crate::syntax::{Slot, short_name};
use crate::target::{Kind, Resolution, Target};
use crate::triggers::{
    Cause, Channel, Creation, Event, Moment, Occasion, Occurrence, Trigger, Whose, any_is,
};
use crate::types::{Classes, literal_strings};

const FORM_REQUEST: &str = "Illuminate\\Foundation\\Http\\FormRequest";
const VALIDATES_WHEN_RESOLVED: &str = "Illuminate\\Contracts\\Validation\\ValidatesWhenResolved";
const VALIDATES_WHEN_RESOLVED_TRAIT: &str = "Illuminate\\Validation\\ValidatesWhenResolvedTrait";
const VALIDATION_RULE: &str = "Illuminate\\Contracts\\Validation\\ValidationRule";
const INVOKABLE_RULE: &str = "Illuminate\\Contracts\\Validation\\InvokableRule";
const RULE: &str = "Illuminate\\Contracts\\Validation\\Rule";
const DATA_AWARE_RULE: &str = "Illuminate\\Contracts\\Validation\\DataAwareRule";
const VALIDATOR_AWARE_RULE: &str = "Illuminate\\Contracts\\Validation\\ValidatorAwareRule";
const THROWABLE: &str = "Throwable";
const RESPONSABLE: &str = "Illuminate\\Contracts\\Support\\Responsable";
const EXCEPTION_HANDLER: &str = "Illuminate\\Contracts\\Debug\\ExceptionHandler";
const HANDLER: &str = "Illuminate\\Foundation\\Exceptions\\Handler";
const JSON_RESOURCE: &str = "Illuminate\\Http\\Resources\\Json\\JsonResource";
const RESOURCE_COLLECTION: &str = "Illuminate\\Http\\Resources\\Json\\ResourceCollection";
const COLLECTS: &str = "Illuminate\\Http\\Resources\\Attributes\\Collects";
const COLLECTS_PROPERTY: &str = "$collects";
const COLLECTION_SUFFIX: &str = "Collection";
const RESOURCE_SUFFIX: &str = "Resource";
const USE_RESOURCE: &str = "Illuminate\\Database\\Eloquent\\Attributes\\UseResource";
const USE_RESOURCE_COLLECTION: &str =
    "Illuminate\\Database\\Eloquent\\Attributes\\UseResourceCollection";
const TRANSFORMS_TO_RESOURCE: &str =
    "Illuminate\\Database\\Eloquent\\Concerns\\TransformsToResource";
const TRANSFORMS_TO_RESOURCE_COLLECTION: &str =
    "Illuminate\\Support\\Traits\\TransformsToResourceCollection";
const MODELS_SEGMENT: &str = "\\Models";
const RESOURCES_SEGMENT: &str = "\\Http\\Resources\\";
const ROUTERS: [&str; 3] = [
    "Illuminate\\Routing\\Router",
    "Illuminate\\Routing\\RouteRegistrar",
    "Illuminate\\Support\\Facades\\Route",
];
const ROUTE_VERBS: [&str; 10] = [
    "get", "post", "put", "patch", "delete", "options", "any", "match", "fallback", "addRoute",
];
const APP_FACADE: &str = "Illuminate\\Support\\Facades\\App";
const CALL: &str = "call";
const RESOLVES: &[&str] = &["make", "makeWith", "get"];
const ABORTED: &[&str] = &[
    "Symfony\\Component\\HttpKernel\\Exception\\HttpException",
    "Symfony\\Component\\HttpKernel\\Exception\\NotFoundHttpException",
    "Illuminate\\Http\\Exceptions\\HttpResponseException",
];

const VALIDATED: &[&str] = &["validateResolved"];
const VALIDATES: &[&str] = &[
    "prepareForValidation",
    "passesAuthorization",
    "authorize",
    "failedAuthorization",
    "getValidatorInstance",
    "validator",
    "isPrecognitive",
    "failedValidation",
    "passedValidation",
];
const FORM_REQUEST_HOOKS: &[&str] = &[
    "setContainer",
    "setRedirector",
    "configureFromAttributes",
    "nearestClassWithAttribute",
    "withValidator",
    "after",
    "shouldFailOnUnknownFields",
    "validateNoUnknownFields",
    "setValidator",
    "createDefaultValidator",
    "validationRules",
    "rules",
    "validationData",
    "messages",
    "attributes",
    "filterPrecognitiveRules",
    "getRedirectUrl",
];
const EXCEPTION_REPORTS: &[&str] = &["report", "context", "getInnerException"];
const EXCEPTION_RENDERS: &[&str] = &["render"];
const HANDLER_REPORTS: &[&str] = &[
    "report",
    "mapException",
    "shouldntReport",
    "throttle",
    "reportThrowable",
    "newLogger",
    "mapLogLevel",
    "buildExceptionContext",
    "buildContextForException",
    "exceptionContext",
    "context",
];
const HANDLER_RENDERS: &[&str] = &[
    "render",
    "renderForConsole",
    "finalizeRenderedResponse",
    "prepareException",
    "renderViaCallbacks",
    "unauthenticated",
    "convertValidationExceptionToResponse",
    "invalid",
    "invalidJson",
    "shouldReturnJson",
    "renderExceptionResponse",
    "prepareResponse",
    "prepareJsonResponse",
    "isHttpException",
    "convertExceptionToResponse",
    "toIlluminateResponse",
    "renderHttpException",
    "renderExceptionContent",
    "renderExceptionWithCustomRenderer",
    "renderExceptionWithSymfony",
    "registerErrorViewPaths",
    "getHttpExceptionView",
    "convertExceptionToArray",
];
const HANDLED_REPORTS: &[&str] = &["report"];
const HANDLED_RENDERS: &[&str] = &["render", "renderForConsole"];
const TO_RESPONSE: &[&str] = &["toResponse"];
const RESOURCE_HOOKS: &[&str] = &[
    "toArray",
    "toAttributes",
    "resolveResourceData",
    "resolve",
    "with",
    "withResponse",
    "jsonOptions",
    "paginationInformation",
    "toResponse",
    "jsonSerialize",
];
const COLLECTED_HOOKS: &[&str] = &[
    CONSTRUCTOR,
    "toArray",
    "toAttributes",
    "resolveResourceData",
    "resolve",
];

const ON_RESOLVE: &[When] = &[When::Met(Moment::Resolved)];
const ON_THROW_OR_REPORT: &[When] = &[When::Met(Moment::Thrown), When::Met(Moment::Reported)];
const ON_THROW: &[When] = &[When::Met(Moment::Thrown)];
const ON_RESPONSE: &[When] = &[When::Met(Moment::Responded), When::Met(Moment::Thrown)];
const ON_CREATION: &[When] = &[When::Created];
const ON_RESPONDED: &[When] = &[When::Met(Moment::Responded)];

#[derive(Clone, Copy)]
enum When {
    Created,
    Met(Moment),
}

#[derive(Clone, Copy)]
enum Subject {
    Instance,
    Any,
}

struct Hook {
    hooked: Hooked,
    when: &'static [When],
    subject: Subject,
}

const fn hook(
    requires: &'static [Base],
    members: &'static [&'static str],
    when: &'static [When],
    subject: Subject,
) -> Hook {
    return Hook {
        hooked: Hooked { requires, members },
        when,
        subject,
    };
}

static HOOKS: [Hook; 16] = [
    hook(
        &[Base::Implements(VALIDATES_WHEN_RESOLVED)],
        VALIDATED,
        ON_RESOLVE,
        Subject::Instance,
    ),
    hook(
        &[Base::Uses(VALIDATES_WHEN_RESOLVED_TRAIT)],
        VALIDATES,
        ON_RESOLVE,
        Subject::Instance,
    ),
    hook(
        &[Base::Extends(FORM_REQUEST)],
        FORM_REQUEST_HOOKS,
        ON_RESOLVE,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(VALIDATION_RULE)],
        &["validate"],
        ON_CREATION,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(INVOKABLE_RULE)],
        &[INVOKE],
        ON_CREATION,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(RULE)],
        &["passes", "message"],
        ON_CREATION,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(DATA_AWARE_RULE)],
        &["setData"],
        ON_CREATION,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(VALIDATOR_AWARE_RULE)],
        &["setValidator"],
        ON_CREATION,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(THROWABLE)],
        EXCEPTION_REPORTS,
        ON_THROW_OR_REPORT,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(THROWABLE)],
        EXCEPTION_RENDERS,
        ON_THROW,
        Subject::Instance,
    ),
    hook(
        &[Base::Implements(RESPONSABLE)],
        TO_RESPONSE,
        ON_RESPONSE,
        Subject::Instance,
    ),
    hook(
        &[Base::Extends(JSON_RESOURCE)],
        RESOURCE_HOOKS,
        ON_RESPONDED,
        Subject::Instance,
    ),
    hook(
        &[Base::Extends(HANDLER)],
        HANDLER_REPORTS,
        ON_THROW_OR_REPORT,
        Subject::Any,
    ),
    hook(
        &[Base::Extends(HANDLER)],
        HANDLER_RENDERS,
        ON_THROW,
        Subject::Any,
    ),
    hook(
        &[Base::Implements(EXCEPTION_HANDLER)],
        HANDLED_REPORTS,
        ON_THROW_OR_REPORT,
        Subject::Any,
    ),
    hook(
        &[Base::Implements(EXCEPTION_HANDLER)],
        HANDLED_RENDERS,
        ON_THROW,
        Subject::Any,
    ),
];

enum Handed {
    Receivers,
    Names,
    Resource,
    Fixed(&'static [&'static str]),
}

struct Hand {
    callee: Callee,
    handed: Handed,
    yields: When,
}

static HANDS: [Hand; 10] = [
    Hand {
        callee: Callee::Function("app"),
        handed: Handed::Names,
        yields: When::Met(Moment::Resolved),
    },
    Hand {
        callee: Callee::Function("resolve"),
        handed: Handed::Names,
        yields: When::Met(Moment::Resolved),
    },
    Hand {
        callee: Callee::Method(CONTAINER, RESOLVES),
        handed: Handed::Names,
        yields: When::Met(Moment::Resolved),
    },
    Hand {
        callee: Callee::Method(APP_FACADE, RESOLVES),
        handed: Handed::Names,
        yields: When::Met(Moment::Resolved),
    },
    Hand {
        callee: Callee::Function("abort"),
        handed: Handed::Fixed(ABORTED),
        yields: When::Met(Moment::Thrown),
    },
    Hand {
        callee: Callee::Function("abort_if"),
        handed: Handed::Fixed(ABORTED),
        yields: When::Met(Moment::Thrown),
    },
    Hand {
        callee: Callee::Function("abort_unless"),
        handed: Handed::Fixed(ABORTED),
        yields: When::Met(Moment::Thrown),
    },
    Hand {
        callee: Callee::Method(JSON_RESOURCE, &["make"]),
        handed: Handed::Receivers,
        yields: When::Met(Moment::Responded),
    },
    Hand {
        callee: Callee::Method(TRANSFORMS_TO_RESOURCE, &["toResource"]),
        handed: Handed::Resource,
        yields: When::Met(Moment::Responded),
    },
    Hand {
        callee: Callee::Method(TRANSFORMS_TO_RESOURCE_COLLECTION, &["toResourceCollection"]),
        handed: Handed::Names,
        yields: When::Met(Moment::Collected),
    },
];

impl Hand {
    const fn responds(&self) -> bool {
        return matches!(
            self.yields,
            When::Met(Moment::Responded | Moment::Collected)
        );
    }
}

pub(crate) fn responds(member: &str) -> bool {
    return HANDS.iter().any(|hand| {
        return hand.responds()
            && matches!(hand.callee, Callee::Method(_, methods) if listed(methods, member));
    });
}

pub(crate) struct Handing {
    pub(crate) function: &'static str,
    pub(crate) position: usize,
    pub(crate) parameter: &'static str,
    pub(crate) moment: Moment,
}

const fn handing(
    function: &'static str,
    position: usize,
    parameter: &'static str,
    moment: Moment,
) -> Handing {
    return Handing {
        function,
        position,
        parameter,
        moment,
    };
}

pub(crate) static HANDINGS: [Handing; 8] = [
    handing("throw_if", 1, "exception", Moment::Thrown),
    handing("throw_unless", 1, "exception", Moment::Thrown),
    handing("report", 0, "exception", Moment::Reported),
    handing("report_if", 1, "exception", Moment::Reported),
    handing("report_unless", 1, "exception", Moment::Reported),
    handing("abort", 0, "code", Moment::Responded),
    handing("abort_if", 1, "code", Moment::Responded),
    handing("abort_unless", 1, "code", Moment::Responded),
];

pub(crate) const RULES: &str = "rules";
pub(crate) const COLLECTS_RESOURCES: &str = "toResourceCollection";
pub(crate) const VALIDATING: &[&str] = &[
    "validate",
    "validateWithBag",
    "validateWith",
    "make",
    "validator",
];
const RULES_PARAMETER: &str = "rules";
const VALIDATOR_FUNCTION: &str = "validator";
const VALIDATIONS: [(&str, &str, usize); 8] = [
    ("Illuminate\\Http\\Request", "validate", 0),
    ("Illuminate\\Http\\Request", "validateWithBag", 1),
    (
        "Illuminate\\Foundation\\Validation\\ValidatesRequests",
        "validate",
        1,
    ),
    (
        "Illuminate\\Foundation\\Validation\\ValidatesRequests",
        "validateWithBag",
        2,
    ),
    ("Illuminate\\Contracts\\Validation\\Factory", "make", 1),
    ("Illuminate\\Validation\\Factory", "validate", 1),
    ("Illuminate\\Support\\Facades\\Validator", "make", 1),
    ("Illuminate\\Support\\Facades\\Validator", "validate", 1),
];

pub(super) static FEATURE: Feature = Feature {
    rules: &[hooks, collected, extensions],
    creators: &[],
    callers: &[],
};

pub(crate) enum Recipient {
    Function {
        declared: bool,
        candidates: Vec<String>,
    },
    Call {
        classes: Classes,
        members: Option<Vec<String>>,
    },
}

fn runs(member: &Member<'_>) -> Creation {
    return Creation::Runs {
        class: member.class.to_owned(),
        method: member.method.to_owned(),
    };
}

fn occasion(when: When, subject: Subject, member: &Member<'_>) -> Occasion {
    return match (when, subject) {
        (When::Created, _) => Occasion::Creation(runs(member)),
        (When::Met(moment), Subject::Instance) => Occasion::Meets {
            moment,
            whose: Whose::Instance(runs(member)),
        },
        (When::Met(moment), Subject::Any) => Occasion::Meets {
            moment,
            whose: Whose::Any,
        },
    };
}

const fn lifecycle(occasions: Vec<Occasion>) -> Trigger {
    return Trigger {
        cause: Cause::Lifecycle,
        occasions,
        resolution: Resolution::Typed,
    };
}

fn hooks(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared {
        return Vec::new();
    }
    return HOOKS
        .iter()
        .filter(|hook| return framework.hooked([&hook.hooked], member.class, member.method))
        .map(|hook| {
            return lifecycle(
                hook.when
                    .iter()
                    .map(|when| return occasion(*when, hook.subject, member))
                    .collect(),
            );
        })
        .collect();
}

fn resource_names(model: &str) -> Option<[String; 2]> {
    let relative = model.split_once(&format!("{MODELS_SEGMENT}\\"))?.1;
    let (root, _) = model.split_once(MODELS_SEGMENT)?;
    let base = short_name(model);
    let namespace = relative
        .rsplit_once('\\')
        .map_or("", |(namespace, _)| return namespace);
    let separator = if namespace.is_empty() { "" } else { "\\" };
    let potential = format!("{root}{RESOURCES_SEGMENT}{namespace}{separator}{base}");
    return Some([format!("{potential}{RESOURCE_SUFFIX}"), potential]);
}

fn first_literal(union: Option<&mago_codex::ttype::union::TUnion>) -> Option<String> {
    return union.and_then(|union| return literal_strings(union).into_iter().next());
}

fn replace_last(subject: &str, search: &str, replacement: &str) -> String {
    return subject.rfind(search).map_or_else(
        || return subject.to_owned(),
        |at| {
            let mut replaced = String::with_capacity(subject.len());
            replaced.push_str(subject.get(..at).unwrap_or_default());
            replaced.push_str(replacement);
            replaced.push_str(
                subject
                    .get(at.saturating_add(search.len())..)
                    .unwrap_or_default(),
            );
            return replaced;
        },
    );
}

fn sorted(mut classes: Vec<String>) -> Vec<String> {
    classes.sort();
    classes.dedup();
    return classes;
}

fn met(
    moment: Moment,
    classes: Vec<String>,
    resolution: Resolution,
) -> Option<Occurrence<'static>> {
    return (!classes.is_empty()).then(|| {
        return Occurrence::Met {
            moment,
            classes: Cow::Owned(Classes::Known(sorted(classes))),
            resolution,
        };
    });
}

impl Framework<'_> {
    fn existing(self, candidates: impl IntoIterator<Item = String>) -> Option<String> {
        return candidates.into_iter().find_map(|candidate| {
            return self
                .codebase()
                .get_class_like(candidate.as_bytes())
                .map(|class| return class.original_name.to_string());
        });
    }

    fn attributed(self, class: &str, attribute: &str) -> Option<String> {
        return self
            .codebase()
            .get_class_like(class.as_bytes())?
            .attributes
            .iter()
            .find(|found| {
                return found
                    .name
                    .as_bytes()
                    .eq_ignore_ascii_case(attribute.as_bytes());
            })
            .and_then(|found| {
                return first_literal(found.arguments.first().and_then(|argument| {
                    return argument.value_type.as_ref();
                }));
            });
    }

    fn collects(self, collection: &str) -> Option<String> {
        if let Some(collected) = self.attributed(collection, COLLECTS) {
            return Some(collected);
        }
        let declared = self
            .codebase()
            .get_declaring_property(collection.as_bytes(), COLLECTS_PROPERTY.as_bytes())
            .and_then(|property| return property.default_type_metadata.as_ref())
            .and_then(|default| return first_literal(Some(&default.type_union)));
        if declared.is_some() {
            return declared;
        }
        if !short_name(collection).ends_with(COLLECTION_SUFFIX) {
            return None;
        }
        return self.existing([
            replace_last(collection, COLLECTION_SUFFIX, ""),
            replace_last(collection, COLLECTION_SUFFIX, RESOURCE_SUFFIX),
        ]);
    }

    fn attributed_existing(self, model: &str, attribute: &str) -> Option<String> {
        return self
            .attributed(model, attribute)
            .and_then(|resource| return self.existing([resource]));
    }

    fn guessed_resource(self, model: &str) -> Option<String> {
        return self
            .attributed_existing(model, USE_RESOURCE)
            .or_else(|| return self.existing(resource_names(model)?));
    }

    fn guessed_collection(self, model: &str) -> Option<String> {
        return self
            .attributed_existing(model, USE_RESOURCE_COLLECTION)
            .or_else(|| return self.attributed_existing(model, USE_RESOURCE))
            .or_else(|| {
                let names = resource_names(model)?;
                return self
                    .existing(
                        names
                            .clone()
                            .map(|name| return format!("{name}{COLLECTION_SUFFIX}")),
                    )
                    .or_else(|| return self.existing(names));
            });
    }

    fn hand_reached(self, hand: &Hand, reference: &Reference) -> Option<Resolution> {
        return match (&hand.callee, reference) {
            (Callee::Function(function), Reference::Function { candidates, .. }) => candidates
                .iter()
                .any(|candidate| return same(candidate, function))
                .then_some(Resolution::Typed),
            (
                Callee::Method(class, methods),
                Reference::Method {
                    member, receivers, ..
                }
                | Reference::Static {
                    member, receivers, ..
                },
            ) if listed(methods, member) => any_is(self.hierarchy, receivers, class),
            _ => None,
        };
    }

    fn hand_classes(self, hand: &Hand, reference: &Reference) -> Vec<String> {
        let (receivers, names) = match reference {
            Reference::Function { names, .. } => (None, names.as_slice()),
            Reference::Method {
                receivers, names, ..
            }
            | Reference::Static {
                runs_as: receivers,
                names,
                ..
            } => (Some(receivers), names.as_slice()),
            _ => (None, [].as_slice()),
        };
        let known = || return receivers.map_or(&[][..], Classes::known);
        return match hand.handed {
            Handed::Receivers => known().to_vec(),
            Handed::Resource if names.is_empty() => known()
                .iter()
                .filter_map(|model| return self.guessed_resource(model))
                .collect(),
            Handed::Names | Handed::Resource => names.to_vec(),
            Handed::Fixed(classes) => classes
                .iter()
                .map(|class| return (*class).to_owned())
                .collect(),
        };
    }

    pub(super) fn handed(self, reference: &Reference) -> Vec<Occurrence<'static>> {
        match reference {
            Reference::Responded(responded) => return self.responded(responded),
            Reference::Handed { moment, classes } => {
                return vec![Occurrence::Met {
                    moment: *moment,
                    classes: Cow::Owned(classes.clone()),
                    resolution: Resolution::Typed,
                }];
            }
            Reference::Ruled { names } => {
                return vec![Occurrence::Named {
                    channel: Channel::Rule,
                    names: Cow::Owned(names.clone()),
                    resolution: Resolution::Typed,
                }];
            }
            _ => {}
        }
        return self.hands(reference, false);
    }

    fn responded(self, reference: &Reference) -> Vec<Occurrence<'static>> {
        let Reference::Handed {
            moment: Moment::Collected,
            classes,
        } = reference
        else {
            return self.hands(reference, true);
        };
        let (collections, resources): (Vec<String>, Vec<String>) = classes
            .known()
            .iter()
            .filter_map(|model| return self.guessed_collection(model))
            .partition(|guessed| return self.hierarchy.is(guessed, RESOURCE_COLLECTION));
        return [
            (Moment::Responded, collections),
            (Moment::Collected, resources),
        ]
        .into_iter()
        .filter_map(|(moment, classes)| return met(moment, classes, Resolution::Typed))
        .collect();
    }

    fn hands(self, reference: &Reference, responded: bool) -> Vec<Occurrence<'static>> {
        return HANDS
            .iter()
            .filter(|hand| return hand.responds() == responded)
            .filter_map(|hand| {
                let reached = self.hand_reached(hand, reference)?;
                let classes = self.hand_classes(hand, reference);
                return match hand.yields {
                    When::Created => (reached == Resolution::Typed && !classes.is_empty())
                        .then(|| return Occurrence::Created(Cow::Owned(sorted(classes)))),
                    When::Met(moment) => met(moment, classes, reached),
                };
            })
            .collect();
    }

    fn hand_needles(wanted: impl Fn(When) -> bool) -> impl Iterator<Item = String> {
        return HANDS
            .iter()
            .filter(move |hand| return wanted(hand.yields))
            .flat_map(|hand| {
                return match hand.callee {
                    Callee::Function(function) => vec![function.to_owned()],
                    Callee::Method(_, methods) => methods
                        .iter()
                        .map(|method| return (*method).to_owned())
                        .collect(),
                };
            });
    }

    fn named_as(self, class: &str) -> Vec<String> {
        return std::iter::once(class.to_owned())
            .chain(self.named_descendants(class))
            .map(|name| return short_name(&name).to_owned())
            .collect();
    }

    fn named_descendants(self, class: &str) -> Vec<String> {
        let codebase = self.codebase();
        let mut found: Vec<String> = codebase
            .all_class_like_descendants
            .get(&ascii_lowercase_word(class.as_bytes()))
            .into_iter()
            .flatten()
            .filter_map(|descendant| return codebase.get_class_like(descendant.as_bytes()))
            .map(|descendant| return descendant.original_name.to_string())
            .collect();
        found.sort();
        return found;
    }

    pub(super) fn lifecycle_needles(self, occasion: &Occasion) -> Vec<String> {
        return match occasion {
            Occasion::Creation(_) => {
                Self::hand_needles(|when| return matches!(when, When::Created)).collect()
            }
            Occasion::Meets { moment, whose } => {
                let mut needles: Vec<String> = moment
                    .words()
                    .iter()
                    .map(|word| return (*word).to_owned())
                    .chain(Self::hand_needles(|when| {
                        return matches!(when, When::Met(met) if met == *moment);
                    }))
                    .collect();
                if let (Moment::Resolved, Whose::Instance(Creation::Runs { class, .. })) =
                    (moment, whose)
                {
                    needles.extend(self.named_as(class));
                }
                needles
            }
            Occasion::Naming {
                channel: Channel::Rule,
                event: Event::Named(rule),
            } => rule_spellings(rule).into(),
            _ => Vec::new(),
        };
    }
}

fn collected(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hierarchy = framework.hierarchy;
    if member.access != Access::Shared
        || !listed(COLLECTED_HOOKS, member.method)
        || !hierarchy.is(member.class, JSON_RESOURCE)
    {
        return Vec::new();
    }
    let runs = runs(member);
    let anonymous = Occasion::Meets {
        moment: Moment::Collected,
        whose: Whose::Instance(runs.clone()),
    };
    let occasions: Vec<Occasion> = framework
        .named_descendants(RESOURCE_COLLECTION)
        .into_iter()
        .filter(|collection| {
            return framework
                .collects(collection)
                .is_some_and(|collected| return runs.creates(hierarchy, &collected));
        })
        .map(|collection| {
            return Occasion::Meets {
                moment: Moment::Responded,
                whose: Whose::Instance(Creation::Heard(Event::Class(collection))),
            };
        })
        .chain(std::iter::once(anonymous))
        .collect();
    return vec![lifecycle(occasions)];
}

fn public(hierarchy: Hierarchy<'_>, class: &str, method: &str) -> bool {
    return hierarchy
        .codebase()
        .get_method(class.as_bytes(), method.as_bytes())
        .and_then(|found| return found.method_metadata.as_ref())
        .is_some_and(|found| return found.visibility == Visibility::Public);
}

fn job(hierarchy: Hierarchy<'_>, class: &str) -> bool {
    return hierarchy.uses_trait(class, BUS_DISPATCHABLE)
        || hierarchy
            .codebase()
            .class_implements(class.as_bytes(), SHOULD_QUEUE.as_bytes());
}

pub(crate) enum Invocation {
    Proven,
    Routed(Action),
    Unproven,
}

impl Invocation {
    pub(crate) const fn certainty(&self) -> Resolution {
        return match self {
            Self::Proven | Self::Routed(_) => Resolution::Typed,
            Self::Unproven => Resolution::ByName,
        };
    }

    const fn of(resolution: Resolution) -> Self {
        return match resolution {
            Resolution::Typed | Resolution::Dispatched => Self::Proven,
            Resolution::ByName | Resolution::Unresolved(_) => Self::Unproven,
        };
    }
}

fn method_invocation(
    hierarchy: Hierarchy<'_>,
    moment: Moment,
    class: &str,
    method: &str,
) -> Option<Invocation> {
    if !public(hierarchy, class, method) {
        return None;
    }
    let routed = || {
        return Invocation::Routed(Action {
            class: class.to_owned(),
            method: method.to_owned(),
        });
    };
    return match moment {
        Moment::Resolved => {
            let handles = same(method, HANDLE) || same(method, INVOKE);
            Some(
                if handles && (hierarchy.is(class, COMMAND) || job(hierarchy, class)) {
                    Invocation::Proven
                } else {
                    routed()
                },
            )
        }
        Moment::Responded if same(method, CONSTRUCTOR) => None,
        Moment::Responded => Some(routed()),
        Moment::Thrown | Moment::Reported | Moment::Collected => Some(Invocation::Proven),
    };
}

pub(crate) fn routed(routes: &RouteTable, actions: &[&Action]) -> Resolution {
    let entered = actions.iter().any(|action| {
        let wanted = if same(&action.method, CONSTRUCTOR) {
            Runs::Controller
        } else {
            Runs::Action
        };
        let target = Target {
            kind: Kind::Method,
            class: Some(action.class.clone()),
            member: action.method.clone(),
        };
        return routes
            .entering(&target)
            .iter()
            .any(|entry| return entry.runs == wanted);
    });
    return if entered {
        Resolution::Typed
    } else {
        Resolution::ByName
    };
}

fn calls_any(members: Option<&[String]>, wanted: &[&str]) -> bool {
    return members.is_none_or(|members| {
        return members.iter().any(|member| return listed(wanted, member));
    });
}

fn closure_invocation(
    hierarchy: Hierarchy<'_>,
    moment: Moment,
    recipient: Option<&Recipient>,
) -> Option<Invocation> {
    return closure_certainty(hierarchy, moment, recipient).map(Invocation::of);
}

fn closure_certainty(
    hierarchy: Hierarchy<'_>,
    moment: Moment,
    recipient: Option<&Recipient>,
) -> Option<Resolution> {
    let Some(recipient) = recipient else {
        return Some(Resolution::ByName);
    };
    let (classes, members) = match recipient {
        Recipient::Function { declared: true, .. } => return None,
        Recipient::Function {
            declared: false, ..
        } => return Some(Resolution::ByName),
        Recipient::Call { classes, members } => (classes, members.as_deref()),
    };
    let is_any = |wanted: &[&str]| {
        return wanted.iter().any(|class| {
            return hierarchy.exists(class)
                && classes.known().iter().any(|known| {
                    return hierarchy.exists(known) && hierarchy.is(known, class);
                });
        });
    };
    let routed = is_any(&ROUTERS) && calls_any(members, &ROUTE_VERBS);
    let called = moment == Moment::Resolved
        && is_any(&[CONTAINER, APP_FACADE])
        && calls_any(members, &[CALL]);
    if (routed || called) && members.is_some() {
        return Some(Resolution::Typed);
    }
    if routed || called || classes.is_open() {
        return Some(Resolution::ByName);
    }
    return None;
}

pub(crate) fn invocation(
    hierarchy: Hierarchy<'_>,
    moment: Moment,
    enclosing: &Enclosing,
    recipient: Option<&Recipient>,
) -> Option<Invocation> {
    return match enclosing {
        Enclosing::Method { class, name } => method_invocation(hierarchy, moment, class, name),
        Enclosing::Function(_) => match moment {
            Moment::Resolved => Some(Invocation::Unproven),
            Moment::Responded => None,
            Moment::Thrown | Moment::Reported | Moment::Collected => Some(Invocation::Proven),
        },
        Enclosing::Closure(_) => closure_invocation(hierarchy, moment, recipient),
    };
}

pub(crate) fn validation(
    hierarchy: Hierarchy<'_>,
    recipient: &Recipient,
    slot: &Slot,
) -> Option<Resolution> {
    return match recipient {
        Recipient::Function { candidates, .. } => (candidates
            .iter()
            .any(|candidate| return same(short_name(candidate), VALIDATOR_FUNCTION))
            && slot.binds(1, RULES_PARAMETER, false))
        .then_some(Resolution::Typed),
        Recipient::Call { classes, members } => {
            let called = |member: &str| {
                return members.as_deref().is_none_or(|members| {
                    return members.iter().any(|called| return same(called, member));
                });
            };
            let typed = VALIDATIONS.iter().any(|(class, member, position)| {
                return called(member)
                    && slot.binds(*position, RULES_PARAMETER, false)
                    && hierarchy.exists(class)
                    && classes.known().iter().any(|known| {
                        return hierarchy.exists(known)
                            && (hierarchy.is(known, class) || hierarchy.uses_trait(known, class));
                    });
            });
            if typed && members.is_some() {
                return Some(Resolution::Typed);
            }
            let open = classes.is_open()
                && VALIDATIONS
                    .iter()
                    .any(|(_, member, _)| return called(member));
            (typed || open).then_some(Resolution::ByName)
        }
    };
}

pub(crate) fn returned_rules(hierarchy: Hierarchy<'_>, enclosing: &Enclosing) -> Resolution {
    return match enclosing {
        Enclosing::Method { class, .. }
            if hierarchy.exists(FORM_REQUEST) && hierarchy.is(class, FORM_REQUEST) =>
        {
            Resolution::Typed
        }
        Enclosing::Method { .. } | Enclosing::Function(_) | Enclosing::Closure(_) => {
            Resolution::ByName
        }
    };
}

fn extensions(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared {
        return Vec::new();
    }
    let runs = runs(member);
    let occasions: Vec<Occasion> = framework
        .hooks
        .requests()
        .extensions()
        .filter(|(_, action)| {
            return same(&action.method, member.method)
                && framework.hierarchy.exists(&action.class)
                && runs.creates(framework.hierarchy, &action.class);
        })
        .map(|(rule, _)| {
            return Occasion::Naming {
                channel: Channel::Rule,
                event: Event::Named(rule.to_owned()),
            };
        })
        .collect();
    if occasions.is_empty() {
        return Vec::new();
    }
    return vec![lifecycle(occasions)];
}
