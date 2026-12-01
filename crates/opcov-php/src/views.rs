mod catalog;
mod data;
mod environment;
mod registrations;
mod template;

pub(crate) use catalog::{Catalog, Compilation, Listening, compile};
pub(crate) use data::{ViewData, collect as collect_data};
pub(crate) use registrations::{Callback, Composer, ViewHooks, collect};
pub(crate) use template::Prepared;

pub(crate) const FACTORY: &str = "Illuminate\\View\\Factory";
pub(crate) const BLADE_COMPONENT: &str = "Illuminate\\View\\Component";
pub(crate) const LIVEWIRE_COMPONENT: &str = "Livewire\\Component";
