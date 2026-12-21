#[cfg(test)]
mod outcomes {
    use std::collections::{BTreeMap, BTreeSet};
    use std::path::{Path, PathBuf};
    use std::sync::OnceLock;

    use opcov_php::{Always, Branch, Index, OutcomeError, Outcomes, Project, Sites, Test};

    const USERS: &str = "app/Users.php";
    const SUIT: &str = "app/Suit.php";
    const TOKENS: &str = "app/Tokens.php";
    const BRANCHES: &str = "app/Branches.php";
    const HOLDER: &str = "app/Holder.php";
    const CLAIMS: &str = "app/Claims.php";
    const TAGGED: &str = "app/Tagged.php";
    const LEAKS: &str = "app/Leaks.php";
    const REFILLS: &str = "app/Refills.php";
    const DEFERRED: &str = "app/Deferred.php";
    const STORED: &str = "app/Stored.php";
    const KINDS: &str = "app/Kinds.php";
    const PILE: &str = "app/Pile.php";
    const SHARED: &str = "app/Shared.php";
    const ALIASED: &str = "app/Aliased.php";
    const BOXED: &str = "app/Boxed.php";
    const REGISTRY: &str = "app/Registry.php";
    const UNSERIALIZED: &str = "app/Unserialized.php";

    fn root() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/outcomes");
    }

    fn index() -> &'static Index {
        static INDEX: OnceLock<Index> = OnceLock::new();
        return INDEX
            .get_or_init(|| return Index::build(&Project::open(&root()).unwrap()).unwrap());
    }

    fn source(path: &str) -> String {
        return std::fs::read_to_string(root().join(path)).unwrap();
    }

    fn declared(source: &str, function: &str) -> usize {
        return source.find(&format!("function {function}(")).unwrap();
    }

    fn match_offset(source: &str, function: &str) -> u32 {
        let start = declared(source, function);
        let found = source.get(start..).unwrap().find("match (").unwrap();
        return u32::try_from(start.saturating_add(found)).unwrap();
    }

    fn end_offset(source: &str, function: &str) -> u32 {
        let start = declared(source, function);
        let found = source.get(start..).unwrap().find("\n    }\n").unwrap();
        return u32::try_from(start.saturating_add(found).saturating_add("\n    }".len())).unwrap();
    }

    fn analysed(path: &str, sites: &Sites) -> (BTreeMap<u32, String>, BTreeMap<u32, String>) {
        let Outcomes::Analysed { matches, ends, .. } = index().outcomes(path, sites).unwrap()
        else {
            panic!("{path} is indexed");
        };
        let typed = |found: Vec<opcov_php::Impossible>| {
            return found
                .into_iter()
                .map(|impossible| return (impossible.offset, impossible.r#type))
                .collect();
        };
        return (typed(matches), typed(ends));
    }

    fn exhaustive(path: &str, functions: &[&str]) -> BTreeMap<String, Option<String>> {
        let source = source(path);
        let sites = Sites {
            matches: functions
                .iter()
                .map(|function| return match_offset(&source, function))
                .collect(),
            ..Sites::default()
        };
        let (matches, _) = analysed(path, &sites);
        return functions
            .iter()
            .map(|function| {
                return (
                    (*function).to_owned(),
                    matches.get(&match_offset(&source, function)).cloned(),
                );
            })
            .collect();
    }

    fn never_ending(functions: &[&str]) -> BTreeMap<String, Option<String>> {
        let source = source(TOKENS);
        let sites = Sites {
            ends: functions
                .iter()
                .map(|function| return end_offset(&source, function))
                .collect(),
            ..Sites::default()
        };
        let (_, ends) = analysed(TOKENS, &sites);
        return functions
            .iter()
            .map(|function| {
                return (
                    (*function).to_owned(),
                    ends.get(&end_offset(&source, function)).cloned(),
                );
            })
            .collect();
    }

    fn branch(source: &str, function: &str, context: &str, operator: &str, test: Test) -> Branch {
        let start = declared(source, function);
        let within = start.saturating_add(source.get(start..).unwrap().find(context).unwrap());
        let at = within.saturating_add(context.find(operator).unwrap());
        let start = u32::try_from(at).unwrap();
        return Branch {
            start,
            end: start.saturating_add(u32::try_from(operator.len()).unwrap()),
            test,
        };
    }

    type Asked<'a> = (&'a str, &'a str, &'a str, Test);

    fn decided(path: &str, asked: &[Asked<'_>]) -> Vec<(String, Option<(Always, String)>)> {
        let source = source(path);
        let branches: Vec<Branch> = asked
            .iter()
            .map(|&(function, context, operator, test)| {
                return branch(&source, function, context, operator, test);
            })
            .collect();
        let sites = Sites {
            branches: branches.iter().copied().collect(),
            ..Sites::default()
        };
        let Outcomes::Analysed {
            branches: found, ..
        } = index().outcomes(path, &sites).unwrap()
        else {
            panic!("{path} is indexed");
        };
        let found: BTreeMap<Branch, (Always, String)> = found
            .into_iter()
            .map(|decided| return (decided.branch, (decided.always, decided.r#type)))
            .collect();
        return asked
            .iter()
            .zip(branches)
            .map(|(&(function, _, operator, _), branch)| {
                return (
                    format!("{function}: {operator}"),
                    found.get(&branch).cloned(),
                );
            })
            .collect();
    }

    fn facts(decided: Vec<(String, Option<(Always, String)>)>) -> Vec<(String, Option<Always>)> {
        return decided
            .into_iter()
            .map(|(name, found)| return (name, found.map(|(always, _)| return always)))
            .collect();
    }

    fn named(pairs: &[(&str, Option<Always>)]) -> Vec<(String, Option<Always>)> {
        return pairs
            .iter()
            .map(|&(name, always)| return (name.to_owned(), always))
            .collect();
    }

    fn expected(pairs: &[(&str, Option<&str>)]) -> BTreeMap<String, Option<String>> {
        return pairs
            .iter()
            .map(|(function, r#type)| {
                return ((*function).to_owned(), r#type.map(str::to_owned));
            })
            .collect();
    }

    #[test]
    fn a_match_covering_every_value_of_a_nullable_bool_or_enum_cannot_reach_no_arm() {
        assert_eq!(
            exhaustive(USERS, &["isSsoUser", "ofCleanType", "missingNull"]),
            expected(&[
                ("isSsoUser", Some("bool|null")),
                ("ofCleanType", Some("enum(App\\CleanType)|null")),
                ("missingNull", None),
            ]),
            "null, true and false, and null plus every case, are every value of the parameter's type"
        );
    }

    #[test]
    fn a_match_covering_every_value_of_a_method_s_nullable_enum_return_cannot_reach_no_arm() {
        assert_eq!(
            exhaustive("app/Provenance.php", &["label"]),
            expected(&[("label", Some("enum(App\\CleanType)|null"))]),
            "the declared ?CleanType return of status() is enforced, so null plus every case covers it"
        );
    }

    #[test]
    fn the_subject_type_is_the_narrowed_type_at_the_match() {
        assert_eq!(
            exhaustive(USERS, &["narrowed", "declaredOnly", "literals", "open"]),
            expected(&[
                (
                    "narrowed",
                    Some("enum(App\\CleanType::ADMIN)|enum(App\\CleanType::NORMAL)")
                ),
                ("declaredOnly", None),
                ("literals", Some("int(1)|int(2)")),
                ("open", None),
            ]),
            "the guard above the match removes null and one case, and int literals are finite"
        );
    }

    #[test]
    fn a_from_call_is_the_enum_and_a_try_from_call_may_be_null() {
        assert_eq!(
            exhaustive(USERS, &["fromString", "tryFromString"]),
            expected(&[
                ("fromString", Some("enum(App\\CleanType)")),
                ("tryFromString", None),
            ]),
            "from() returns the enum or throws, tryFrom() may return null"
        );
    }

    #[test]
    fn a_match_on_this_inside_an_enum_covers_its_cases_through_self_and_its_name() {
        assert_eq!(
            exhaustive(SUIT, &["label"]),
            expected(&[("label", Some("enum(App\\Suit)"))]),
            "`$this` in an enum is one of its cases"
        );
    }

    #[test]
    fn a_body_ending_in_a_call_typed_never_cannot_reach_its_closing_brace() {
        assert_eq!(
            never_ending(&["ensureTokensLeft", "staticEnding", "returning"]),
            expected(&[
                ("ensureTokensLeft", Some("never")),
                ("staticEnding", Some("never")),
                ("returning", None),
            ]),
            "a method or static call declared `never` ends the body like `throw`"
        );
    }

    #[test]
    fn a_condition_whose_narrowed_type_is_always_truthy_or_falsy_decides_its_branch() {
        assert_eq!(
            facts(decided(
                BRANCHES,
                &[
                    (
                        "instance",
                        "if ($type instanceof CleanType)",
                        "$type instanceof CleanType",
                        Test::If
                    ),
                    ("missing", "if ($flag)", "$flag", Test::If),
                    (
                        "missing",
                        "elseif ($type === null)",
                        "$type === null",
                        Test::If
                    ),
                    ("open", "if ($flag)", "$flag", Test::If),
                ]
            )),
            named(&[
                ("instance: $type instanceof CleanType", Some(Always::Truthy)),
                ("missing: $flag", None),
                ("missing: $type === null", Some(Always::Falsy)),
                ("open: $flag", None),
            ]),
            "a typed parameter is always its class and never null; a bool can be either"
        );
    }

    #[test]
    fn a_short_circuit_is_decided_by_its_left_side_and_each_operator_is_asked_apart() {
        let condition = "$type instanceof CleanType && $flag && $other";
        assert_eq!(
            facts(decided(
                BRANCHES,
                &[
                    ("chained", condition, condition, Test::If),
                    ("chained", condition, condition, Test::And),
                    (
                        "chained",
                        condition,
                        "$type instanceof CleanType && $flag",
                        Test::And
                    ),
                    (
                        "chained",
                        "return $type === null || $flag",
                        "$type === null || $flag",
                        Test::Or
                    ),
                ]
            )),
            named(&[
                (
                    "chained: $type instanceof CleanType && $flag && $other",
                    None
                ),
                (
                    "chained: $type instanceof CleanType && $flag && $other",
                    None
                ),
                (
                    "chained: $type instanceof CleanType && $flag",
                    Some(Always::Truthy)
                ),
                ("chained: $type === null || $flag", Some(Always::Falsy)),
            ]),
            "the `if`, the outer `&&` and the inner `&&` start at the same byte and are still told apart"
        );
    }

    #[test]
    fn a_ternary_is_decided_by_its_condition() {
        assert_eq!(
            facts(decided(
                BRANCHES,
                &[
                    (
                        "ternary",
                        "$picked = $maybe ?: CleanType::ADMIN",
                        "$maybe ?: CleanType::ADMIN",
                        Test::ShortTernary
                    ),
                    (
                        "ternary",
                        "$kept = $type ?: CleanType::ADMIN",
                        "$type ?: CleanType::ADMIN",
                        Test::ShortTernary
                    ),
                    (
                        "ternary",
                        "return $type instanceof CleanType ? $picked->value : $kept->value",
                        "$type instanceof CleanType ? $picked->value : $kept->value",
                        Test::Ternary,
                    ),
                ]
            )),
            named(&[
                ("ternary: $maybe ?: CleanType::ADMIN", None),
                ("ternary: $type ?: CleanType::ADMIN", Some(Always::Truthy)),
                (
                    "ternary: $type instanceof CleanType ? $picked->value : $kept->value",
                    Some(Always::Truthy)
                ),
            ]),
            "an enum case is always truthy, a nullable one is not"
        );
    }

    #[test]
    fn a_coalesce_or_null_safe_access_on_a_value_that_is_never_null_or_undefined_never_falls_back()
    {
        assert_eq!(
            decided(
                BRANCHES,
                &[
                    (
                        "coalesced",
                        "$first = $type ?? CleanType::ADMIN",
                        "$type ?? CleanType::ADMIN",
                        Test::Coalesce
                    ),
                    (
                        "coalesced",
                        "$second = $maybe ?? $first",
                        "$maybe ?? $first",
                        Test::Coalesce
                    ),
                    (
                        "coalesced",
                        "return $map['key'] ?? $second",
                        "$map['key'] ?? $second",
                        Test::Coalesce
                    ),
                    (
                        "offsets",
                        "return $map['key'] ?? 0",
                        "$map['key'] ?? 0",
                        Test::Coalesce
                    ),
                    (
                        "counted",
                        "return $count ??= 1",
                        "$count ??= 1",
                        Test::Coalesce
                    ),
                    ("nullsafe", "$type?->value", "$type?->value", Test::Nullsafe),
                    (
                        "nullsafe",
                        "$maybe?->value",
                        "$maybe?->value",
                        Test::Nullsafe
                    ),
                ]
            ),
            vec![
                (
                    "coalesced: $type ?? CleanType::ADMIN".to_owned(),
                    Some((Always::NonNull, "enum(App\\CleanType)".to_owned())),
                ),
                ("coalesced: $maybe ?? $first".to_owned(), None),
                ("coalesced: $map['key'] ?? $second".to_owned(), None),
                ("offsets: $map['key'] ?? 0".to_owned(), None),
                ("counted: $count ??= 1".to_owned(), None),
                (
                    "nullsafe: $type?->value".to_owned(),
                    Some((Always::NonNull, "enum(App\\CleanType)".to_owned())),
                ),
                ("nullsafe: $maybe?->value".to_owned(), None),
            ],
            "a nullable value, an array offset that may be missing and a static local may all fall back"
        );
    }

    #[test]
    fn a_lookup_of_a_key_that_may_be_missing_decides_no_outcome() {
        assert_eq!(
            facts(decided(
                BRANCHES,
                &[
                    ("lookedUp", "if ($map[$key])", "$map[$key]", Test::If),
                    (
                        "coalescedLookup",
                        "return $map[$key] ?? CleanType::ADMIN",
                        "$map[$key] ?? CleanType::ADMIN",
                        Test::Coalesce
                    ),
                    (
                        "copiedLookup",
                        "return $found ?? CleanType::ADMIN",
                        "$found ?? CleanType::ADMIN",
                        Test::Coalesce
                    ),
                    (
                        "optionalCoalesce",
                        "return $shape['key'] ?? CleanType::ADMIN",
                        "$shape['key'] ?? CleanType::ADMIN",
                        Test::Coalesce
                    ),
                ]
            )),
            named(&[
                ("lookedUp: $map[$key]", None),
                ("coalescedLookup: $map[$key] ?? CleanType::ADMIN", None),
                ("copiedLookup: $found ?? CleanType::ADMIN", None),
                ("optionalCoalesce: $shape['key'] ?? CleanType::ADMIN", None),
            ]),
            "a missing key reads null, also through a variable assigned from the lookup, whatever value type the map declares"
        );
        assert_eq!(
            exhaustive(BRANCHES, &["matchedLookup"]),
            expected(&[("matchedLookup", None)]),
            "a missing key matches no arm"
        );
    }

    #[test]
    fn a_lookup_of_a_required_shape_key_is_decided_by_its_type() {
        assert_eq!(
            facts(decided(
                BRANCHES,
                &[
                    ("shapedIf", "if ($shape['key'])", "$shape['key']", Test::If),
                    (
                        "shapedCoalesce",
                        "return $shape['key'] ?? CleanType::ADMIN",
                        "$shape['key'] ?? CleanType::ADMIN",
                        Test::Coalesce
                    ),
                ]
            )),
            named(&[
                ("shapedIf: $shape['key']", Some(Always::Truthy)),
                (
                    "shapedCoalesce: $shape['key'] ?? CleanType::ADMIN",
                    Some(Always::NonNull)
                ),
            ]),
            "a required shape key of an array the function builds is always present"
        );
        assert_eq!(
            facts(decided(
                BRANCHES,
                &[(
                    "documentedShape",
                    "return $shape['key'] ?? CleanType::ADMIN",
                    "$shape['key'] ?? CleanType::ADMIN",
                    Test::Coalesce
                )]
            )),
            named(&[("documentedShape: $shape['key'] ?? CleanType::ADMIN", None)]),
            "only a docblock says the parameter's key holds a CleanType, and a caller may pass a lookup that missed"
        );
    }

    fn nullsafe<'a>(function: &'a str, operand: &'a str) -> Asked<'a> {
        return (function, operand, operand, Test::Nullsafe);
    }

    #[test]
    fn a_value_typed_only_by_a_docblock_or_overwritten_behind_the_analyzer_s_back_decides_no_outcome()
     {
        assert_eq!(
            facts(decided(
                LEAKS,
                &[
                    nullsafe("documentedProperty", "$this->kind?->value"),
                    nullsafe("nativeProperty", "$this->native?->value"),
                    nullsafe("documentedParameter", "$type?->value"),
                    nullsafe("nullableParameter", "$type?->value"),
                    nullsafe("nativeParameter", "$type?->value"),
                    nullsafe("extracted", "$type?->value"),
                    nullsafe("renamed", "$type?->value"),
                    nullsafe("returnedLookup", "$this->find($map, $key)?->value"),
                ]
            )),
            named(&[
                ("documentedProperty: $this->kind?->value", None),
                (
                    "nativeProperty: $this->native?->value",
                    Some(Always::NonNull)
                ),
                ("documentedParameter: $type?->value", None),
                ("nullableParameter: $type?->value", None),
                ("nativeParameter: $type?->value", Some(Always::NonNull)),
                ("extracted: $type?->value", None),
                ("renamed: $type?->value", None),
                ("returnedLookup: $this->find($map, $key)?->value", None),
            ]),
            "remember() writes a lookup that may miss into both properties: PHP rejects the null only for the \
             native type, and the same holds for parameters and returns; extract() and a variable variable may \
             overwrite any variable"
        );
    }

    #[test]
    fn an_element_built_from_lookups_may_be_null_though_the_list_holding_it_is_not() {
        assert_eq!(
            facts(decided(
                LEAKS,
                &[(
                    "mappedLookups",
                    "return $element ?? CleanType::ADMIN",
                    "$element ?? CleanType::ADMIN",
                    Test::Coalesce
                )]
            )),
            named(&[("mappedLookups: $element ?? CleanType::ADMIN", None)]),
            "array_map of a lookup that may miss yields null elements whatever the map's value type"
        );
    }

    #[test]
    fn a_variable_passed_to_a_by_reference_parameter_may_hold_whatever_the_callee_wrote() {
        assert_eq!(
            facts(decided(
                LEAKS,
                &[
                    nullsafe("writtenThroughReference", "$kind?->value"),
                    nullsafe("rewrittenThroughReference", "$kind?->value"),
                    nullsafe("passedByValue", "$kind?->value"),
                    nullsafe("calledBack", "$kind?->value"),
                ]
            )),
            named(&[
                ("writtenThroughReference: $kind?->value", None),
                (
                    "rewrittenThroughReference: $kind?->value",
                    Some(Always::NonNull)
                ),
                ("passedByValue: $kind?->value", Some(Always::NonNull)),
                ("calledBack: $kind?->value", None),
            ]),
            "PHP checks a by-reference parameter's type only on entry, so fill() hands back a lookup that missed while \
             reset() is seen to write a case; a by-value argument stays as it was, and a callable may take its argument by reference"
        );
    }

    #[test]
    fn a_callback_a_constructor_or_a_setter_stores_may_later_receive_a_lookup_that_missed() {
        assert_eq!(
            facts(decided(
                DEFERRED,
                &[
                    nullsafe("constructed", "$type?->value"),
                    nullsafe("registered", "$type?->value"),
                ]
            )),
            named(&[
                ("constructed: $type?->value", None),
                ("registered: $type?->value", None),
            ]),
            "apply() calls the stored callback with $map[$key], which is null when the key is missing, \
             although the docblock types the callback's parameter CleanType; using() is a call, but it \
             stores the callback instead of calling it with its own arguments"
        );
    }

    #[test]
    fn a_callback_a_native_function_invokes_with_its_own_arguments_keeps_their_type() {
        assert_eq!(
            facts(decided(
                DEFERRED,
                &[
                    nullsafe("mapped", "$type?->value"),
                    nullsafe("sorted", "$left?->value"),
                    nullsafe("forwarded", "$type?->value"),
                ]
            )),
            named(&[
                ("mapped: $type?->value", Some(Always::NonNull)),
                ("sorted: $left?->value", Some(Always::NonNull)),
                ("forwarded: $type?->value", None),
            ]),
            "array_map and usort call the callback with elements of the array they are given, before they return; \
             call_user_func passes its further arguments to the callable it calls, which may store them"
        );
    }

    #[test]
    fn a_method_call_stores_its_arguments_in_its_receiver_unless_it_is_mutation_free() {
        assert_eq!(
            facts(decided(
                STORED,
                &[
                    nullsafe("pushed", "$type?->value"),
                    nullsafe("put", "$type?->value"),
                    nullsafe("offsetSet", "$type?->value"),
                    nullsafe("appended", "$type?->value"),
                    nullsafe("added", "$type?->value"),
                    nullsafe("pushedCase", "$type?->value"),
                    nullsafe("held", "$type?->value"),
                    nullsafe("transformed", "$type?->value"),
                    nullsafe("transformedShelf", "$type?->value"),
                    nullsafe("pushedHolder", "$holder?->promoted()"),
                ]
            )),
            named(&[
                ("pushed: $type?->value", None),
                ("put: $type?->value", None),
                ("offsetSet: $type?->value", None),
                ("appended: $type?->value", None),
                ("added: $type?->value", None),
                ("pushedCase: $type?->value", Some(Always::NonNull)),
                ("held: $type?->value", Some(Always::NonNull)),
                ("transformed: $type?->value", None),
                ("transformedShelf: $type?->value", None),
                ("pushedHolder: $holder?->promoted()", Some(Always::NonNull)),
            ]),
            "push(), put(), offsetSet(), [] and add() store a lookup that may miss among the elements each() and \
             foreach hand out, and transform() stores what its callback returns; a case or an object stored there \
             is never null, and a method declared mutation-free keeps its argument out of its receiver"
        );
    }

    #[test]
    fn a_call_on_this_or_parent_stores_its_arguments_in_this() {
        assert_eq!(
            facts(decided(
                KINDS,
                &[
                    nullsafe("pushed", "$type?->value"),
                    nullsafe("pushedToParent", "$type?->value"),
                ]
            )),
            named(&[
                ("pushed: $type?->value", None),
                ("pushedToParent: $type?->value", None),
            ]),
            "$this->push() and parent::push() store a lookup that may miss among the elements each() hands out"
        );
    }

    #[test]
    fn the_elements_a_class_declares_by_docblock_may_be_null_wherever_its_object_comes_from() {
        assert_eq!(
            facts(decided(
                PILE,
                &[
                    nullsafe("walked", "$type?->value"),
                    nullsafe("iterated", "$type?->value"),
                    nullsafe("itemized", "$type?->value"),
                ]
            ))
            .into_iter()
            .chain(facts(decided(
                SHARED,
                &[nullsafe("nativeParameter", "$type?->value")]
            )))
            .collect::<Vec<_>>(),
            named(&[
                ("walked: $type?->value", None),
                ("iterated: $type?->value", None),
                ("itemized: $type?->value", None),
                ("nativeParameter: $type?->value", None),
            ]),
            "only @extends Collection<int, CleanType> types Pile's elements, and Shared::pushedThenWalked() pushes \
             a lookup that may miss into the Pile whose walked() reads them"
        );
    }

    #[test]
    fn a_collection_that_escapes_to_project_code_may_hold_what_it_stored_there() {
        assert_eq!(
            facts(decided(
                SHARED,
                &[
                    nullsafe("filledByCallee", "$type?->value"),
                    nullsafe("filledByConstructor", "$type?->value"),
                    nullsafe("stashed", "$type?->value"),
                    nullsafe("chained", "$type?->value"),
                    nullsafe("returnedWithReader", "$type?->value"),
                    nullsafe("yielded", "$type?->value"),
                    nullsafe("compacted", "$type?->value"),
                    nullsafe("kept", "$type?->value"),
                    nullsafe("returnedAfterReading", "$type?->value"),
                ]
            )),
            named(&[
                ("filledByCallee: $type?->value", None),
                ("filledByConstructor: $type?->value", None),
                ("stashed: $type?->value", None),
                ("chained: $type?->value", None),
                ("returnedWithReader: $type?->value", None),
                ("yielded: $type?->value", None),
                ("compacted: $type?->value", None),
                ("kept: $type?->value", Some(Always::NonNull)),
                ("returnedAfterReading: $type?->value", Some(Always::NonNull)),
            ]),
            "fill(), Filler, stash() and fillAll() push a lookup that may miss into the collection they were \
             handed, push() returns its receiver, and a caller may push into a returned or yielded collection \
             before a closure or the generator reads it; a collection only vendor code sees, or that is returned \
             after every read, keeps its elements"
        );
    }

    #[test]
    fn a_collection_reached_through_another_variable_shares_its_elements() {
        assert_eq!(
            facts(decided(
                ALIASED,
                &[
                    nullsafe("aliased", "$type?->value"),
                    nullsafe("listed", "$type?->value"),
                    nullsafe("returnedByPush", "$type?->value"),
                    nullsafe("iteratedAlias", "$type?->value"),
                    nullsafe("handedToCallback", "$type?->value"),
                ]
            )),
            named(&[
                ("aliased: $type?->value", None),
                ("listed: $type?->value", None),
                ("returnedByPush: $type?->value", None),
                ("iteratedAlias: $type?->value", None),
                ("handedToCallback: $type?->value", None),
            ]),
            "an assignment copies the handle of an object, not the object, so a lookup pushed through the copy \
             reaches the elements read through the original"
        );
    }

    #[test]
    fn a_generic_container_that_is_not_traversable_holds_what_any_holder_stored() {
        assert_eq!(
            facts(decided(
                BOXED,
                &[
                    nullsafe("registered", "$registry->find($id)?->value"),
                    nullsafe("filledByCallee", "$box->get()?->value"),
                    nullsafe("set", "$box->get()?->value"),
                    nullsafe("aliased", "$box->get()?->value"),
                    nullsafe("kept", "$box->get()?->value"),
                ]
            ))
            .into_iter()
            .chain(facts(decided(
                REGISTRY,
                &[nullsafe("found", "$this->find($id)?->value")]
            )))
            .collect::<Vec<_>>(),
            named(&[
                ("registered: $registry->find($id)?->value", None),
                ("filledByCallee: $box->get()?->value", None),
                ("set: $box->get()?->value", None),
                ("aliased: $box->get()?->value", None),
                ("kept: $box->get()?->value", Some(Always::NonNull)),
                ("found: $this->find($id)?->value", None),
            ]),
            "only @extends Repo<CleanType> types what Registry::find() returns, and a Box a function makes keeps \
             its value only until it reaches fill() or a lookup that may miss is set through any of its holders"
        );
    }

    #[test]
    fn an_unserialized_value_proves_nothing_whatever_its_docblock_says() {
        assert_eq!(
            facts(decided(
                UNSERIALIZED,
                &[
                    nullsafe("restored", "$type?->value"),
                    nullsafe("restoredEach", "$type?->value"),
                ]
            )),
            named(&[
                ("restored: $type?->value", None),
                ("restoredEach: $type?->value", None),
            ]),
            "unserialize() returns whatever the data encodes, null included, and the @var tag is not checked"
        );
    }

    #[test]
    fn a_by_reference_write_of_a_method_a_subclass_may_override_is_unproven() {
        assert_eq!(
            facts(decided(
                REFILLS,
                &[nullsafe("overridable", "$kind?->value")]
            )),
            named(&[("overridable: $kind?->value", None)]),
            "Emptied::assign() overrides the case Refills::assign() writes with null"
        );
    }

    fn coalesced<'a>(function: &'a str, operand: &'a str) -> Asked<'a> {
        return (function, operand, operand, Test::Coalesce);
    }

    #[test]
    fn a_vendor_call_fed_a_lookup_returns_what_only_its_native_return_type_rules_out() {
        assert_eq!(
            facts(decided(
                LEAKS,
                &[
                    coalesced(
                        "reducedLookups",
                        "(new Bag(['a', 'b']))->map(fn ($key) => $labels[$key])->reduce(fn ($carry, $label) => $label, '') ?? 'none'"
                    ),
                    coalesced(
                        "reducedCallable",
                        "(new Bag(['a', 'b']))->map($this->labelOf(...))->reduce(fn ($carry, $label) => $label, '') ?? 'none'"
                    ),
                    coalesced(
                        "foldedLookups",
                        "(new Bag(['a', 'b']))->map(fn ($key) => $labels[$key])->fold(fn ($carry, $label) => $label, '') ?? 'none'"
                    ),
                    coalesced("vendorLabel", "(new Bag(['a', 'b']))->label($key) ?? 'none'"),
                ]
            ))
            .into_iter()
            .map(|(name, always)| return (name.split(':').next().unwrap().to_owned(), always))
            .collect::<Vec<_>>(),
            named(&[
                ("reducedLookups", None),
                ("reducedCallable", None),
                ("foldedLookups", Some(Always::NonNull)),
                ("vendorLabel", Some(Always::NonNull)),
            ]),
            "Bag::reduce() is typed string only by a docblock PHP does not enforce, so a callback returning a \
             lookup or a project callable typed by a docblock reaches its result; fold()'s native string \
             return is enforced, and a vendor call fed nothing tainted is trusted"
        );
    }

    #[test]
    fn anonymous_class_parameters_and_property_hooks_follow_the_native_type_rule() {
        assert_eq!(
            facts(decided(
                LEAKS,
                &[
                    nullsafe("anonymousNative", "$type?->value"),
                    nullsafe("anonymousDocumented", "$type?->value"),
                    nullsafe("anonymousStatic", "self::pick()?->value"),
                    (
                        "anonymous",
                        "nativeLabel = $value?->value",
                        "$value?->value",
                        Test::Nullsafe
                    ),
                    (
                        "anonymous",
                        "hintedLabel = $value?->value",
                        "$value?->value",
                        Test::Nullsafe
                    ),
                    (
                        "anonymous",
                        "documentedLabel = $value?->value",
                        "$value?->value",
                        Test::Nullsafe
                    ),
                    (
                        "anonymous",
                        "untypedLabel = $value?->value",
                        "$value?->value",
                        Test::Nullsafe
                    ),
                ]
            )),
            named(&[
                ("anonymousNative: $type?->value", Some(Always::NonNull)),
                ("anonymousDocumented: $type?->value", None),
                (
                    "anonymousStatic: self::pick()?->value",
                    Some(Always::NonNull)
                ),
                ("anonymous: $value?->value", Some(Always::NonNull)),
                ("anonymous: $value?->value", Some(Always::NonNull)),
                ("anonymous: $value?->value", None),
                ("anonymous: $value?->value", None),
            ]),
            "PHP enforces the native types of an anonymous class's parameters and of a set hook's value, \
             whether the hook declares the parameter or inherits the property's type, but not a docblock; \
             self:: in an anonymous class is that class, not the enclosing one"
        );
    }

    #[test]
    fn a_coalesce_on_a_typed_property_that_may_be_uninitialized_may_fall_back() {
        assert_eq!(
            facts(decided(
                HOLDER,
                &[
                    (
                        "late",
                        "return $this->late ?? CleanType::NORMAL",
                        "$this->late ?? CleanType::NORMAL",
                        Test::Coalesce
                    ),
                    (
                        "preset",
                        "return $this->preset ?? CleanType::NORMAL",
                        "$this->preset ?? CleanType::NORMAL",
                        Test::Coalesce
                    ),
                    (
                        "promoted",
                        "return $this->promoted ?? CleanType::NORMAL",
                        "$this->promoted ?? CleanType::NORMAL",
                        Test::Coalesce
                    ),
                ]
            )),
            named(&[
                ("late: $this->late ?? CleanType::NORMAL", None),
                (
                    "preset: $this->preset ?? CleanType::NORMAL",
                    Some(Always::NonNull)
                ),
                ("promoted: $this->promoted ?? CleanType::NORMAL", None),
            ]),
            "`??` on an unassigned typed property falls back; a default initializes it, and the analyzer does not rule out the fallback on a promoted property"
        );
    }

    #[test]
    fn a_declared_method_types_its_calls_over_a_method_tag_of_the_same_name() {
        assert_eq!(
            exhaustive(CLAIMS, &["status"]),
            expected(&[("status", None)]),
            "PHP calls the declared run(), which returns a Suit, not the tag's CleanType"
        );
        assert_eq!(
            exhaustive(TAGGED, &["status"]),
            expected(&[("status", None)]),
            "without a declared run() only the tag types the magic call, and PHP does not check what __callStatic returns against it"
        );
    }

    #[test]
    fn a_span_with_no_branch_is_an_error() {
        let branch = Branch {
            start: 0,
            end: 1,
            test: Test::If,
        };
        let sites = Sites {
            branches: BTreeSet::from([branch]),
            ..Sites::default()
        };
        assert_eq!(
            index().outcomes(BRANCHES, &sites).unwrap_err(),
            OutcomeError::NoBranch {
                path: BRANCHES.to_owned(),
                branch,
            }
        );
    }

    #[test]
    fn an_offset_with_no_match_is_an_error() {
        let sites = Sites {
            matches: BTreeSet::from([0]),
            ..Sites::default()
        };
        assert_eq!(
            index().outcomes(USERS, &sites).unwrap_err(),
            OutcomeError::NoMatch {
                path: USERS.to_owned(),
                offset: 0,
            }
        );
    }

    #[test]
    fn an_unindexed_file_is_not_typed() {
        assert_eq!(
            index()
                .outcomes("app/Missing.php", &Sites::default())
                .unwrap(),
            Outcomes::NotIndexed
        );
    }
}
