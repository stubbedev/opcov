use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;

use crate::facts::Reference;
use crate::hierarchy::Scoped;
use crate::narrowing::{Narrowed, Slot};
use crate::target::Resolution;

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

    fn effective(&mut self, link: &Link<K>) -> Option<Resolution> {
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

    pub(crate) fn link(&mut self, owner: K, used: K, label: String, level: u32, context: Context) {
        self.links.entry(owner).or_default().push(Link {
            used,
            label,
            level,
            context,
        });
    }

    pub(crate) fn resolve(
        &self,
        rematch: impl FnMut(&Held, &[String], &K) -> Option<Resolution>,
    ) -> BTreeMap<K, Reached> {
        let mut resolving = Resolving {
            chains: self,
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
