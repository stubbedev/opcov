use std::sync::Arc;

use mago_analyzer::plugin::PluginRegistry;
use mago_analyzer::plugin::context::{HookContext, InvocationInfo, ProviderContext};
use mago_analyzer::plugin::hook::{ExpressionHook, HookResult};
use mago_analyzer::plugin::libraries;
use mago_analyzer::plugin::provider::{
    FunctionReturnTypeProvider, FunctionTarget, MethodReturnTypeProvider, MethodTarget, Provider,
    ProviderMeta,
};
use mago_codex::metadata::CodebaseMetadata;
use mago_codex::ttype::combine_union_types;
use mago_codex::ttype::combiner::CombinerOptions;
use mago_codex::ttype::union::TUnion;
use mago_codex::visibility::Visibility;
use mago_syntax::cst::{Access, ClassLikeMemberSelector, Expression};

use super::bindings::Table;
use crate::types::{Reading, classes_of, literal_strings};

const TAGGED: &[u8] = b"tagged";

static FUNCTION_META: ProviderMeta = ProviderMeta::new(
    "opcov-laravel-container-functions",
    "Laravel container helpers",
    "app() and resolve() return what the application binds the requested key to",
);
static FUNCTIONS: FunctionTarget = FunctionTarget::exact_multiple(&[b"app", b"resolve"]);

static METHOD_META: ProviderMeta = ProviderMeta::new(
    "opcov-laravel-container-methods",
    "Laravel container resolution",
    "make(), makeWith(), get() and tagged() return what the application binds",
);
static METHODS: [MethodTarget; 4] = [
    MethodTarget::any_class(b"make"),
    MethodTarget::any_class(b"makeWith"),
    MethodTarget::any_class(b"get"),
    MethodTarget::any_class(TAGGED),
];

static SERVICE_META: ProviderMeta = ProviderMeta::new(
    "opcov-laravel-container-services",
    "Laravel container array and property access",
    "$app['key'] and $app->key return what the application binds the key to",
);

fn literal(union: &TUnion) -> Option<Vec<String>> {
    let names = literal_strings(union);
    return (!names.is_empty() && names.len() == union.types.len()).then_some(names);
}

fn made(table: &Table, codebase: &CodebaseMetadata, requested: &TUnion) -> Option<TUnion> {
    let mut all: Option<TUnion> = None;
    for name in literal(requested)? {
        let union = table.made(codebase, &name)?;
        all = Some(all.map_or_else(
            || return union.clone(),
            |previous| {
                return combine_union_types(
                    &previous,
                    &union,
                    codebase,
                    CombinerOptions::default(),
                );
            },
        ));
    }
    return all;
}

struct Functions(Arc<Table>);

impl Provider for Functions {
    fn meta() -> &'static ProviderMeta {
        return &FUNCTION_META;
    }
}

impl FunctionReturnTypeProvider for Functions {
    fn targets() -> FunctionTarget {
        return FUNCTIONS.clone();
    }

    fn get_return_type(
        &self,
        context: &ProviderContext<'_, '_, '_>,
        invocation: &InvocationInfo<'_, '_, '_>,
    ) -> Option<TUnion> {
        let requested = invocation.get_argument(0, &[b"abstract", b"name"])?;
        return made(
            &self.0,
            context.codebase(),
            context.get_expression_type(requested)?,
        );
    }
}

struct Methods(Arc<Table>);

impl Provider for Methods {
    fn meta() -> &'static ProviderMeta {
        return &METHOD_META;
    }
}

impl MethodReturnTypeProvider for Methods {
    fn targets() -> &'static [MethodTarget] {
        return &METHODS;
    }

    fn get_return_type(
        &self,
        context: &ProviderContext<'_, '_, '_>,
        class_name: &[u8],
        method_name: &[u8],
        invocation: &InvocationInfo<'_, '_, '_>,
    ) -> Option<TUnion> {
        let codebase = context.codebase();
        if !self
            .0
            .is_container(codebase, &String::from_utf8_lossy(class_name))
        {
            return None;
        }
        let requested = invocation.get_argument(0, &[b"abstract", b"id", b"tag"])?;
        let requested = context.get_expression_type(requested)?;
        if method_name.eq_ignore_ascii_case(TAGGED) {
            let [tag] = literal(requested)?.try_into().ok()?;
            return self.0.tagged(codebase, &tag);
        }
        return made(&self.0, codebase, requested);
    }
}

struct Services(Arc<Table>);

impl Provider for Services {
    fn meta() -> &'static ProviderMeta {
        return &SERVICE_META;
    }
}

impl Services {
    fn containers(&self, codebase: &CodebaseMetadata, union: Option<&TUnion>) -> Vec<String> {
        return union.map_or_else(Vec::new, |union| {
            return classes_of(union, None, Reading::Objects)
                .known()
                .iter()
                .filter(|class| return self.0.is_container(codebase, class))
                .cloned()
                .collect();
        });
    }

    fn property(
        &self,
        context: &HookContext<'_, '_>,
        object: &Expression<'_>,
        property: &ClassLikeMemberSelector<'_>,
    ) -> Option<TUnion> {
        let ClassLikeMemberSelector::Identifier(name) = property else {
            return None;
        };
        let codebase = context.codebase();
        let containers = self.containers(codebase, context.get_expression_type(object));
        if containers.is_empty() {
            return None;
        }
        let declared = format!("${}", String::from_utf8_lossy(name.value));
        let scope = context.current_class_name();
        let reads_declared = containers.iter().any(|class| {
            return codebase
                .get_declaring_property(class.as_bytes(), declared.as_bytes())
                .is_some_and(|property| {
                    return property.read_visibility == Visibility::Public
                        || scope.is_some_and(|scope| {
                            return codebase.is_instance_of(scope.as_bytes(), class.as_bytes())
                                || scope.as_bytes().eq_ignore_ascii_case(class.as_bytes());
                        });
                });
        });
        if reads_declared {
            return None;
        }
        return self.0.made(codebase, &String::from_utf8_lossy(name.value));
    }
}

impl ExpressionHook for Services {
    fn after_expression(
        &self,
        expression: &Expression<'_>,
        context: &mut HookContext<'_, '_>,
    ) -> HookResult<()> {
        let codebase = context.codebase();
        let resolved = match expression {
            Expression::ArrayAccess(access) => {
                if self
                    .containers(codebase, context.get_expression_type(access.array))
                    .is_empty()
                {
                    return Ok(());
                }
                context
                    .get_expression_type(access.index)
                    .and_then(|requested| return made(&self.0, codebase, requested))
            }
            Expression::Access(Access::Property(access)) => {
                self.property(context, access.object, &access.property)
            }
            Expression::Access(Access::NullSafeProperty(access)) => {
                self.property(context, access.object, &access.property)
            }
            _ => return Ok(()),
        };
        if let Some(resolved) = resolved {
            context.set_expression_type(expression, resolved);
        }
        return Ok(());
    }
}

pub(super) fn registry(table: &Arc<Table>) -> PluginRegistry {
    let mut registry = PluginRegistry::new();
    registry.register_function_provider(Functions(Arc::clone(table)));
    registry.register_method_provider(Methods(Arc::clone(table)));
    registry.register_expression_hook(Services(Arc::clone(table)));
    for plugin in libraries::ALL_PLUGINS {
        plugin.register(&mut registry);
    }
    return registry;
}
