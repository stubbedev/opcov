use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::array::TArray;
use mago_codex::ttype::atomic::array::key::ArrayKey;
use mago_codex::ttype::union::TUnion;

use super::{Callee, Caller, Feature, Framework, Member, same};
use crate::facts::CONSTRUCTOR;
use crate::hierarchy::{Access, Hierarchy};
use crate::target::Resolution;
use crate::triggers::{Cause, Channel, Event, Occasion, Occurrence, Side, Trigger, any_is};
use crate::types::literal_strings;
use crate::views::{BLADE_COMPONENT, Callback, Composer, FACTORY, LIVEWIRE_COMPONENT, Listening};

const VIEW_FACADE: &str = "Illuminate\\Support\\Facades\\View";
const FACTORY_CONTRACT: &str = "Illuminate\\Contracts\\View\\Factory";
const RESPONSE_FACTORY: &str = "Illuminate\\Contracts\\Routing\\ResponseFactory";
const MAILABLE: &str = "Illuminate\\Mail\\Mailable";
const MAIL_MESSAGE: &str = "Illuminate\\Notifications\\Messages\\MailMessage";
const ON: &str = "Livewire\\Attributes\\On";
const COMPUTED: &str = "Livewire\\Attributes\\Computed";
const LISTENERS: &str = "$listeners";
const RENDER: &str = "render";
const RESOLVE: &str = "resolve";
const RESOLVE_VIEW: &str = "resolveView";
const COMPOSING: &str = "composing: ";
const PLACEHOLDER_OPEN: char = '{';
const PLACEHOLDER_CLOSE: char = '}';
const WILDCARD: &str = "*";

pub(super) static FEATURE: Feature = Feature {
    rules: &[composers, components, listeners, computed],
    creators: &[],
    callers: &[
        Caller {
            channel: Channel::View,
            callee: Callee::Function("view"),
        },
        Caller {
            channel: Channel::View,
            callee: Callee::Method(
                VIEW_FACADE,
                &["make", "first", "renderWhen", "renderUnless", "renderEach"],
            ),
        },
        Caller {
            channel: Channel::View,
            callee: Callee::Method(FACTORY_CONTRACT, &["make", "first"]),
        },
        Caller {
            channel: Channel::View,
            callee: Callee::Method(
                FACTORY,
                &[
                    "make",
                    "first",
                    "renderWhen",
                    "renderUnless",
                    "renderEach",
                    "startComponent",
                ],
            ),
        },
        Caller {
            channel: Channel::View,
            callee: Callee::Method(RESPONSE_FACTORY, &["view"]),
        },
        Caller {
            channel: Channel::View,
            callee: Callee::Method(MAILABLE, &["view", "markdown", "text"]),
        },
        Caller {
            channel: Channel::View,
            callee: Callee::Method(MAIL_MESSAGE, &["view", "markdown", "text"]),
        },
        Caller {
            channel: Channel::Livewire,
            callee: Callee::Method(LIVEWIRE_COMPONENT, &["dispatch"]),
        },
    ],
};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct ViewUse {
    class: String,
    property: String,
}

impl ViewUse {
    pub(crate) fn reached(
        &self,
        hierarchy: Hierarchy<'_>,
        occurrence: &Occurrence<'_>,
    ) -> Option<Resolution> {
        let Occurrence::Read { member, receivers } = occurrence else {
            return None;
        };
        if *member != self.property {
            return None;
        }
        return any_is(hierarchy, receivers, &self.class);
    }

    pub(crate) fn needles(&self) -> Vec<String> {
        return vec![self.property.clone()];
    }
}

fn normalized(view: &str) -> String {
    return view.replace('/', ".");
}

fn composed(framework: Framework<'_>, composer: &Composer) -> Vec<Occasion> {
    let Some(views) = &composer.views else {
        return vec![Occasion::Naming {
            channel: Channel::View,
            event: Event::Any,
        }];
    };
    let mut occasions = Vec::new();
    for view in views {
        let pattern = normalized(view);
        occasions.extend(framework.views.rendering(&pattern).into_iter().map(|name| {
            return Occasion::Naming {
                channel: Channel::View,
                event: Event::Named(name),
            };
        }));
        occasions.push(Occasion::Naming {
            channel: Channel::View,
            event: Event::Pattern(pattern),
        });
    }
    return occasions;
}

pub(super) fn rendered(framework: Framework<'_>, name: &str) -> Vec<Trigger> {
    let mut occasions = Vec::new();
    for alias in framework.views.aliases(name) {
        occasions.extend(framework.views.renderers(&alias).map(|class| {
            return Occasion::Call {
                side: Side::Instance,
                class: class.clone(),
                members: vec![RESOLVE_VIEW.to_owned(), RENDER.to_owned()],
            };
        }));
        occasions.push(Occasion::Naming {
            channel: Channel::View,
            event: Event::Named(alias),
        });
    }
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions,
        resolution: Resolution::Typed,
    }];
}

fn composers(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if member.access != Access::Shared {
        return Vec::new();
    }
    let hierarchy = framework.hierarchy;
    return framework
        .views
        .composers()
        .iter()
        .filter_map(|composer| {
            let Callback::Class { class, method } = &composer.callback else {
                return None;
            };
            let runs = same(member.method, CONSTRUCTOR)
                || same(member.method, method)
                    && framework
                        .codebase()
                        .get_declaring_method_class(class.as_bytes(), method.as_bytes())
                        .is_some_and(|declaring| {
                            return declaring
                                .as_bytes()
                                .eq_ignore_ascii_case(member.class.as_bytes());
                        });
            if !runs || !hierarchy.exists(class) || !hierarchy.is(class, member.class) {
                return None;
            }
            let label = composer.views.as_ref().map_or_else(
                || return WILDCARD.to_owned(),
                |views| return views.join(", "),
            );
            return Some(Trigger {
                cause: Cause::Listener(Event::Named(format!("{COMPOSING}{label}"))),
                occasions: composed(framework, composer),
                resolution: Resolution::Typed,
            });
        })
        .collect();
}

fn components(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    let hierarchy = framework.hierarchy;
    if !hierarchy.exists(BLADE_COMPONENT) || !hierarchy.is(member.class, BLADE_COMPONENT) {
        return Vec::new();
    }
    let (side, called) = if same(member.method, CONSTRUCTOR) {
        (Side::Query, RESOLVE)
    } else if same(member.method, RENDER) {
        (Side::Instance, RESOLVE_VIEW)
    } else {
        return Vec::new();
    };
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions: vec![Occasion::Call {
            side,
            class: member.class.to_owned(),
            members: vec![called.to_owned()],
        }],
        resolution: Resolution::Typed,
    }];
}

fn attribute_values(
    framework: Framework<'_>,
    member: &Member<'_>,
    attribute: &str,
) -> Option<Vec<String>> {
    let method = framework
        .codebase()
        .get_method(member.class.as_bytes(), member.method.as_bytes())?;
    let found = method
        .attributes
        .iter()
        .filter(|declared| {
            return declared
                .name
                .as_bytes()
                .eq_ignore_ascii_case(attribute.as_bytes());
        })
        .map(|declared| {
            return declared
                .arguments
                .first()
                .and_then(|argument| return argument.value_type.as_ref())
                .map_or_else(Vec::new, literal_strings);
        })
        .reduce(|mut all, values| {
            all.extend(values);
            return all;
        });
    return found;
}

fn livewire(framework: Framework<'_>, member: &Member<'_>) -> bool {
    let hierarchy = framework.hierarchy;
    return hierarchy.exists(LIVEWIRE_COMPONENT)
        && (hierarchy.is(member.class, LIVEWIRE_COMPONENT) || hierarchy.is_trait(member.class));
}

fn event_pattern(event: &str) -> Event {
    if !event.contains(PLACEHOLDER_OPEN) {
        return Event::Named(event.to_owned());
    }
    let mut pattern = String::with_capacity(event.len());
    let mut inside = false;
    for character in event.chars() {
        match character {
            PLACEHOLDER_OPEN => {
                inside = true;
                pattern.push_str(WILDCARD);
            }
            PLACEHOLDER_CLOSE => inside = false,
            other if !inside => pattern.push(other),
            _ => {}
        }
    }
    return Event::Pattern(pattern);
}

fn listeners(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if !livewire(framework, member) {
        return Vec::new();
    }
    let attributed = attribute_values(framework, member, ON);
    let (legacy, open) = match framework.views.listening(member.class) {
        Some(Listening::Events(events)) => (
            events
                .iter()
                .filter(|(_, handler)| return same(handler, member.method))
                .map(|(event, _)| return event.clone())
                .collect(),
            false,
        ),
        Some(Listening::Unknown) => (Vec::new(), member.access == Access::Shared),
        None => (legacy_listeners(framework, member), false),
    };
    if attributed.is_none() && legacy.is_empty() && !open {
        return Vec::new();
    }
    let mut events = attributed.unwrap_or_default();
    events.extend(legacy);
    events.sort();
    events.dedup();
    let occasions: Vec<Occasion> = if events.is_empty() || open {
        vec![Occasion::Naming {
            channel: Channel::Livewire,
            event: Event::Any,
        }]
    } else {
        events
            .iter()
            .map(|event| {
                return Occasion::Naming {
                    channel: Channel::Livewire,
                    event: event_pattern(event),
                };
            })
            .collect()
    };
    return vec![Trigger {
        cause: Cause::Listener(Event::Named(events.join(", "))),
        occasions,
        resolution: Resolution::Typed,
    }];
}

fn legacy_listeners(framework: Framework<'_>, member: &Member<'_>) -> Vec<String> {
    let codebase = framework.codebase();
    let Some(declaring) =
        codebase.get_declaring_property_class(member.class.as_bytes(), LISTENERS.as_bytes())
    else {
        return Vec::new();
    };
    let Some(default) = codebase
        .get_property(declaring.as_bytes(), LISTENERS.as_bytes())
        .and_then(|property| return property.default_type_metadata.as_ref())
    else {
        return Vec::new();
    };
    let mut events = Vec::new();
    for atomic in default.type_union.types.iter() {
        let TAtomic::Array(array) = atomic else {
            continue;
        };
        let entries: Vec<(Option<String>, &TUnion)> = match array {
            TArray::Keyed(keyed) => keyed
                .known_items
                .iter()
                .flat_map(|items| return items.iter())
                .map(|(key, (_, value))| {
                    return match key {
                        ArrayKey::String(key) => (Some(key.to_string()), value),
                        _ => (None, value),
                    };
                })
                .collect(),
            TArray::List(list) => list
                .known_elements
                .iter()
                .flat_map(|elements| return elements.values())
                .map(|(_, value)| return (None, value))
                .collect(),
        };
        for (key, value) in entries {
            for handler in literal_strings(value) {
                if same(&handler, member.method) {
                    events.push(key.clone().unwrap_or_else(|| return handler.clone()));
                }
            }
        }
    }
    return events;
}

fn computed(framework: Framework<'_>, member: &Member<'_>) -> Vec<Trigger> {
    if !livewire(framework, member) || attribute_values(framework, member, COMPUTED).is_none() {
        return Vec::new();
    }
    return vec![Trigger {
        cause: Cause::Implicit,
        occasions: vec![Occasion::View(ViewUse {
            class: member.class.to_owned(),
            property: member.method.to_owned(),
        })],
        resolution: Resolution::Typed,
    }];
}
