#[cfg(test)]
mod plan {
    use std::fs;
    use std::path::Path;

    use opcov_core::cfg::{
        Analysis, BlockFlag, BlockFlags, BlockId, BlockInput, Function, FunctionFlags,
        FunctionInput, Line, LoopShape, LoopTest, Op, Opcode, Origin, PathPlan, Plan, StartKind,
        Step,
    };
    use opcov_core::kind::EdgeKind;
    use opcov_core::report::{NodeId, OutcomeId, PathGap, PathGraph};

    fn function(name: &str) -> Function {
        let path = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("tests/golden/cfg")
            .join(format!("{name}.json"));
        let text = fs::read_to_string(&path).unwrap();
        let golden: serde_json::Value = serde_json::from_str(&text).unwrap();
        let analysis: Analysis = serde_json::from_value(golden["expected"].clone()).unwrap();
        return analysis.function;
    }

    fn plan(name: &str) -> Plan {
        return Plan::of(&function(name));
    }

    fn path_plan(name: &str) -> PathPlan {
        let function = function(name);
        return PathPlan::of(&function, &Plan::of(&function)).unwrap();
    }

    fn paths_from(graph: &PathGraph, node: NodeId, prefix: &str, plan: &Plan) -> Vec<String> {
        let found = graph.node(node).unwrap();
        let mut paths = Vec::new();
        if found.ends {
            paths.push(prefix.trim_end().to_owned());
        }
        for (&outcome, &next) in &found.next {
            let kind = plan.outcome(outcome).unwrap().kind;
            paths.extend(paths_from(
                graph,
                next,
                &format!("{prefix}{outcome}{kind:?} "),
                plan,
            ));
        }
        return paths;
    }

    #[test]
    fn paths_take_each_loop_zero_one_or_more_times_and_start_at_the_function_or_a_handler() {
        let cases: [(&str, &[&[&str]]); 9] = [
            (
                "and_or",
                &[&[
                    "o0Evaluate o2Evaluate o4IfTrue o6Evaluate",
                    "o0Evaluate o2Evaluate o4IfTrue o7ShortCircuit",
                    "o0Evaluate o2Evaluate o5IfFalse o6Evaluate",
                    "o0Evaluate o2Evaluate o5IfFalse o7ShortCircuit",
                    "o0Evaluate o3ShortCircuit o4IfTrue o6Evaluate",
                    "o0Evaluate o3ShortCircuit o4IfTrue o7ShortCircuit",
                    "o0Evaluate o3ShortCircuit o5IfFalse o6Evaluate",
                    "o0Evaluate o3ShortCircuit o5IfFalse o7ShortCircuit",
                    "o1ShortCircuit o4IfTrue o6Evaluate",
                    "o1ShortCircuit o4IfTrue o7ShortCircuit",
                    "o1ShortCircuit o5IfFalse o6Evaluate",
                    "o1ShortCircuit o5IfFalse o7ShortCircuit",
                ]],
            ),
            (
                "foreach",
                &[&[
                    "o2LoopBack o2LoopBack o3LoopExit",
                    "o2LoopBack o3LoopExit",
                    "o3LoopExit",
                ]],
            ),
            (
                "while",
                &[&[
                    "o0LoopBack o0LoopBack o1LoopExit",
                    "o0LoopBack o1LoopExit",
                    "o1LoopExit",
                ]],
            ),
            ("do_while", &[&["o0LoopBack o1LoopExit", "o1LoopExit"]]),
            (
                "switch_fallthrough",
                &[&["o0SwitchCase(0)", "o1SwitchCase(1)", "o2SwitchDefault"]],
            ),
            (
                "try_catch_finally",
                &[
                    &["o2Finally"],
                    &["o0Catch o2Finally", "o1Catch o2Finally"],
                    &["o3FinallyException"],
                ],
            ),
            (
                "return_in_finally",
                &[
                    &[
                        "o0IfTrue o2Finally o5IfTrue",
                        "o0IfTrue o2Finally o6IfFalse",
                        "o1IfFalse o3Finally o5IfTrue",
                        "o1IfFalse o3Finally o6IfFalse",
                    ],
                    &[
                        "o4FinallyException o5IfTrue",
                        "o4FinallyException o6IfFalse",
                    ],
                ],
            ),
            (
                "foreach_try_catch_finally",
                &[
                    &[
                        "o2LoopBack o5Finally o2LoopBack o3LoopExit",
                        "o2LoopBack o5Finally o3LoopExit",
                        "o3LoopExit",
                    ],
                    &[
                        "o4Catch o5Finally o2LoopBack o5Finally o2LoopBack o3LoopExit",
                        "o4Catch o5Finally o2LoopBack o5Finally o3LoopExit",
                        "o4Catch o5Finally o3LoopExit",
                    ],
                    &["o6FinallyException"],
                ],
            ),
            (
                "generator",
                &[&[
                    "o2LoopBack o4IfTrue o2LoopBack o3LoopExit",
                    "o2LoopBack o4IfTrue o3LoopExit",
                    "o2LoopBack o5IfFalse o2LoopBack o3LoopExit",
                    "o2LoopBack o5IfFalse o3LoopExit",
                    "o3LoopExit",
                ]],
            ),
        ];
        for (name, expected) in cases {
            let plan = plan(name);
            let paths = path_plan(name);
            let found: Vec<Vec<String>> = paths
                .graph()
                .entries()
                .iter()
                .map(|&entry| return paths_from(paths.graph(), entry, "", &plan))
                .collect();
            assert_eq!(found, expected, "{name}");
        }
    }

    #[test]
    fn paths_start_at_the_entry_and_each_handler_and_end_where_the_function_is_left() {
        type Starts<'a> = &'a [(u32, StartKind)];
        let entry = StartKind::Function { heads_loop: false };
        let finally = |raised| {
            return StartKind::Finally {
                raised: OutcomeId::new(raised),
            };
        };
        let cases: [(&str, Starts<'_>, &[u32]); 4] = [
            ("foreach", &[(1, entry)], &[8]),
            (
                "try_catch_finally",
                &[(1, entry), (4, StartKind::Catch), (11, finally(3))],
                &[12, 13],
            ),
            (
                "return_in_finally",
                &[(1, entry), (6, finally(4))],
                &[3, 9, 10, 11],
            ),
            ("generator", &[(2, entry)], &[8]),
        ];
        for (name, starts, exits) in cases {
            let paths = path_plan(name);
            let found: Vec<_> = paths
                .starts()
                .iter()
                .map(|start| return (start.op.get(), start.kind))
                .collect();
            assert_eq!(found, starts, "{name}");
            let left: Vec<_> = paths.exits().iter().map(|op| return op.get()).collect();
            assert_eq!(left, exits, "{name}");
            assert_eq!(paths.reentered_at(), None, "{name}");
        }
    }

    #[test]
    fn a_function_whose_first_block_is_a_loop_head_is_reentered_there() {
        let function = analysed(vec![
            block(true, &[Opcode::Jmpnz], &[0, 1]),
            block(false, &[Opcode::Return], &[]),
        ]);
        let paths = PathPlan::of(&function, &Plan::of(&function)).unwrap();
        assert_eq!(paths.reentered_at(), Some(paths.starts()[0].op));
    }

    fn follow(paths: &PathPlan, outcomes: &[u32]) -> Option<NodeId> {
        return outcomes
            .iter()
            .try_fold(paths.graph().entries()[0], |node, &outcome| {
                match paths.step(node, paths.label(OutcomeId::new(outcome))) {
                    Step::To(next) => return Some(next),
                    Step::Ignored => return Some(node),
                    Step::Lost => return None,
                }
            });
    }

    #[test]
    fn iterations_beyond_the_second_and_engine_edges_leave_the_path_unchanged() {
        let paths = path_plan("foreach");
        let twice = follow(&paths, &[0, 2, 2, 3]).unwrap();
        assert!(paths.ends(twice), "the loop was left");
        assert_eq!(
            follow(&paths, &[0, 2, 2, 2, 2, 2, 3]),
            Some(twice),
            "five iterations take the path of two"
        );
        assert_eq!(
            follow(&paths, &[1]),
            follow(&paths, &[0, 3]),
            "skipping an empty array and leaving at once are both zero iterations"
        );
        assert_eq!(
            follow(&paths, &[3, 3]),
            None,
            "a loop that was not entered again cannot be left again"
        );
    }

    #[test]
    #[cfg_attr(
        miri,
        ignore = "unrolls past the 4,096 node limit, which miri's interpreter cannot do in useful time"
    )]
    fn a_function_too_large_to_unroll_has_no_graph() {
        let count: u32 = 5_000;
        let mut blocks: Vec<BlockInput> = (0..count)
            .map(|index| {
                return block(index == 0, &[Opcode::Coalesce], &[index + 1, index + 1]);
            })
            .collect();
        blocks.push(block(false, &[Opcode::Return], &[]));
        let function = analysed(blocks);
        assert_eq!(
            PathPlan::of(&function, &Plan::of(&function)),
            Err(PathGap::GraphTooLarge)
        );
    }

    #[test]
    fn outcome_ids_follow_site_then_successor_order() {
        for name in [
            "and_or",
            "if_elseif_else",
            "try_catch_finally",
            "match_jumptable",
        ] {
            let plan = plan(name);
            let order: Vec<_> = plan
                .outcomes()
                .iter()
                .map(|outcome| return outcome.site)
                .collect();
            let mut sorted = order.clone();
            sorted.sort_unstable();
            assert_eq!(order, sorted, "{name}: sites ascend with ids");
            for (number, outcome) in (0..).zip(plan.outcomes()) {
                assert_eq!(outcome.id.get(), number, "{name}: ids are dense");
            }
        }
    }

    #[test]
    fn a_finally_block_has_an_exception_entry_outcome() {
        let plan = plan("try_catch_finally");
        let entries: Vec<_> = plan
            .outcomes()
            .iter()
            .filter(|outcome| return outcome.kind == EdgeKind::FinallyException)
            .collect();
        assert_eq!(entries.len(), 1, "one finally block, one exception entry");
        let entry = entries[0];
        assert!(
            matches!(entry.origin, Origin::FinallyEntry { .. }),
            "the entry is not an edge"
        );
        assert!(
            plan.outcomes()
                .iter()
                .any(|outcome| return outcome.kind == EdgeKind::Finally),
            "the normal entry stays an edge outcome"
        );
    }

    #[test]
    fn loops_are_planned_with_their_tests() {
        let shapes = [
            ("foreach", LoopShape::Foreach),
            ("for", LoopShape::PreTest),
            ("while", LoopShape::PreTest),
            ("do_while", LoopShape::PostTest),
        ];
        for (name, shape) in shapes {
            let plan = plan(name);
            assert_eq!(plan.loops().len(), 1, "{name}: one loop");
            let planned = &plan.loops()[0];
            assert_eq!(planned.id.get(), 0, "{name}: first loop id");
            assert_eq!(planned.test.shape(), shape, "{name}: shape");
            let outcome_kind = |id| return plan.outcome(id).unwrap().kind;
            match &planned.test {
                LoopTest::Foreach { skip, back, exit } => {
                    assert_eq!(outcome_kind(*skip), EdgeKind::LoopSkip, "{name}");
                    assert_eq!(outcome_kind(*back), EdgeKind::LoopBack, "{name}");
                    assert_eq!(outcome_kind(*exit), EdgeKind::LoopExit, "{name}");
                }
                LoopTest::PreTest {
                    back,
                    exit,
                    entries,
                    ..
                } => {
                    assert_eq!(outcome_kind(*back), EdgeKind::LoopBack, "{name}");
                    assert_eq!(outcome_kind(*exit), EdgeKind::LoopExit, "{name}");
                    assert_eq!(entries.len(), 1, "{name}: one entry jump");
                }
                LoopTest::PostTest { back, .. } => {
                    assert_eq!(outcome_kind(*back), EdgeKind::LoopBack, "{name}");
                }
            }
        }
    }

    fn block(start: bool, ops: &[Opcode], successors: &[u32]) -> BlockInput {
        let flags = BlockFlags::empty().with(BlockFlag::Reachable);
        return BlockInput {
            flags: if start {
                flags.with(BlockFlag::Start)
            } else {
                flags
            },
            ops: ops
                .iter()
                .map(|&opcode| {
                    return Op {
                        opcode,
                        line: Line::new(3).unwrap(),
                    };
                })
                .collect(),
            successors: successors.iter().copied().map(BlockId::new).collect(),
        };
    }

    fn analysed(blocks: Vec<BlockInput>) -> Function {
        return Analysis::try_from(FunctionInput {
            key: "f".parse().unwrap(),
            file: "/app/f.php".parse().unwrap(),
            line_start: Line::new(2).unwrap(),
            line_end: Line::new(9).unwrap(),
            flags: FunctionFlags::empty(),
            blocks,
            handlers: Vec::new(),
        })
        .unwrap()
        .function;
    }

    #[test]
    #[cfg_attr(
        miri,
        ignore = "measures scaling on 20,000 loops, which miri's interpreter cannot run in useful time"
    )]
    fn planning_many_loops_in_one_function_stays_linear() {
        let count: u32 = 20_000;
        let mut blocks = Vec::new();
        for index in 0..count {
            let entry = index * 3;
            blocks.push(block(index == 0, &[Opcode::Jmp], &[entry + 2]));
            blocks.push(block(false, &[Opcode::PreDec], &[entry + 2]));
            blocks.push(block(
                false,
                &[Opcode::IsSmaller, Opcode::Jmpnz],
                &[entry + 1, entry + 3],
            ));
        }
        blocks.push(block(false, &[Opcode::Return], &[]));
        let plan = Plan::of(&analysed(blocks));
        assert_eq!(plan.loops().len(), 20_000, "every loop is planned");
        for (index, planned) in (0..).zip(plan.loops()) {
            let LoopTest::PreTest {
                test,
                back,
                exit,
                entries,
            } = &planned.test
            else {
                panic!("loop {index} is not a pre-test loop: {:?}", planned.test);
            };
            assert_eq!(test.get(), index * 3 + 2, "loop {index}: its test block");
            assert_eq!(
                entries,
                &[BlockId::new(index * 3)],
                "loop {index}: its entry jump"
            );
            assert_eq!(plan.outcome(*back).unwrap().kind, EdgeKind::LoopBack);
            assert_eq!(plan.outcome(*exit).unwrap().kind, EdgeKind::LoopExit);
        }
    }

    fn frameless_coalesce() -> Function {
        use Opcode as O;
        let mut unreachable = block(false, &[O::VerifyReturnType, O::Return], &[]);
        unreachable.flags = BlockFlags::empty();
        return analysed(vec![
            block(true, &[O::Recv, O::JmpFrameless], &[4, 1]),
            block(
                false,
                &[O::InitNsFcallByName, O::SendValEx, O::Coalesce],
                &[3, 2],
            ),
            block(false, &[O::QmAssign], &[3]),
            block(false, &[O::SendValEx, O::DoFcallByName, O::Jmp], &[7]),
            block(false, &[O::Coalesce], &[6, 5]),
            block(false, &[O::QmAssign], &[6]),
            block(false, &[O::FramelessIcall2], &[7]),
            block(false, &[O::VerifyReturnType, O::Return], &[]),
            unreachable,
        ]);
    }

    #[test]
    fn both_copies_of_a_frameless_call_take_the_same_paths() {
        let function = frameless_coalesce();
        let plan = Plan::of(&function);
        let paths = PathPlan::of(&function, &plan).unwrap();
        assert_eq!(
            paths_from(paths.graph(), paths.graph().entries()[0], "", &plan),
            ["o2CoalesceFallback", "o3CoalesceValue"]
        );
    }

    #[test]
    fn the_fallback_copy_of_a_frameless_call_records_into_the_frameless_outcomes() {
        let plan = Plan::of(&frameless_coalesce());
        let planned: Vec<_> = plan
            .outcomes()
            .iter()
            .map(|outcome| return (outcome.id.get(), outcome.site.get(), outcome.kind))
            .collect();
        assert_eq!(
            planned,
            [
                (0, 1, EdgeKind::Engine),
                (1, 1, EdgeKind::Engine),
                (2, 9, EdgeKind::CoalesceFallback),
                (3, 9, EdgeKind::CoalesceValue)
            ],
            "only the frameless copy's coalesce is an outcome"
        );
        let twins: Vec<_> = plan
            .twins()
            .iter()
            .map(|twin| return (twin.id.get(), twin.site.get(), twin.kind))
            .collect();
        assert_eq!(
            twins,
            [
                (2, 4, EdgeKind::CoalesceFallback),
                (3, 4, EdgeKind::CoalesceValue)
            ],
            "the fallback copy's coalesce records the same outcomes"
        );
        let fallbacks: Vec<_> = plan
            .fallbacks()
            .iter()
            .map(|span| return (span.start.get(), span.end.get()))
            .collect();
        assert_eq!(
            fallbacks,
            [(2, 9)],
            "the fallback copy spans the namespaced call"
        );
    }
}
