use std::sync::Arc;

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
use mago_codex::ttype::{get_int, get_nullable_int};

use super::members::{Binding, declared_return, object, object_union};
use super::model::{Attribute, ELOQUENT_BUILDER, MODEL, attribute};
use crate::schema::{Nullability, Schema, table_of};
use crate::types::literal_strings;

static META: ProviderMeta = ProviderMeta::new(
    "opcov-plucked-columns",
    "Values plucked from an Eloquent builder typed by the model's column",
    "Builder::pluck('column') of a model returns the column's cast or accessor type, or an integer for an integer column the migrations declare, nullable unless declared NOT NULL",
);
static TARGETS: [MethodTarget; 1] = [MethodTarget::any_class(b"pluck")];
const MODEL_GETTER: &[u8] = b"getModel";
const PLUCK: &[u8] = b"pluck";
const COLUMN_POSITION: usize = 0;
const COLUMN_NAME: &[u8] = b"column";
const TABLE_SEPARATOR: char = '.';

#[derive(Debug)]
pub(crate) struct Plucked {
    schema: Arc<Schema>,
}

impl Plucked {
    pub(crate) const fn new(schema: Arc<Schema>) -> Self {
        return Self { schema };
    }

    fn column(
        &self,
        codebase: &CodebaseMetadata,
        model: &TNamedObject,
        column: &str,
    ) -> Option<TUnion> {
        let model_name = model.name.to_string();
        let table = table_of(codebase, &model_name)?;
        let column = match column.split_once(TABLE_SEPARATOR) {
            Some((qualifier, column)) if qualifier == table => column,
            Some(_) => return None,
            None => column,
        };
        return match attribute(codebase, model.name, column) {
            Attribute::Typed(typed) => Some(typed),
            Attribute::Unknown => None,
            Attribute::Raw => self
                .schema
                .integer_column(&table, column)
                .map(|nullability| {
                    return match nullability {
                        Nullability::NotNull => get_int(),
                        Nullability::Nullable => get_nullable_int(),
                    };
                }),
        };
    }
}

impl Provider for Plucked {
    fn meta() -> &'static ProviderMeta {
        return &META;
    }
}

fn builder_model(codebase: &CodebaseMetadata, builder: &TNamedObject) -> Option<TNamedObject> {
    let getter = codebase.get_declaring_method(builder.name.as_bytes(), MODEL_GETTER)?;
    let bound =
        Binding::for_object(codebase, builder.clone()).bind(codebase, declared_return(getter)?);
    let [TAtomic::Object(TObject::Named(model))] = bound.types.as_ref() else {
        return None;
    };
    return codebase
        .is_instance_of(model.name.as_bytes(), MODEL)
        .then(|| return model.clone());
}

fn with_values(declared: &TUnion, values: TUnion) -> Option<TUnion> {
    let [TAtomic::Object(TObject::Named(collection))] = declared.types.as_ref() else {
        return None;
    };
    let Some([key, _]) = collection.get_type_parameters() else {
        return None;
    };
    return Some(object_union(object(
        collection.name,
        Some(vec![key.clone(), values]),
    )));
}

impl MethodReturnTypeProvider for Plucked {
    fn targets() -> &'static [MethodTarget] {
        return &TARGETS;
    }

    fn get_return_type(
        &self,
        context: &ProviderContext<'_, '_, '_>,
        _class_name: &[u8],
        _method_name: &[u8],
        invocation: &InvocationInfo<'_, '_, '_>,
    ) -> Option<TUnion> {
        let codebase = context.codebase();
        let StaticClassType::Object(TObject::Named(builder)) =
            &invocation.inner().target.get_method_context()?.class_type
        else {
            return None;
        };
        if !codebase.is_instance_of(builder.name.as_bytes(), ELOQUENT_BUILDER) {
            return None;
        }
        let model = builder_model(codebase, builder)?;
        let column = invocation.get_argument(COLUMN_POSITION, &[COLUMN_NAME])?;
        let typed = context.get_expression_type(column)?;
        if typed.types.len() != 1 {
            return None;
        }
        let [column] = literal_strings(typed).try_into().ok()?;
        let values = self.column(codebase, &model, &column)?;
        let declared =
            declared_return(codebase.get_declaring_method(builder.name.as_bytes(), PLUCK)?)?;
        return with_values(declared, values);
    }
}
