use std::collections::BTreeMap;

use mago_analyzer::plugin::context::{InvocationInfo, ProviderContext};
use mago_analyzer::plugin::provider::{
    MethodReturnTypeProvider, MethodTarget, Provider, ProviderMeta,
};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::atomic::TAtomic;
use mago_codex::ttype::atomic::object::TObject;
use mago_codex::ttype::atomic::object::named::TNamedObject;
use mago_codex::ttype::expander::StaticClassType;
use mago_codex::ttype::union::TUnion;
use mago_word::{Word, ascii_lowercase_word};

use super::members::{Binding, declared_return, named_objects, object, object_union};
use crate::eloquent;
use crate::types::union_of;

use super::model::{COLLECTION, ELOQUENT_BUILDER, MODEL, collection, collection_of};

const DYNAMIC_WHERE: &[u8] = b"where";

static META: ProviderMeta = ProviderMeta::new(
    "opcov-laravel-builder-calls",
    "Eloquent dynamic wheres, model collections and factory relations",
    "Builder::__call turns where{Column}() into a where and returns the builder; a model's collection class replaces the Eloquent collection of it; Factory::__call returns the factory for has{Relation}() and for{Relation}()",
);
static TARGETS: [MethodTarget; 1] = [MethodTarget::any_class(b"*")];

#[derive(Debug)]
pub(crate) struct DynamicWheres {
    pub(super) builders: BTreeMap<Word, TNamedObject>,
}

impl Provider for DynamicWheres {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

impl MethodReturnTypeProvider for DynamicWheres {
    fn targets() -> &'static [MethodTarget] {
        return &TARGETS;
    }

    fn get_return_type(
        &self,
        context: &ProviderContext<'_, '_, '_>,
        class_name: &[u8],
        method_name: &[u8],
        invocation: &InvocationInfo<'_, '_, '_>,
    ) -> Option<TUnion> {
        return self
            .dynamic_where(context, class_name, method_name)
            .or_else(|| return factory_relation(context, class_name, method_name))
            .or_else(|| return collected(context, class_name, method_name, invocation));
    }
}

impl DynamicWheres {
    fn dynamic_where(
        &self,
        context: &ProviderContext<'_, '_, '_>,
        class_name: &[u8],
        method_name: &[u8],
    ) -> Option<TUnion> {
        let codebase = context.codebase();
        let method = ascii_lowercase_word(method_name);
        if !method.as_bytes().starts_with(DYNAMIC_WHERE) {
            return None;
        }
        let class = codebase.get_class_like(class_name)?;
        if method.as_bytes().len() <= DYNAMIC_WHERE.len()
            || class.declaring_method_ids.contains_key(&method)
        {
            return None;
        }
        if codebase.is_instance_of(class_name, ELOQUENT_BUILDER) {
            return Some(object_union(TNamedObject::new_this(class.original_name)));
        }
        return self
            .builders
            .get(&class.name)
            .map(|builder| return object_union(builder.clone()));
    }
}

fn factory_relation(
    context: &ProviderContext<'_, '_, '_>,
    class_name: &[u8],
    method_name: &[u8],
) -> Option<TUnion> {
    let codebase = context.codebase();
    let class = codebase.get_class_like(class_name)?;
    let method = String::from_utf8_lossy(method_name);
    let relationship = eloquent::factory_relation(&method)?;
    if relationship.is_empty()
        || class
            .declaring_method_ids
            .contains_key(&ascii_lowercase_word(method_name))
        || !codebase.is_instance_of(class_name, eloquent::FACTORY.as_bytes())
    {
        return None;
    }
    return Some(object_union(TNamedObject::new_this(class.original_name)));
}

fn names_collection(union: &TUnion) -> bool {
    return named_objects(union)
        .any(|named| return named.name.as_bytes().eq_ignore_ascii_case(COLLECTION));
}

fn collected(
    context: &ProviderContext<'_, '_, '_>,
    class_name: &[u8],
    method_name: &[u8],
    invocation: &InvocationInfo<'_, '_, '_>,
) -> Option<TUnion> {
    let codebase = context.codebase();
    let declared = codebase
        .get_declaring_method(class_name, method_name)
        .and_then(declared_return)
        .filter(|declared| return names_collection(declared))?;
    let receiver = match &invocation.inner().target.get_method_context()?.class_type {
        StaticClassType::Object(TObject::Named(named)) => named.clone(),
        StaticClassType::Exact(name) | StaticClassType::Name(name) => object(*name, None),
        StaticClassType::Object(_) | StaticClassType::Generic(_) | StaticClassType::None => {
            return None;
        }
    };
    let bound = Binding::for_object(codebase, receiver).bind(codebase, declared);
    return replaced(codebase, &bound);
}

fn replaced(codebase: &CodebaseMetadata, union: &TUnion) -> Option<TUnion> {
    let mut changed = false;
    let types = union
        .types
        .iter()
        .map(|atomic| {
            let TAtomic::Object(TObject::Named(named)) = atomic else {
                return atomic.clone();
            };
            let (true, Some([key, value])) = (
                named.name.as_bytes().eq_ignore_ascii_case(COLLECTION),
                named.get_type_parameters(),
            ) else {
                return atomic.clone();
            };
            let models: Vec<&TNamedObject> = named_objects(value).collect();
            let ([model], 1) = (models.as_slice(), value.types.len()) else {
                return atomic.clone();
            };
            if !codebase.is_instance_of(model.name.as_bytes(), MODEL) {
                return atomic.clone();
            }
            let class = collection_of(codebase, model.name);
            if class.as_bytes().eq_ignore_ascii_case(COLLECTION) {
                return atomic.clone();
            }
            changed = true;
            return TAtomic::Object(TObject::Named(collection(
                codebase,
                class,
                key.clone(),
                value.clone(),
            )));
        })
        .collect();
    if !changed {
        return None;
    }
    return union_of(types);
}
