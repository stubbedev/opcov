#[cfg(test)]
mod blade {
    use std::fs;
    use std::path::{Path, PathBuf};

    use mago_allocator::LocalArena;
    use mago_database::file::FileId;
    use mago_syntax::lexer::Lexer;
    use mago_syntax::parser::parse_file_content;
    use mago_syntax::settings::LexerSettings;
    use mago_syntax::token::TokenKind;
    use mago_syntax_core::input::Input;
    use opcov_php::blade::{
        Attribute, AttributeValue, Authorization, ClassShape, CompileError, Compiled,
        ComponentError, ComponentTarget, Components, Directives, EchoFormat, Entry, Environment,
        Handler, Inclusion, Invocation, Livewire, LivewireArguments, LivewireFinder, LivewireName,
        LivewireTarget, Lookup, Markers, Piece, Recognition, ShortOpenTag, SmartKeys, Stringables,
        ViewError, Views, WireKind, compile, is_single_file_component,
    };

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/blade");
    }

    struct Fixture {
        classes: Vec<(String, Vec<String>)>,
    }

    impl Lookup for Fixture {
        fn class(&self, name: &str) -> Option<ClassShape> {
            return self
                .classes
                .iter()
                .find(|(class, _)| return class.eq_ignore_ascii_case(name))
                .map(|(_, parameters)| {
                    return ClassShape {
                        parameters: parameters.clone(),
                    };
                });
        }

        fn entry(&self, path: &Path) -> Option<Entry> {
            return fs::metadata(path).ok().map(|metadata| {
                return if metadata.is_dir() {
                    Entry::Directory
                } else {
                    Entry::File
                };
            });
        }

        fn contents(&self, path: &Path) -> Option<String> {
            return fs::read_to_string(path).ok();
        }
    }

    fn hashed_classes() -> Vec<String> {
        return fs::read_to_string(root().join("hash_names.txt"))
            .unwrap()
            .lines()
            .map(str::to_owned)
            .collect();
    }

    fn fixture() -> Fixture {
        let mut classes: Vec<(String, Vec<String>)> = vec![
            (
                "App\\View\\Components\\Alert".to_owned(),
                vec!["type".to_owned(), "message".to_owned()],
            ),
            (
                "App\\View\\Components\\Forms\\Input".to_owned(),
                vec!["name".to_owned(), "label".to_owned()],
            ),
            (
                "Vendor\\Package\\Components\\Card".to_owned(),
                vec!["title".to_owned()],
            ),
            (
                "Illuminate\\View\\DynamicComponent".to_owned(),
                vec!["component".to_owned()],
            ),
            ("A\\B".to_owned(), Vec::new()),
            ("A\\Bcde".to_owned(), Vec::new()),
            ("Ab\\Cdefghijk".to_owned(), Vec::new()),
        ];
        classes.extend(
            hashed_classes()
                .into_iter()
                .map(|class| return (class, Vec::new())),
        );
        return Fixture { classes };
    }

    fn environment(livewire: bool) -> Environment {
        let mut views = Views::new(vec![root().join("views")]);
        let mut components = Components::new("App\\");
        components.component("App\\View\\Components\\Alert", Some("notice"), "");
        components.component_namespace("Vendor\\Package\\Components", "pkg");
        components.anonymous_component_path(&mut views, &root().join("kit"), Some("kit"));
        components.component("A\\B", Some("hash-tiny"), "");
        components.component("A\\Bcde", Some("hash-small"), "");
        components.component("Ab\\Cdefghijk", Some("hash-medium"), "");
        for (alias, class) in ["hash-mid", "hash-long", "hash-huge"]
            .iter()
            .zip(hashed_classes())
        {
            components.component(&class, Some(alias), "");
        }
        let mut directives = Directives::default();
        directives
            .directive(
                "datetime",
                Handler::Template(vec![
                    Piece::Text("<?php echo (".to_owned()),
                    Piece::Expression,
                    Piece::Text(")->format('m/d/Y H:i'); ?>".to_owned()),
                ]),
            )
            .unwrap();
        directives.condition("admin").unwrap();
        directives
            .alias_component("components.panel", Some("box"))
            .unwrap();
        directives
            .alias_include("partials.card", Some("card"))
            .unwrap();
        return Environment {
            base_path: "/srv/app".to_owned(),
            views,
            components,
            directives,
            echo: EchoFormat::Escaped,
            stringables: Stringables::Absent,
            short_open_tag: ShortOpenTag::Disabled,
            livewire: livewire.then(|| {
                return Livewire {
                    finder: LivewireFinder::new("App\\Livewire"),
                    markers: Markers::Injected,
                    keys: SmartKeys::Enabled,
                    cache: PathBuf::from("/srv/app/storage/framework/views/livewire"),
                };
            }),
        };
    }

    fn templates(directory: &str) -> Vec<PathBuf> {
        let mut found: Vec<PathBuf> = fs::read_dir(root().join(directory))
            .unwrap()
            .map(|entry| return entry.unwrap().path())
            .filter(|path| return path.to_string_lossy().ends_with(".blade.php"))
            .collect();
        found.sort();
        return found;
    }

    fn compile_fixture(template: &Path, livewire: bool) -> Compiled {
        let source = fs::read_to_string(template).unwrap();
        return compile(&source, None, &environment(livewire), &fixture())
            .unwrap_or_else(|error| panic!("{} failed to compile: {error}", template.display()));
    }

    fn expected(template: &Path) -> String {
        let path = template.to_string_lossy().replace(".blade.php", ".php");
        return fs::read_to_string(path).unwrap();
    }

    fn parse_errors(php: &str) -> usize {
        let arena = LocalArena::new();
        let program = parse_file_content(&arena, FileId::zero(), php.as_bytes());
        return program.errors.len();
    }

    fn assert_golden(directory: &str, livewire: bool) {
        let fixtures = templates(directory);
        assert!(!fixtures.is_empty(), "no {directory} fixtures");
        for template in fixtures {
            let compiled = compile_fixture(&template, livewire);
            assert_eq!(
                compiled.php(),
                expected(&template),
                "{} differs from Laravel's compiled output",
                template.display()
            );
        }
    }

    #[test]
    fn laravel_directives_compile_exactly_as_laravel() {
        assert_golden("laravel", false);
    }

    #[test]
    fn laravel_quirks_compile_exactly_as_laravel() {
        assert_golden("quirks", false);
    }

    #[test]
    fn livewire_templates_compile_exactly_as_livewire() {
        assert_golden("livewire", true);
    }

    #[test]
    fn islands_are_extracted_exactly_as_livewire_writes_them() {
        let template = root().join("livewire/islands.blade.php");
        let compiled = compile_fixture(&template, true);
        let mut islands: Vec<(String, String)> = compiled
            .islands()
            .iter()
            .map(|island| return (island.token.clone(), island.source.clone()))
            .collect();
        islands.sort();
        let mut written: Vec<(String, String)> =
            fs::read_dir(root().join("livewire/islands.islands"))
                .unwrap()
                .map(|entry| {
                    let path = entry.unwrap().path();
                    let token = path
                        .file_name()
                        .unwrap()
                        .to_string_lossy()
                        .trim_end_matches(".blade.php")
                        .to_owned();
                    return (token, fs::read_to_string(path).unwrap());
                })
                .collect();
        written.sort();
        assert_eq!(
            islands, written,
            "island sources differ from Livewire's extracted files"
        );
        for island in compiled.islands() {
            assert_eq!(
                parse_errors(island.compiled.php()),
                0,
                "island {} must parse",
                island.token
            );
        }
    }

    #[test]
    fn compiled_templates_parse() {
        for (directory, livewire) in [("laravel", false), ("livewire", true)] {
            for template in templates(directory) {
                let compiled = compile_fixture(&template, livewire);
                assert_eq!(
                    parse_errors(compiled.php()),
                    0,
                    "{} compiled to PHP that does not parse",
                    template.display()
                );
            }
        }
    }

    fn method_offset(php: &str, method: &str) -> usize {
        let mut lexer = Lexer::new(
            Input::new(FileId::zero(), php.as_bytes()),
            LexerSettings {
                enable_short_tags: false,
            },
        );
        let mut previous = None;
        while let Some(token) = lexer.advance() {
            let token = token.unwrap();
            if token.kind == TokenKind::Identifier
                && token.value == method.as_bytes()
                && previous == Some(TokenKind::MinusGreaterThan)
            {
                return usize::try_from(token.start.offset).unwrap();
            }
            if !token.kind.is_trivia() {
                previous = Some(token.kind);
            }
        }
        panic!("{method} is not called in the compiled PHP");
    }

    #[test]
    fn method_calls_map_back_to_their_template_lines() {
        let template = "<ul>\n@foreach ($order->lines() as $line)\n    <li>{{ $line->total() }}</li>\n@endforeach\n</ul>\n<x-alert type=\"info\" :message=\"$flash->text()\" />\n@php\n    $summary = $order->summary();\n@endphp\n";
        let compiled = compile(template, None, &environment(false), &fixture()).unwrap();
        assert_eq!(parse_errors(compiled.php()), 0, "compiled PHP must parse");
        for method in ["lines", "total", "text", "summary"] {
            let call = template
                .find(&format!("->{method}("))
                .unwrap()
                .saturating_add(2);
            let before = template.get(..call).unwrap();
            let line = u32::try_from(before.matches('\n').count())
                .unwrap()
                .saturating_add(1);
            let column = u32::try_from(
                call.saturating_sub(
                    before
                        .rfind('\n')
                        .map_or(0, |newline| return newline.saturating_add(1)),
                ),
            )
            .unwrap()
            .saturating_add(1);
            let location = compiled
                .locate(method_offset(compiled.php(), method))
                .unwrap();
            assert_eq!(
                (location.offset, location.line, location.column),
                (u32::try_from(call).unwrap(), line, column),
                "{method} maps to the wrong template position"
            );
        }
    }

    #[test]
    fn generated_code_maps_to_the_construct_that_produced_it() {
        let template = "a\n  @if($x)\nb\n@endif\n";
        let compiled = compile(template, None, &environment(false), &fixture()).unwrap();
        let endif = compiled.php().find("endif").unwrap();
        assert_eq!(
            compiled.locate(endif).unwrap().line,
            4,
            "@endif output maps to its line"
        );
        let opening = compiled.php().find("<?php if").unwrap();
        let location = compiled.locate(opening).unwrap();
        assert_eq!(
            (location.line, location.column),
            (2, 3),
            "@if output maps to its directive"
        );
    }

    #[test]
    fn view_references_are_collected() {
        let compiled = compile_fixture(&root().join("laravel/includes.blade.php"), false);
        let views: Vec<(Inclusion, Vec<String>, u32)> = compiled
            .references()
            .views
            .iter()
            .map(|view| return (view.inclusion, view.names.clone(), view.location.line))
            .collect();
        let names = |values: &[&str]| {
            return values
                .iter()
                .map(|value| return (*value).to_owned())
                .collect::<Vec<_>>();
        };
        assert_eq!(
            views,
            vec![
                (Inclusion::Include, names(&["partials.header"]), 1),
                (Inclusion::Include, names(&["partials.nav"]), 2),
                (Inclusion::IncludeIf, names(&["partials.optional"]), 3),
                (Inclusion::IncludeWhen, names(&["partials.admin"]), 4),
                (Inclusion::IncludeUnless, names(&["partials.visible"]), 5),
                (
                    Inclusion::IncludeFirst,
                    names(&["custom.footer", "partials.footer"]),
                    6
                ),
                (Inclusion::IncludeIsolated, names(&["partials.isolated"]), 7),
                (
                    Inclusion::Each,
                    names(&["partials.item", "partials.empty"]),
                    8
                ),
                (Inclusion::Each, names(&["partials.row"]), 9),
                (Inclusion::Component, names(&["components.legacy"]), 39),
                (
                    Inclusion::ComponentFirst,
                    names(&["custom.alert", "components.alert"]),
                    45
                ),
            ],
            "include, each and component references"
        );
        let layouts = compile_fixture(&root().join("laravel/layouts.blade.php"), false);
        let extended: Vec<(Inclusion, Vec<String>)> = layouts
            .references()
            .views
            .iter()
            .map(|view| return (view.inclusion, view.names.clone()))
            .collect();
        assert_eq!(
            extended,
            vec![
                (Inclusion::Extends, names(&["layouts.app"])),
                (
                    Inclusion::ExtendsFirst,
                    names(&["custom.layout", "layouts.app"])
                ),
            ],
            "extends references"
        );
    }

    #[test]
    fn injections_abilities_and_unknown_directives_are_reported() {
        let compiled = compile_fixture(&root().join("laravel/includes.blade.php"), false);
        let injections: Vec<(String, Option<String>)> = compiled
            .references()
            .injections
            .iter()
            .map(|injection| return (injection.variable.clone(), injection.class.clone()))
            .collect();
        assert_eq!(
            injections,
            vec![
                (
                    "metrics".to_owned(),
                    Some("App\\Services\\MetricsService".to_owned())
                ),
                ("clock".to_owned(), Some("App\\Support\\Clock".to_owned())),
            ],
            "@inject references"
        );
        let conditionals = compile_fixture(&root().join("laravel/conditionals.blade.php"), false);
        let abilities: Vec<(Authorization, Vec<String>, Vec<String>)> = conditionals
            .references()
            .abilities
            .iter()
            .map(|ability| {
                return (
                    ability.authorization,
                    ability.abilities.clone(),
                    ability.arguments.clone(),
                );
            })
            .collect();
        let post = vec!["$post".to_owned()];
        assert_eq!(
            abilities,
            vec![
                (Authorization::Can, vec!["update".to_owned()], post.clone()),
                (
                    Authorization::Elsecan,
                    vec!["view".to_owned()],
                    post.clone()
                ),
                (
                    Authorization::Cannot,
                    vec!["delete".to_owned()],
                    post.clone()
                ),
                (
                    Authorization::Elsecannot,
                    vec!["archive".to_owned()],
                    post.clone()
                ),
                (
                    Authorization::Canany,
                    vec!["edit".to_owned(), "publish".to_owned()],
                    post.clone()
                ),
                (Authorization::Elsecanany, vec!["read".to_owned()], post),
            ],
            "@can family abilities"
        );
        let custom = compile_fixture(&root().join("laravel/custom.blade.php"), false);
        let directives: Vec<(String, Option<String>, Recognition, u32)> = custom
            .references()
            .directives
            .iter()
            .map(|directive| {
                return (
                    directive.name.clone(),
                    directive.arguments.clone(),
                    directive.recognition,
                    directive.location.line,
                );
            })
            .collect();
        assert_eq!(
            directives,
            vec![
                (
                    "unknownDirective".to_owned(),
                    Some("($foo)".to_owned()),
                    Recognition::Unknown,
                    15
                ),
                ("click".to_owned(), None, Recognition::Unknown, 16),
                (
                    "media".to_owned(),
                    Some("(max-width: 600px)".to_owned()),
                    Recognition::Unknown,
                    17
                ),
            ],
            "unrecognised directives are reported with their line"
        );
    }

    #[test]
    fn opaque_custom_directives_are_reported_not_dropped() {
        let mut environment = environment(false);
        environment
            .directives
            .directive("money", Handler::Opaque)
            .unwrap();
        let compiled = compile(
            "<p>@money($order->total())</p>",
            None,
            &environment,
            &fixture(),
        )
        .unwrap();
        assert_eq!(
            compiled.php(),
            "<p></p>",
            "an opaque directive compiles to nothing"
        );
        let directive = compiled.references().directives.first().unwrap();
        assert_eq!(directive.name, "money", "the opaque directive is reported");
        assert_eq!(
            directive.recognition,
            Recognition::Opaque,
            "it is reported as opaque"
        );
        assert_eq!(
            directive.arguments.as_deref(),
            Some("($order->total())"),
            "with its arguments"
        );
    }

    #[test]
    fn component_tags_are_resolved_with_their_attributes() {
        let compiled = compile_fixture(&root().join("laravel/components.blade.php"), false);
        let components: Vec<(String, ComponentTarget, u32)> = compiled
            .references()
            .components
            .iter()
            .map(|component| {
                return (
                    component.name.clone(),
                    component.target.clone(),
                    component.location.line,
                );
            })
            .collect();
        let kit = components
            .iter()
            .find(|(name, _, _)| return name == "kit::button")
            .map(|(_, target, _)| return target.clone())
            .unwrap();
        let ComponentTarget::View(kit_view) = kit else {
            panic!("kit::button resolves to an anonymous view");
        };
        assert!(
            kit_view.ends_with("::button"),
            "kit::button resolves through the kit path"
        );
        assert_eq!(
            components,
            vec![
                (
                    "alert".to_owned(),
                    ComponentTarget::Class("App\\View\\Components\\Alert".to_owned()),
                    1
                ),
                (
                    "notice".to_owned(),
                    ComponentTarget::Class("App\\View\\Components\\Alert".to_owned()),
                    2
                ),
                (
                    "forms.input".to_owned(),
                    ComponentTarget::Class("App\\View\\Components\\Forms\\Input".to_owned()),
                    3
                ),
                (
                    "pkg::card".to_owned(),
                    ComponentTarget::Class("Vendor\\Package\\Components\\Card".to_owned()),
                    4
                ),
                (
                    "kit::button".to_owned(),
                    ComponentTarget::View(kit_view),
                    10
                ),
                (
                    "panel".to_owned(),
                    ComponentTarget::View("components.panel".to_owned()),
                    11
                ),
                (
                    "menu".to_owned(),
                    ComponentTarget::View("components.menu.index".to_owned()),
                    14
                ),
                (
                    "dynamic-component".to_owned(),
                    ComponentTarget::Class("Illuminate\\View\\DynamicComponent".to_owned()),
                    15
                ),
                (
                    "alert".to_owned(),
                    ComponentTarget::Class("App\\View\\Components\\Alert".to_owned()),
                    16
                ),
            ],
            "component tags and their resolution"
        );
    }

    #[test]
    fn component_tag_attributes_are_reported() {
        let compiled = compile_fixture(&root().join("laravel/components.blade.php"), false);
        let first = compiled.references().components.first().unwrap();
        assert_eq!(first.segments, vec!["alert".to_owned()], "x-alert segments");
        assert_eq!(
            first.attributes,
            vec![
                Attribute {
                    name: "type".to_owned(),
                    value: AttributeValue::Literal("'error'".to_owned())
                },
                Attribute {
                    name: "message".to_owned(),
                    value: AttributeValue::Expression("$errors->first('email')".to_owned())
                },
                Attribute {
                    name: "class".to_owned(),
                    value: AttributeValue::Literal("'mt-4'".to_owned())
                },
            ],
            "x-alert attributes"
        );
        let card = &compiled.references().components[3];
        assert_eq!(
            card.namespace.as_deref(),
            Some("pkg"),
            "x-pkg::card namespace"
        );
        let input = &compiled.references().components[2];
        assert!(
            input
                .attributes
                .iter()
                .any(|attribute| return attribute.name == "required"
                    && attribute.value == AttributeValue::Flag),
            "valueless attributes are flags"
        );
    }

    #[test]
    fn missing_components_fail_like_laravel() {
        let error =
            compile("<x-missing-thing />", None, &environment(false), &fixture()).unwrap_err();
        let CompileError::Component { error, location } = error else {
            panic!("a missing component is a component error");
        };
        assert_eq!(
            error,
            ComponentError::Missing("missing-thing".to_owned()),
            "names the component"
        );
        assert_eq!(location.line, 1, "points at the tag");
    }

    #[test]
    fn malformed_loops_fail_like_laravel() {
        let error = compile(
            "@foreach($items)\n@endforeach",
            None,
            &environment(false),
            &fixture(),
        )
        .unwrap_err();
        assert!(
            matches!(error, CompileError::Malformed { ref directive, .. } if directive == "foreach"),
            "a @foreach without `as` is malformed: {error:?}"
        );
    }

    #[test]
    fn livewire_components_and_wire_directives_are_collected() {
        let compiled = compile_fixture(&root().join("livewire/tags.blade.php"), true);
        let keys: Vec<(Option<String>, u32)> = compiled
            .references()
            .livewire
            .iter()
            .map(|reference| return (reference.key.clone(), reference.location.line))
            .collect();
        assert_eq!(
            keys,
            vec![
                (Some("'counter-main'".to_owned()), 2),
                (Some("'list-'.e($listId).''".to_owned()), 3),
                (Some("$range".to_owned()), 7),
                (None, 8),
                (None, 9),
                (None, 15),
            ],
            "livewire keys and lines"
        );
        let names: Vec<LivewireName> = compiled
            .references()
            .livewire
            .iter()
            .map(|reference| return reference.component.clone())
            .collect();
        assert_eq!(
            names,
            vec![
                LivewireName::Literal("counter".to_owned()),
                LivewireName::Literal("todo-list".to_owned()),
                LivewireName::Literal("stats-panel".to_owned()),
                LivewireName::Dynamic("$dynamicName".to_owned()),
                LivewireName::Dynamic("$widget".to_owned()),
                LivewireName::Literal("admin.users-table".to_owned()),
            ],
            "every Livewire component reference in template order"
        );
        let counter = compiled.references().livewire.first().unwrap();
        assert_eq!(
            counter.arguments,
            LivewireArguments::Attributes(vec![
                Attribute {
                    name: "count".to_owned(),
                    value: AttributeValue::Expression("$start".to_owned())
                },
                Attribute {
                    name: "label".to_owned(),
                    value: AttributeValue::Literal("'Clicks'".to_owned())
                },
            ]),
            "livewire tag attributes"
        );
    }

    type Named = Vec<(Vec<String>, Invocation)>;

    #[test]
    fn wire_directives_name_the_members_they_use() {
        let directives = compile_fixture(&root().join("livewire/directives.blade.php"), true);
        let wire: Vec<(String, WireKind, Named)> = directives
            .references()
            .wire
            .iter()
            .map(|wire| {
                return (
                    wire.name.clone(),
                    wire.kind,
                    wire.references
                        .iter()
                        .map(|reference| return (reference.path.clone(), reference.invocation))
                        .collect(),
                );
            })
            .collect();
        let path = |segments: &[&str]| {
            return segments
                .iter()
                .map(|segment| return (*segment).to_owned())
                .collect::<Vec<_>>();
        };
        assert_eq!(
            wire,
            vec![
                (
                    "click".to_owned(),
                    WireKind::Action,
                    vec![(path(&["increment"]), Invocation::Read)]
                ),
                (
                    "click".to_owned(),
                    WireKind::Action,
                    vec![
                        (path(&["save"]), Invocation::Call),
                        (path(&["item", "id"]), Invocation::Read)
                    ],
                ),
                (
                    "submit".to_owned(),
                    WireKind::Action,
                    vec![(path(&["submitForm"]), Invocation::Read)]
                ),
                (
                    "model".to_owned(),
                    WireKind::Model,
                    vec![(path(&["form", "email"]), Invocation::Read)]
                ),
                ("loading".to_owned(), WireKind::Other, Vec::new()),
                (
                    "target".to_owned(),
                    WireKind::Target,
                    vec![
                        (path(&["save"]), Invocation::Read),
                        (path(&["submitForm"]), Invocation::Read)
                    ],
                ),
                (
                    "poll".to_owned(),
                    WireKind::Action,
                    vec![(path(&["refreshStats"]), Invocation::Read)]
                ),
                (
                    "init".to_owned(),
                    WireKind::Action,
                    vec![(path(&["loadData"]), Invocation::Read)]
                ),
                (
                    "show".to_owned(),
                    WireKind::Reactive,
                    vec![(path(&["isOpen"]), Invocation::Read)]
                ),
                (
                    "text".to_owned(),
                    WireKind::Reactive,
                    vec![(path(&["$parent", "count"]), Invocation::Read)]
                ),
                (
                    "click".to_owned(),
                    WireKind::Action,
                    vec![(path(&["$set"]), Invocation::Call)]
                ),
                (
                    "click".to_owned(),
                    WireKind::Action,
                    vec![(path(&["$refresh"]), Invocation::Read)]
                ),
            ],
            "wire directives with the members they name"
        );
        let modifiers = &directives.references().wire[1].modifiers;
        assert_eq!(
            modifiers,
            &vec!["prevent".to_owned()],
            "wire:click.prevent modifiers"
        );
    }

    #[test]
    fn views_resolve_to_files_like_the_file_view_finder() {
        let mut views = Views::new(vec![PathBuf::from("/app/resources/views")]);
        views.add_namespace("mail", PathBuf::from("/app/vendor/mail"));
        assert_eq!(
            views.candidates("emails.welcome").unwrap(),
            vec![
                PathBuf::from("/app/resources/views/emails/welcome.blade.php"),
                PathBuf::from("/app/resources/views/emails/welcome.php"),
                PathBuf::from("/app/resources/views/emails/welcome.css"),
                PathBuf::from("/app/resources/views/emails/welcome.html"),
            ],
            "dot names become paths under each view path"
        );
        assert_eq!(
            views
                .candidates("mail::html.button")
                .unwrap()
                .first()
                .unwrap(),
            &PathBuf::from("/app/vendor/mail/html/button.blade.php"),
            "hinted names use the namespace paths"
        );
        assert_eq!(
            views.candidates("unknown::x"),
            Err(ViewError::UnknownHint("unknown".to_owned())),
            "an unknown hint is an error"
        );
        assert_eq!(
            views.candidates("a::b::c"),
            Err(ViewError::InvalidName("a::b::c".to_owned())),
            "two hints are invalid"
        );
        let local = Views::new(vec![root().join("views")]);
        assert_eq!(
            local.find("components.menu.index", &fixture()).unwrap(),
            root().join("views/components/menu/index.blade.php"),
            "find returns the first existing candidate"
        );
    }

    #[test]
    fn components_resolve_like_the_component_tag_compiler() {
        let environment = environment(false);
        let fixture = fixture();
        let resolve = |name: &str| {
            return environment
                .components
                .resolve(name, &environment.views, &fixture);
        };
        assert_eq!(
            resolve("forms.input"),
            Ok(ComponentTarget::Class(
                "App\\View\\Components\\Forms\\Input".to_owned()
            )),
            "dotted names become nested classes"
        );
        assert_eq!(
            resolve("panel"),
            Ok(ComponentTarget::View("components.panel".to_owned())),
            "anonymous view"
        );
        assert_eq!(
            resolve("menu"),
            Ok(ComponentTarget::View("components.menu.index".to_owned())),
            "index view"
        );
        assert_eq!(
            resolve("mail::message"),
            Ok(ComponentTarget::Mail("mail::message".to_owned())),
            "mail components"
        );
        let mut nested = Fixture {
            classes: vec![("App\\View\\Components\\Table\\Table".to_owned(), Vec::new())],
        };
        nested.classes.push(("Unrelated".to_owned(), Vec::new()));
        assert_eq!(
            environment
                .components
                .resolve("table", &environment.views, &nested),
            Ok(ComponentTarget::Class(
                "App\\View\\Components\\Table\\Table".to_owned()
            )),
            "a self-named nested class is found"
        );
        let mut aliased = Components::new("App\\");
        aliased.component("App\\View\\Components\\Missing", Some("gone"), "");
        assert_eq!(
            aliased.resolve("gone", &environment.views, &fixture),
            Err(ComponentError::MissingAlias {
                alias: "App\\View\\Components\\Missing".to_owned(),
                component: "gone".to_owned(),
            }),
            "an alias to nothing fails like Laravel"
        );
        let mut generated = Components::new("App\\");
        generated.component("App\\View\\Components\\Forms\\DatePicker", None, "");
        generated.component("Vendor\\Ui\\FancyButton", None, "ui");
        assert!(
            generated
                .resolve(
                    "forms:date-picker",
                    &environment.views,
                    &Fixture {
                        classes: vec![(
                            "App\\View\\Components\\Forms\\DatePicker".to_owned(),
                            Vec::new()
                        )],
                    }
                )
                .is_ok(),
            "aliases derived from View\\Components namespaces use colons"
        );
        assert!(
            generated
                .resolve(
                    "ui-fancy-button",
                    &environment.views,
                    &Fixture {
                        classes: vec![("Vendor\\Ui\\FancyButton".to_owned(), Vec::new())],
                    }
                )
                .is_ok(),
            "prefixed aliases use the kebab class basename"
        );
    }

    struct Tree {
        files: Vec<(PathBuf, Option<String>)>,
        classes: Vec<String>,
    }

    impl Lookup for Tree {
        fn class(&self, name: &str) -> Option<ClassShape> {
            return self
                .classes
                .iter()
                .any(|class| return class == name)
                .then(|| {
                    return ClassShape {
                        parameters: Vec::new(),
                    };
                });
        }

        fn entry(&self, path: &Path) -> Option<Entry> {
            return self
                .files
                .iter()
                .find(|(file, _)| return file == path)
                .map(|(_, contents)| {
                    return if contents.is_some() {
                        Entry::File
                    } else {
                        Entry::Directory
                    };
                });
        }

        fn contents(&self, path: &Path) -> Option<String> {
            return self
                .files
                .iter()
                .find(|(file, _)| return file == path)
                .and_then(|(_, contents)| return contents.clone());
        }
    }

    #[test]
    fn livewire_components_resolve_like_livewire_4() {
        let mut finder = LivewireFinder::new("App\\Livewire");
        finder.add_location(Some(PathBuf::from("/app/resources/views/components")), None);
        finder.add_namespace(
            "admin",
            Some(PathBuf::from("/app/modules/admin")),
            Some("Modules\\Admin\\Livewire"),
        );
        let single = "<?php\n\nuse Livewire\\Component;\n\nnew #[Layout('app')] class extends Component {\n    public $count = 0;\n};\n?>\n<div>{{ $count }}</div>\n";
        let tree = Tree {
            files: vec![
                (
                    PathBuf::from("/app/resources/views/components/\u{26A1}counter.blade.php"),
                    Some(single.to_owned()),
                ),
                (
                    PathBuf::from("/app/resources/views/components/post/editor"),
                    None,
                ),
                (
                    PathBuf::from("/app/resources/views/components/post/editor/editor.php"),
                    Some(String::new()),
                ),
                (
                    PathBuf::from("/app/resources/views/components/post/editor/editor.blade.php"),
                    Some(String::new()),
                ),
                (
                    PathBuf::from("/app/resources/views/components/plain.blade.php"),
                    Some("<div></div>".to_owned()),
                ),
            ],
            classes: vec![
                "App\\Livewire\\Dashboard\\Stats".to_owned(),
                "App\\Livewire\\Settings\\Index".to_owned(),
                "Modules\\Admin\\Livewire\\UsersTable".to_owned(),
            ],
        };
        assert_eq!(
            finder.resolve("dashboard.stats", &tree),
            Some(LivewireTarget::Class(
                "App\\Livewire\\Dashboard\\Stats".to_owned()
            )),
            "class components by studly segments"
        );
        assert_eq!(
            finder.resolve("settings", &tree),
            Some(LivewireTarget::Class(
                "App\\Livewire\\Settings\\Index".to_owned()
            )),
            "index classes"
        );
        assert_eq!(
            finder.resolve("admin::users-table", &tree),
            Some(LivewireTarget::Class(
                "Modules\\Admin\\Livewire\\UsersTable".to_owned()
            )),
            "namespaced class components"
        );
        assert_eq!(
            finder.resolve("counter", &tree),
            Some(LivewireTarget::SingleFile(PathBuf::from(
                "/app/resources/views/components/\u{26A1}counter.blade.php"
            ))),
            "single-file components with the zap prefix"
        );
        assert_eq!(
            finder.resolve("post/editor", &tree),
            Some(LivewireTarget::MultiFile(PathBuf::from(
                "/app/resources/views/components/post/editor"
            ))),
            "multi-file components, slash names normalised to dots"
        );
        assert_eq!(
            finder.resolve("plain", &tree),
            None,
            "a view without `new class` is not a component"
        );
        assert!(
            is_single_file_component(single),
            "SFC detection sees attributes before class"
        );
        assert!(
            !is_single_file_component("<?php $x = new Foo; ?>"),
            "a plain new is not an SFC"
        );
    }

    #[test]
    fn invalid_directive_names_are_rejected() {
        let mut directives = Directives::default();
        assert!(
            directives.directive("bad-name", Handler::Opaque).is_err(),
            "dashes are not allowed"
        );
        assert!(
            directives.directive("pkg::name", Handler::Opaque).is_ok(),
            "one namespace is allowed"
        );
    }

    #[test]
    fn echo_settings_change_the_echo_format() {
        let mut environment = environment(false);
        environment.echo = EchoFormat::NotDoubleEncoded;
        environment.stringables = Stringables::Registered;
        let compiled = compile("{{ $a }}", None, &environment, &fixture()).unwrap();
        assert_eq!(
            compiled.php(),
            "<?php $__bladeCompiler = app('blade.compiler'); ?><?php echo e($__bladeCompiler->applyEchoHandler($a), false); ?>",
            "withoutDoubleEncoding and stringable handlers"
        );
    }

    #[test]
    fn once_without_an_id_gets_a_deterministic_unique_id() {
        let template =
            "@once\na\n@endonce\n@once\nb\n@endonce\n@pushOnce('scripts')\nc\n@endPushOnce\n";
        let first = compile(template, None, &environment(false), &fixture()).unwrap();
        let second = compile(template, None, &environment(false), &fixture()).unwrap();
        assert_eq!(first.php(), second.php(), "ids are stable across compiles");
        let ids: Vec<&str> = first
            .php()
            .match_indices("hasRenderedOnce('")
            .map(|(start, marker)| {
                return first
                    .php()
                    .get(start + marker.len()..start + marker.len() + 36)
                    .unwrap();
            })
            .collect();
        assert_eq!(ids.len(), 3, "every once block gets an id");
        assert!(
            ids[0] != ids[1] && ids[1] != ids[2],
            "ids are unique per block: {ids:?}"
        );
        for id in ids {
            let groups: Vec<usize> = id.split('-').map(str::len).collect();
            assert_eq!(groups, vec![8, 4, 4, 4, 12], "{id} is shaped like a UUID");
        }
        let elsewhere = compile(
            template,
            Some("/srv/app/resources/views/other.blade.php"),
            &environment(false),
            &fixture(),
        )
        .unwrap();
        assert_ne!(first.php(), elsewhere.php(), "ids differ between views");
    }

    #[test]
    fn short_open_tags_follow_the_ini_setting() {
        let template = "{{ $a }}<? echo '{{ $b }}' ?>{{ $c }}";
        let disabled = compile(template, None, &environment(false), &fixture()).unwrap();
        assert_eq!(
            disabled.php(),
            "<?php echo e($a); ?><? echo '<?php echo e($b); ?>' ?><?php echo e($c); ?>",
            "without short_open_tag `<?` is markup"
        );
        let mut enabled = environment(false);
        enabled.short_open_tag = ShortOpenTag::Enabled;
        let compiled = compile(template, None, &enabled, &fixture()).unwrap();
        assert_eq!(
            compiled.php(),
            "<?php echo e($a); ?><? echo '{{ $b }}' ?><?php echo e($c); ?>",
            "with short_open_tag `<?` opens PHP"
        );
    }

    #[test]
    fn locations_outside_the_output_are_none() {
        let compiled = compile("{{ $a }}", None, &environment(false), &fixture()).unwrap();
        assert!(
            compiled.locate(compiled.php().len()).is_none(),
            "past the end has no origin"
        );
        assert!(compiled.locate(0).is_some(), "the first byte has an origin");
    }

    #[test]
    fn wire_attributes_inside_verbatim_blocks_are_reported() {
        let template = "@verbatim\n<button wire:click=\"refresh\">{{ raw }}</button>\n@endverbatim\n{{-- <a wire:click=\"hidden\"> --}}\n";
        let compiled = compile(template, None, &environment(true), &fixture()).unwrap();
        let names: Vec<(String, u32)> = compiled
            .references()
            .wire
            .iter()
            .map(|wire| return (wire.references[0].path[0].clone(), wire.location.line))
            .collect();
        assert_eq!(
            names,
            vec![("refresh".to_owned(), 2)],
            "verbatim markup is rendered, comments are not"
        );
    }

    #[test]
    fn registered_components_resolve_through_their_registrations() {
        let fixture = fixture();
        let mut views = Views::new(vec![root().join("views")]);
        views.add_namespace("ui", root().join("views"));
        let mut components = Components::new("App\\");
        components.anonymous_component_namespace("components/menu", Some("nav"));
        assert_eq!(
            components.resolve("nav::index", &views, &fixture),
            Ok(ComponentTarget::View("components.menu.index".to_owned())),
            "an anonymous namespace maps its prefix to a view directory"
        );
        assert_eq!(
            components.resolve("ui::panel", &views, &fixture),
            Ok(ComponentTarget::View("ui::components.panel".to_owned())),
            "a hinted component name looks under the hint's components directory"
        );
        let mut finder = LivewireFinder::new("App\\Livewire");
        finder.add_class_component(Some("checkout"), "\\Shop\\Livewire\\Checkout");
        finder.add_class_component(None, "Shop\\Livewire\\Cart");
        let tree = Tree {
            files: Vec::new(),
            classes: vec!["Shop\\Livewire\\Checkout".to_owned()],
        };
        assert_eq!(
            finder.resolve("checkout", &tree),
            Some(LivewireTarget::Class("Shop\\Livewire\\Checkout".to_owned())),
            "explicitly registered class components"
        );
        assert_eq!(
            finder.resolve("missing", &tree),
            None,
            "unknown components resolve to nothing"
        );
    }
}
