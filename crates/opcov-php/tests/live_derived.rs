#[cfg(test)]
mod live_derived {
    use std::fs;
    use std::path::{Path, PathBuf};

    use opcov_php::{Index, Project, Refresh, Request};

    const TARGETS: [&str; 6] = [
        "method App\\Reports\\Report::render",
        "method App\\Reports\\Summary::render",
        "method App\\Search\\QdrantIndexStrategy::buildDocument",
        "method App\\Search\\FileIndexStrategy::buildDocument",
        "method App\\Mail\\AcceptedMail::create",
        "method App\\Mail\\DeclinedMail::create",
    ];

    const LIVEWIRE_TARGETS: [&str; 1] = ["method App\\Livewire\\Inbox::reload"];

    const CONTAINER_TARGETS: [&str; 3] = [
        "method App\\Services\\BillingService::invoice",
        "method App\\Services\\AcmeTenant::identify",
        "method App\\Services\\OtherTenant::identify",
    ];

    const ELOQUENT_TARGETS: [&str; 5] = [
        "method Carbon\\Carbon::format",
        "method Carbon\\CarbonImmutable::format",
        "method App\\Models\\AuthorBuilder::active",
        "method App\\Models\\RankedMany::ranked",
        "method App\\Models\\RawQuery::raw",
    ];

    const RELATION: &str = "<?php\n\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Eloquent\\Relations\\HasMany;\n\nfinal class RankedMany extends HasMany\n{\n    public function ranked(): static\n    {\n        return $this;\n    }\n}\n";

    const QUERY: &str = "<?php\n\nnamespace App\\Models;\n\nuse Illuminate\\Database\\Query\\Builder;\n\nfinal class RawQuery extends Builder\n{\n    public function raw(): static\n    {\n        return $this;\n    }\n}\n";

    const USES: &str = "<?php\n\nnamespace App\\Uses;\n\nuse App\\Models\\RankedMany;\nuse App\\Models\\RawQuery;\n\nfinal class Custom\n{\n    public function run(RankedMany $relation, RawQuery $query): void\n    {\n        $relation->ranked()->ranked();\n        $query->raw()->raw();\n    }\n}\n";

    fn copy(from: &Path, to: &Path) {
        fs::create_dir_all(to).unwrap();
        for entry in fs::read_dir(from).unwrap() {
            let entry = entry.unwrap();
            let target = to.join(entry.file_name());
            if entry.file_type().unwrap().is_dir() {
                copy(&entry.path(), &target);
            } else {
                fs::copy(entry.path(), target).unwrap();
            }
        }
    }

    struct Served {
        root: PathBuf,
        project: Project,
        index: Index,
        targets: &'static [&'static str],
    }

    impl Served {
        fn start(fixture: &str, name: &str, targets: &'static [&'static str]) -> Self {
            return Self::start_with(fixture, name, targets, &[]);
        }

        fn start_with(
            fixture: &str,
            name: &str,
            targets: &'static [&'static str],
            added: &[(&str, &str)],
        ) -> Self {
            let fixture = Path::new(env!("CARGO_MANIFEST_DIR"))
                .join("tests/fixtures")
                .join(fixture);
            let root = Path::new(env!("CARGO_TARGET_TMPDIR")).join(format!("live-derived-{name}"));
            if root.exists() {
                fs::remove_dir_all(&root).unwrap();
            }
            copy(&fixture, &root);
            for (relative, source) in added {
                fs::write(root.join(relative), source).unwrap();
            }
            let project = Project::open(&root).unwrap();
            let index = Index::build(&project).unwrap();
            let served = Self {
                root,
                project,
                index,
                targets,
            };
            served.answers();
            return served;
        }

        fn answers_of(&self, index: &Index) -> Vec<String> {
            let request = Request {
                targets: self
                    .targets
                    .iter()
                    .map(|target| return target.parse().unwrap())
                    .collect(),
                within: Vec::new(),
            };
            return index
                .uses(&request)
                .uses
                .into_iter()
                .map(|found| {
                    return format!(
                        "{}:{} {} {:?}",
                        found.path, found.line, found.target, found.resolution
                    );
                })
                .collect();
        }

        fn answers(&self) -> Vec<String> {
            return self.answers_of(&self.index);
        }

        fn fresh(&self) -> Vec<String> {
            return self.answers_of(&Index::build(&Project::open(&self.root).unwrap()).unwrap());
        }

        fn edit(&mut self, relative: &str, from: &str, to: &str) -> Refresh {
            let path = self.root.join(relative);
            let source = fs::read_to_string(&path).unwrap();
            assert!(source.contains(from), "{relative} contains {from}");
            fs::write(&path, source.replacen(from, to, 1)).unwrap();
            return self
                .index
                .refresh(&self.project, &[path.as_path()])
                .unwrap();
        }

        fn edited(&mut self, relative: &str, from: &str, to: &str) -> Vec<String> {
            assert_eq!(
                self.edit(relative, from, to),
                Refresh::Updated(vec![relative.to_owned()]),
                "a body edit to {relative} refreshes the index in place"
            );
            let served = self.answers();
            assert_eq!(
                served,
                self.fresh(),
                "after editing {relative} the served index answers like a fresh build"
            );
            return served;
        }
    }

    fn used(path: &str, line: u32, target: &str, resolution: &str) -> String {
        return format!("{path}:{line} method App\\{target} {resolution}");
    }

    #[test]
    fn a_property_type_inferred_from_writes_survives_an_edit_to_its_class_and_follows_a_subclass_write()
     {
        let mut served = Served::start("live_derived", "properties", &TARGETS);
        let before = served.answers();
        assert!(
            before.contains(&used(
                "app/Reports/Printer.php",
                16,
                "Reports\\Report::render",
                "Typed"
            )),
            "the constructor's write types the untyped property: {before:?}"
        );
        assert_eq!(
            served.edited(
                "app/Reports/Printer.php",
                "        return $this->report->render();",
                "        $printed = true;\n        return $this->report->render();",
            ),
            before
                .iter()
                .map(|found| return found.replace("Printer.php:16", "Printer.php:17"))
                .collect::<Vec<_>>(),
            "the edited class keeps the type inferred for its property"
        );
        let widened = served.edited(
            "app/Reports/ResettingPrinter.php",
            "    public function reset(): void\n    {\n",
            "    public function reset(): void\n    {\n        $this->report = new Summary();\n",
        );
        assert!(
            widened.contains(&used(
                "app/Reports/Printer.php",
                17,
                "Reports\\Summary::render",
                "Typed"
            )),
            "a subclass writing the protected property widens the parent's inferred type: {widened:?}"
        );
    }

    #[test]
    fn a_static_literal_survives_an_edit_to_its_class_and_is_dropped_by_a_write_elsewhere() {
        let mut served = Served::start("live_derived", "statics", &TARGETS);
        let before = served.answers();
        assert!(
            before.contains(&used(
                "app/Reports/Locator.php",
                11,
                "Reports\\Report::render",
                "Typed"
            )),
            "the static property only its default sets is typed as that literal: {before:?}"
        );
        assert_eq!(
            served.edited(
                "app/Reports/Locator.php",
                "        return app(static::$handler)->render();",
                "        $located = true;\n        return app(static::$handler)->render();",
            ),
            before
                .iter()
                .map(|found| return found.replace("Locator.php:11", "Locator.php:12"))
                .collect::<Vec<_>>(),
            "the edited class keeps its static literal"
        );
        let written = served.edited(
            "app/Reports/Configuration.php",
            "    public function configure(): void\n    {\n",
            "    public function configure(): void\n    {\n        Locator::$handler = 'App\\Reports\\Summary';\n",
        );
        assert!(
            !written.contains(&used(
                "app/Reports/Locator.php",
                12,
                "Reports\\Report::render",
                "Typed"
            )),
            "a write in another class makes the static property more than its literal: {written:?}"
        );
    }

    #[test]
    fn a_class_string_return_survives_an_edit_to_its_class_and_follows_an_overriding_body() {
        let mut served = Served::start("live_derived", "returns", &TARGETS);
        let before = served.answers();
        let accepted = used(
            "app/Receipts/SendReceipt.php",
            12,
            "Mail\\AcceptedMail::create",
            "Typed",
        );
        assert!(
            before.contains(&accepted),
            "the abstract method returns its only implementation's class: {before:?}"
        );
        assert_eq!(
            served.edited(
                "app/Receipts/SendReceipt.php",
                "        $mailClass = $this->mailClass();",
                "        $sent = true;\n        $mailClass = $this->mailClass();",
            ),
            before
                .iter()
                .map(|found| return found.replace("SendReceipt.php:12", "SendReceipt.php:13"))
                .collect::<Vec<_>>(),
            "the edited class keeps the return inferred for its method"
        );
        let declined = served.edited(
            "app/Receipts/SendAcceptedReceipt.php",
            "        return AcceptedMail::class;",
            "        return \\App\\Mail\\DeclinedMail::class;",
        );
        assert!(
            declined.contains(&used(
                "app/Receipts/SendReceipt.php",
                13,
                "Mail\\DeclinedMail::create",
                "Typed"
            )) && !declined
                .iter()
                .any(|found| return found.contains("AcceptedMail")),
            "the overriding body decides what the abstract method returns: {declined:?}"
        );
    }

    #[test]
    fn a_property_fed_by_an_injected_constructor_follows_a_trait_write_and_an_explicit_construction()
     {
        let mut served = Served::start("live_derived", "injection", &TARGETS);
        let before = served.answers();
        let injected = used(
            "app/Search/InjectedIndexer.php",
            18,
            "Search\\QdrantIndexStrategy::buildDocument",
            "Typed",
        );
        assert!(
            before.contains(&injected),
            "the container's binding narrows the property its constructor feeds: {before:?}"
        );
        let constructed = served.edited(
            "app/Search/Setup.php",
            "    public function prepare(): void\n    {\n",
            "    public function prepare(): void\n    {\n        new InjectedIndexer(new FileIndexStrategy());\n",
        );
        assert!(
            !constructed.contains(&injected),
            "an explicit construction keeps the container from deciding the parameter: {constructed:?}"
        );
        assert_eq!(
            served.edited(
                "app/Search/Setup.php",
                "        new InjectedIndexer(new FileIndexStrategy());\n",
                "",
            ),
            before,
            "without the construction the container decides again"
        );
        let reset = served.edited(
            "app/Search/ResetsStrategy.php",
            "    public function reset(): void\n    {\n",
            "    public function reset(): void\n    {\n        $this->strategy = new FileIndexStrategy();\n",
        );
        assert!(
            !reset.contains(&injected),
            "a used trait writing the property means the constructor no longer feeds it alone: {reset:?}"
        );
    }

    #[test]
    fn an_edited_get_listeners_body_remaps_the_component_like_a_fresh_build() {
        let mut served = Served::start("views", "livewire", &LIVEWIRE_TARGETS);
        let before = served.answers();
        let after = served.edited(
            "app/Livewire/Inbox.php",
            "return ['saved' => 'reload', 'archived' => 'reload'];",
            "return ['archived' => 'reload'];",
        );
        assert_ne!(
            after, before,
            "reload no longer hears the saved event: {after:?}"
        );
    }

    #[test]
    fn an_edit_changing_the_view_a_component_renders_asks_for_a_rebuild() {
        let mut served = Served::start("views", "renders", &LIVEWIRE_TARGETS);
        assert_eq!(
            served.edit(
                "app/Livewire/Counter.php",
                "return view('livewire.counter');",
                "return view('livewire.search');",
            ),
            Refresh::Rebuild(
                "app/Livewire/Counter.php changed what it renders or registers with the view factory, which the templates are compiled against"
                    .to_owned()
            ),
            "the component a template belongs to decides how it compiles"
        );
    }

    #[test]
    fn an_edited_facade_accessor_retargets_the_facade_in_place() {
        let mut served = Served::start("container", "facade", &CONTAINER_TARGETS);
        let before = served.answers();
        let after = served.edited(
            "app/Facades/Billing.php",
            "return 'billing';",
            "return \\App\\Services\\Ledger::class;",
        );
        assert_ne!(
            after, before,
            "Billing::invoice() no longer reaches BillingService"
        );
    }

    #[test]
    fn an_edited_contextual_attribute_resolves_the_new_class_in_place() {
        let mut served = Served::start("container", "attribute", &CONTAINER_TARGETS);
        let before = served.answers();
        let after = served.edited(
            "app/Attributes/CurrentTenant.php",
            "return $container->make('tenant');",
            "return $container->make(\\App\\Services\\OtherTenant::class);",
        );
        assert!(
            after.contains(&used(
                "app/Http/Tenancy.php",
                16,
                "Services\\OtherTenant::identify",
                "Typed"
            )) && after != before,
            "the attribute's resolve() decides the injected tenant: {after:?}"
        );
    }

    #[test]
    fn an_edited_model_casts_body_retypes_the_attribute_in_place() {
        let mut served = Served::start("eloquent", "casts", &ELOQUENT_TARGETS);
        let before = served.answers();
        let after = served.edited(
            "app/Models/Author.php",
            "return ['born_at' => 'datetime'];",
            "return ['born_at' => 'immutable_datetime'];",
        );
        assert_ne!(after, before, "born_at is now a CarbonImmutable: {after:?}");
    }

    #[test]
    fn edits_to_eloquent_and_query_builders_and_relations_refresh_in_place() {
        let mut served = Served::start_with(
            "eloquent",
            "builders",
            &ELOQUENT_TARGETS,
            &[
                ("app/Models/RankedMany.php", RELATION),
                ("app/Models/RawQuery.php", QUERY),
                ("app/Uses/Custom.php", USES),
            ],
        );
        let before = served.answers();
        served.edited(
            "app/Models/AuthorBuilder.php",
            "    public function active(): static\n    {\n",
            "    public function active(): static\n    {\n        $active = true;\n",
        );
        served.edited(
            "app/Models/RankedMany.php",
            "        return $this;",
            "        $ranked = true;\n        return $this;",
        );
        assert_eq!(
            served.edited(
                "app/Models/RawQuery.php",
                "        return $this;",
                "        $raw = true;\n        return $this;",
            ),
            before,
            "statements added inside the bodies change no answer"
        );
    }

    #[test]
    fn an_edit_to_a_constructor_the_container_narrows_refreshes_in_place() {
        let mut served = Served::start("live_derived", "narrowed", &TARGETS);
        let before = served.answers();
        let after = served.edited(
            "app/Search/InjectedIndexer.php",
            "        $this->strategy = $strategy;\n",
            "        $this->strategy = $strategy;\n        $this->strategy = new FileIndexStrategy();\n",
        );
        assert_ne!(
            after, before,
            "a second write means the constructor no longer feeds the property alone: {after:?}"
        );
    }

    #[test]
    fn an_edit_to_a_service_provider_asks_for_a_rebuild() {
        let mut served = Served::start("container", "provider", &CONTAINER_TARGETS);
        assert_eq!(
            served.edit(
                "app/Providers/ContainerServiceProvider.php",
                "fn (): AcmeTenant => new AcmeTenant()",
                "fn (): \\App\\Services\\OtherTenant => new \\App\\Services\\OtherTenant()",
            ),
            Refresh::Rebuild(
                "app/Providers/ContainerServiceProvider.php declares App\\Providers\\ContainerServiceProvider, a service provider, which decides the providers Laravel registers and the scripts and views it loads"
                    .to_owned()
            ),
            "a provider's body decides which providers, scripts and views the scan reaches"
        );
    }

    #[test]
    fn an_inferred_return_follows_an_edit_to_the_method_it_returns_from() {
        let mut served = Served::start("live_derived", "inferred-returns", &TARGETS);
        let before = served.answers();
        let report = used(
            "app/Assembly/Assembler.php",
            9,
            "Reports\\Report::render",
            "Typed",
        );
        assert!(
            before.contains(&report),
            "make() returns what part() returns: {before:?}"
        );
        let after = served.edited(
            "app/Assembly/Parts.php",
            "        return new Report();",
            "        return new \\App\\Reports\\Summary();",
        );
        assert!(
            after.contains(&used(
                "app/Assembly/Assembler.php",
                9,
                "Reports\\Summary::render",
                "Typed"
            )) && !after.contains(&report),
            "the edit in Parts retypes make() and the call in Assembler: {after:?}"
        );
    }
}
