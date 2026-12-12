use std::collections::{HashMap, HashSet};

use mago_analyzer::artifacts::AnalysisArtifacts;

use mago_span::{HasSpan, Span};
use mago_syntax::cst::{
    ClassLikeMemberSelector, Expression, Foreach, MethodCall, NullSafeMethodCall,
    NullSafePropertyAccess, Program, PropertyAccess,
};
use mago_syntax::walker::Walker;

use crate::syntax::is_this;
use crate::types::{Classes, Reading, classes_of, literal_strings};

pub(crate) enum Holder {
    Objects(Vec<String>),
    Unknown,
}

pub(crate) struct Read {
    pub(crate) holder: Holder,
    pub(crate) called: Option<String>,
    pub(crate) iterated: bool,
}

struct Reads<'p> {
    property: &'p str,
}

struct Found<'a> {
    artifacts: &'a AnalysisArtifacts,
    reads: Vec<Read>,
    calls: HashMap<(u32, u32), String>,
    iterated: HashSet<(u32, u32)>,
}

impl Reads<'_> {
    fn may_name(&self, span: Span, found: &Found<'_>) -> bool {
        let Some(union) = found.artifacts.get_expression_type(&span) else {
            return true;
        };
        let names = literal_strings(union);
        return names.len() != union.types.len()
            || names.iter().any(|name| return name == self.property);
    }

    fn read(
        &self,
        object: &Expression<'_>,
        selector: &ClassLikeMemberSelector<'_>,
        span: Span,
        found: &mut Found<'_>,
    ) {
        if is_this(object.unparenthesized()) {
            return;
        }
        let named = match selector {
            ClassLikeMemberSelector::Identifier(identifier) => {
                identifier.value == self.property.as_bytes()
            }
            ClassLikeMemberSelector::Variable(variable) => self.may_name(variable.span(), found),
            ClassLikeMemberSelector::Expression(expression) => {
                self.may_name(expression.expression.span(), found)
            }
            ClassLikeMemberSelector::Missing(_) => true,
        };
        if !named {
            return;
        }
        let holder = holder(found.artifacts, object.span());
        let key = (span.start.offset, span.end.offset);
        let called = found.calls.get(&key).cloned();
        let iterated = found.iterated.contains(&key);
        found.reads.push(Read {
            holder,
            called,
            iterated,
        });
    }
}

pub(super) fn holder(artifacts: &AnalysisArtifacts, span: Span) -> Holder {
    return artifacts
        .get_expression_type(&span)
        .map_or(Holder::Unknown, |union| {
            return match classes_of(union, None, Reading::Objects) {
                Classes::Known(classes) => Holder::Objects(classes),
                Classes::Open(_) => Holder::Unknown,
            };
        });
}

fn called(object: &Expression<'_>, selector: &ClassLikeMemberSelector<'_>, found: &mut Found<'_>) {
    if let ClassLikeMemberSelector::Identifier(identifier) = selector {
        let span = object.unparenthesized().span();
        found.calls.insert(
            (span.start.offset, span.end.offset),
            String::from_utf8_lossy(identifier.value).into_owned(),
        );
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Found<'_>> for Reads<'_> {
    fn walk_in_foreach(&self, foreach: &'ast Foreach<'arena>, found: &mut Found<'_>) {
        let span = foreach.expression.unparenthesized().span();
        found.iterated.insert((span.start.offset, span.end.offset));
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, found: &mut Found<'_>) {
        called(call.object, &call.method, found);
    }

    fn walk_in_null_safe_method_call(
        &self,
        call: &'ast NullSafeMethodCall<'arena>,
        found: &mut Found<'_>,
    ) {
        called(call.object, &call.method, found);
    }

    fn walk_in_property_access(&self, access: &'ast PropertyAccess<'arena>, found: &mut Found<'_>) {
        self.read(access.object, &access.property, access.span(), found);
    }

    fn walk_in_null_safe_property_access(
        &self,
        access: &'ast NullSafePropertyAccess<'arena>,
        found: &mut Found<'_>,
    ) {
        self.read(access.object, &access.property, access.span(), found);
    }
}

pub(crate) fn reads(
    program: &Program<'_>,
    artifacts: &AnalysisArtifacts,
    property: &str,
) -> Vec<Read> {
    let mut found = Found {
        artifacts,
        reads: Vec::new(),
        calls: HashMap::new(),
        iterated: HashSet::new(),
    };
    Reads { property }.walk_program(program, &mut found);
    return found.reads;
}
