use std::path::{Path, PathBuf};

use mago_names::ResolvedNames;
use mago_span::HasSpan;
use mago_syntax::cst::{
    ClassLikeMemberSelector, Expression, Literal, MethodCall, StaticMethodCall,
};
use mago_syntax::walker::Walker;

use super::location::{BOOTSTRAP_DIRECTORY, Location, Reader, Root, argument, lower};
use crate::members::Lines;

const APPLICATION: &[u8] = b"Illuminate\\Foundation\\Application";

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Application {
    pub(super) base: PathBuf,
    pub(super) app: PathBuf,
    pub(super) config: PathBuf,
    pub(super) bootstrap: PathBuf,
    pub(super) providers: Option<PathBuf>,
    pub(super) unresolved: Vec<u32>,
}

impl Application {
    pub(super) fn conventional(base: &Path) -> Self {
        return Self {
            base: base.to_path_buf(),
            app: base.join(Root::App.default_directory()),
            config: base.join(Root::Config.default_directory()),
            bootstrap: base.join(BOOTSTRAP_DIRECTORY),
            providers: None,
            unresolved: Vec::new(),
        };
    }

    pub(super) fn directory(&self, root: Root) -> PathBuf {
        return match root {
            Root::Base => self.base.clone(),
            Root::App => self.app.clone(),
            Root::Config => self.config.clone(),
            Root::Bootstrap => self.bootstrap.clone(),
            Root::Database | Root::Resources | Root::Public | Root::Storage | Root::Lang => {
                self.base.join(root.default_directory())
            }
        };
    }

    pub(crate) fn base(&self) -> &Path {
        return &self.base;
    }

    pub(crate) fn resources(&self) -> PathBuf {
        return self.directory(Root::Resources);
    }

    pub(crate) fn storage(&self) -> PathBuf {
        return self.directory(Root::Storage);
    }

    pub(crate) fn app(&self) -> &Path {
        return &self.app;
    }

    pub(crate) fn config(&self) -> &Path {
        return &self.config;
    }

    pub(crate) fn bootstrap(&self) -> &Path {
        return &self.bootstrap;
    }

    pub(crate) fn providers(&self) -> Option<&Path> {
        return self.providers.as_deref();
    }

    pub(crate) fn migrations(&self) -> PathBuf {
        return self.directory(Root::Database).join("migrations");
    }

    pub(crate) fn unresolved(&self) -> &[u32] {
        return &self.unresolved;
    }
}

pub(super) enum Base {
    Inferred,
    Given(Location),
}

#[derive(Default)]
pub(super) struct Wiring {
    pub(super) configure: Option<(u32, Base)>,
    pub(super) config: Option<(u32, Location)>,
    pub(super) app: Option<(u32, Location)>,
    pub(super) providers: Vec<(u32, bool)>,
}

pub(super) struct WiringReader<'w, 'arena> {
    pub(super) names: &'w ResolvedNames<'arena>,
    pub(super) lines: &'w Lines,
}

impl WiringReader<'_, '_> {
    const fn reader(&self) -> Reader<'_, '_> {
        return Reader {
            names: self.names,
            bound: &[],
        };
    }
}

impl<'ast, 'arena> Walker<'ast, 'arena, Wiring> for WiringReader<'_, 'arena> {
    fn walk_in_static_method_call(
        &self,
        call: &'ast StaticMethodCall<'arena>,
        wiring: &mut Wiring,
    ) {
        let (ClassLikeMemberSelector::Identifier(method), Expression::Identifier(class)) =
            (&call.method, call.class)
        else {
            return;
        };
        if !method.value.eq_ignore_ascii_case(b"configure")
            || !self.names.get(class).eq_ignore_ascii_case(APPLICATION)
        {
            return;
        }
        let base = argument(&call.argument_list, 0, "basePath")
            .filter(|base| {
                return !matches!(
                    base.unparenthesized(),
                    Expression::Literal(Literal::Null(_))
                );
            })
            .map_or(Base::Inferred, |base| {
                return Base::Given(self.reader().location(base));
            });
        let end = call.span().end.offset;
        wiring.configure = Some((self.lines.line(end), base));
        wiring.providers.push((end, true));
    }

    fn walk_in_method_call(&self, call: &'ast MethodCall<'arena>, wiring: &mut Wiring) {
        let ClassLikeMemberSelector::Identifier(method) = &call.method else {
            return;
        };
        let list = &call.argument_list;
        let line = self.lines.line(call.span().start.offset);
        match lower(method.value).as_str() {
            "useconfigpath" => {
                wiring.config = argument(list, 0, "path")
                    .map(|path| return (line, self.reader().location(path)));
            }
            "useapppath" => {
                wiring.app = argument(list, 0, "path")
                    .map(|path| return (line, self.reader().location(path)));
            }
            "withproviders" => {
                let enabled = !matches!(
                    argument(list, 1, "withBootstrapProviders").map(Expression::unparenthesized),
                    Some(Expression::Literal(Literal::False(_)))
                );
                wiring.providers.push((call.span().end.offset, enabled));
            }
            _ => {}
        }
    }
}
