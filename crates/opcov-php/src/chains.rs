use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;

use crate::facts::Reference;
use crate::hierarchy::{Hierarchy, Reaching, Scoped};
use crate::narrowing::{Narrowed, Slot};
use crate::target::{Kind, Resolution, Target};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Held {
    pub(crate) slot: Slot,
    pub(crate) reference: Reference,
    pub(crate) scope: Option<Scoped>,
    pub(crate) floor: Resolution,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Context {
    pub(crate) resolution: Resolution,
    pub(crate) held: Option<Arc<Held>>,
    pub(crate) state: Option<Arc<Narrowed>>,
}

struct Link<K> {
    used: K,
    label: String,
    level: u32,
    context: Context,
    call: Call,
}

#[derive(Debug, Clone, PartialEq, Eq)]
struct Body {
    class: String,
    method: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
enum Receiver {
    Held,
    This(Option<Body>),
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Call {
    runtime: Reaching,
    receiver: Receiver,
}

impl Call {
    pub(crate) fn new(runtime: Reaching, through_this: bool, owner: Option<&Target>) -> Self {
        if !through_this {
            return Self {
                runtime,
                receiver: Receiver::Held,
            };
        }
        let body = owner
            .filter(|owner| return owner.kind == Kind::Method)
            .and_then(|owner| {
                return Some(Body {
                    class: owner.class.clone()?,
                    method: owner.member.clone(),
                });
            });
        return Self {
            runtime,
            receiver: Receiver::This(body),
        };
    }

    const fn through_this(&self) -> bool {
        return matches!(self.receiver, Receiver::This(_));
    }

    fn entered(&self, guard: &Reaching, hierarchy: Hierarchy<'_>) -> Reaching {
        let mut met = self.runtime.meet(guard, hierarchy);
        if let Receiver::This(Some(body)) = &self.receiver {
            met.retain(|runtime| return hierarchy.runs(runtime, &body.class, &body.method));
        }
        return met;
    }
}

pub(crate) struct Reached {
    pub(crate) resolution: Resolution,
    pub(crate) level: u32,
    pub(crate) uses: BTreeSet<String>,
}

pub(crate) struct Chains<K> {
    roots: BTreeSet<K>,
    links: BTreeMap<K, Vec<Link<K>>>,
}

type Rematched<K> = BTreeMap<(usize, Vec<String>, K), Option<Resolution>>;

struct Resolving<'c, K, F> {
    chains: &'c Chains<K>,
    guards: &'c BTreeMap<K, Reaching>,
    hierarchy: Hierarchy<'c>,
    resolved: BTreeMap<K, Resolution>,
    rematch: F,
    rematched: Rematched<K>,
}

impl<K: Ord + Clone, F: FnMut(&Held, &[String], &K) -> Option<Resolution>> Resolving<'_, K, F> {
    fn reached(&self, used: &K) -> Option<Resolution> {
        if self.chains.roots.contains(used) {
            return Some(Resolution::Typed);
        }
        return self.resolved.get(used).copied();
    }

    fn rematched(&mut self, held: &Arc<Held>, classes: &[String], used: &K) -> Option<Resolution> {
        let key = (Arc::as_ptr(held).addr(), classes.to_vec(), used.clone());
        if let Some(known) = self.rematched.get(&key) {
            return *known;
        }
        let found = (self.rematch)(held, classes, used);
        self.rematched.insert(key, found);
        return found;
    }

    fn through(&mut self, used: &K, state: Option<&Narrowed>) -> Option<Resolution> {
        let Some(state) = state else {
            return self.reached(used);
        };
        if self.chains.roots.contains(used) {
            return Some(Resolution::Typed);
        }
        let mut best: Option<Resolution> = None;
        for inner in self.chains.links.get(used).into_iter().flatten() {
            let found = match &inner.context.held {
                Some(held) if state.contains_key(&held.slot) => {
                    let classes = state.get(&held.slot).map_or(&[][..], Vec::as_slice);
                    let beyond = self.reached(&inner.used);
                    beyond.and_then(|beyond| {
                        return self
                            .rematched(held, classes, &inner.used)
                            .map(|found| return found.max(beyond));
                    })
                }
                Some(_) | None => self
                    .reached(&inner.used)
                    .map(|beyond| return inner.context.resolution.max(beyond)),
            };
            best = match (best, found) {
                (Some(kept), Some(found)) => Some(kept.min(found)),
                (kept, found) => kept.or(found),
            };
        }
        return best;
    }

    fn admits(&self, link: &Link<K>) -> bool {
        let Some(guard) = self.guards.get(&link.used) else {
            return true;
        };
        return !link.call.entered(guard, self.hierarchy).is_empty();
    }

    fn effective(&mut self, link: &Link<K>) -> Option<Resolution> {
        if !self.admits(link) {
            return None;
        }
        let state = link.context.state.clone();
        return self
            .through(&link.used, state.as_deref())
            .map(|through| return link.context.resolution.max(through));
    }
}

impl<K: Ord + Clone> Chains<K> {
    pub(crate) const fn new(roots: BTreeSet<K>) -> Self {
        return Self {
            roots,
            links: BTreeMap::new(),
        };
    }

    pub(crate) fn root(&mut self, root: K) {
        self.roots.insert(root);
    }

    pub(crate) fn link(
        &mut self,
        owner: K,
        used: K,
        label: String,
        level: u32,
        context: Context,
        call: Call,
    ) {
        self.links.entry(owner).or_default().push(Link {
            used,
            label,
            level,
            context,
            call,
        });
    }

    fn guards(
        &self,
        class_of: &impl Fn(&K) -> Option<String>,
        hierarchy: Hierarchy<'_>,
    ) -> BTreeMap<K, Reaching> {
        let mut guards: BTreeMap<K, Reaching> = self
            .links
            .keys()
            .chain(self.links.values().flatten().map(|link| return &link.used))
            .map(|node| {
                let whole = Reaching::whole(class_of(node).as_deref(), hierarchy);
                return (node.clone(), whole);
            })
            .collect();
        loop {
            let seen = guards.clone();
            let mut changed = false;
            for (owner, links) in &self.links {
                let whole = Reaching::whole(class_of(owner).as_deref(), hierarchy);
                let mut guard = Reaching::nothing();
                for link in links {
                    let reached = if link.call.through_this() {
                        seen.get(&link.used).map_or_else(
                            || return Reaching::any(),
                            |guard| return link.call.entered(guard, hierarchy),
                        )
                    } else {
                        whole.clone()
                    };
                    guard.join(&reached, hierarchy);
                }
                if guards.get(owner) != Some(&guard) {
                    guards.insert(owner.clone(), guard);
                    changed = true;
                }
            }
            if !changed {
                break;
            }
        }
        return guards;
    }

    pub(crate) fn resolve(
        &self,
        rematch: impl FnMut(&Held, &[String], &K) -> Option<Resolution>,
        class_of: impl Fn(&K) -> Option<String>,
        hierarchy: Hierarchy<'_>,
    ) -> BTreeMap<K, Reached> {
        let guards = self.guards(&class_of, hierarchy);
        let mut resolving = Resolving {
            chains: self,
            guards: &guards,
            hierarchy,
            resolved: BTreeMap::new(),
            rematch,
            rematched: BTreeMap::new(),
        };
        loop {
            let mut changed = false;
            for (owner, links) in &self.links {
                let best = links
                    .iter()
                    .filter_map(|link| return resolving.effective(link))
                    .min();
                let Some(best) = best else {
                    continue;
                };
                if resolving
                    .resolved
                    .get(owner)
                    .is_none_or(|current| return best < *current)
                {
                    resolving.resolved.insert(owner.clone(), best);
                    changed = true;
                }
            }
            if !changed {
                break;
            }
        }
        let mut reached = BTreeMap::new();
        for (owner, links) in &self.links {
            let Some(resolution) = resolving.resolved.get(owner).copied() else {
                continue;
            };
            let mut uses = BTreeSet::new();
            let mut level = u32::MAX;
            for link in links {
                if resolving.effective(link).is_some() {
                    uses.insert(link.label.clone());
                    level = level.min(link.level);
                }
            }
            reached.insert(
                owner.clone(),
                Reached {
                    resolution,
                    level,
                    uses,
                },
            );
        }
        return reached;
    }
}
