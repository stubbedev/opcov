#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
#[path = "support/runtime.rs"]
mod runtime;

#[cfg(test)]
#[path = "cli/convert.rs"]
mod convert;

#[cfg(test)]
#[path = "cli/gate.rs"]
mod gate;

#[cfg(test)]
#[path = "cli/diff.rs"]
mod diff;

#[cfg(test)]
#[path = "cli/doctor.rs"]
mod doctor;

#[cfg(test)]
#[path = "cli/many.rs"]
mod many;

#[cfg(test)]
#[path = "cli/impact.rs"]
mod impact;

#[cfg(test)]
#[path = "cli/stitch.rs"]
mod stitch;

#[cfg(test)]
#[path = "cli/graph.rs"]
mod graph;

#[cfg(test)]
#[path = "cli/buckets.rs"]
mod buckets;
