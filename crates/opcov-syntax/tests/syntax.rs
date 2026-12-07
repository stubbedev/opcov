#[cfg(test)]
mod syntax {
    use std::fs;
    use std::path::{Path, PathBuf};

    use opcov_core::cfg::{Analysis, FilePath, FunctionKey, Line, OpIndex, Plan};
    use opcov_core::kind::{EdgeKind, LoopKind};
    use opcov_syntax::{
        BranchKind, Construct, ConstructKind, FunctionSource, Location, LookupError, MarkerProblem,
        OutcomeRef, SourceFile, SyntaxErrorKind, Unmatched, outcome_refs,
    };

    const FIXTURES: [&str; 5] = ["branches", "arms", "loops", "functions", "columns"];

    fn fixture_dir() -> PathBuf {
        return Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures");
    }

    fn parse(name: &str) -> SourceFile {
        let path = fixture_dir().join(format!("{name}.php"));
        let source = fs::read(&path).unwrap();
        return SourceFile::parse(format!("{name}.php").parse().unwrap(), &source).unwrap();
    }

    fn function<'a>(file: &'a SourceFile, key: &str) -> &'a FunctionSource {
        return file.function(&key.parse().unwrap()).unwrap();
    }

    fn line(number: u32) -> Line {
        return Line::new(number).unwrap();
    }

    fn outcome(site: u32, kind: EdgeKind, at: u32) -> OutcomeRef {
        return OutcomeRef {
            site: OpIndex::new(site),
            kind,
            line: line(at),
        };
    }

    fn locate(
        function: &FunctionSource,
        outcomes: &[OutcomeRef],
    ) -> Vec<Result<Location, Unmatched>> {
        return function
            .match_outcomes(outcomes)
            .outcomes()
            .iter()
            .map(|matched| return matched.location)
            .collect();
    }

    fn located(function: &FunctionSource, outcome: OutcomeRef) -> Location {
        let mut found = locate(function, &[outcome]);
        return found.pop().unwrap().unwrap();
    }

    fn spans(location: Location) -> (String, String) {
        return (location.span.to_string(), location.outcome_span.to_string());
    }

    #[test]
    fn fixtures_produce_the_expected_functions_and_constructs() {
        for name in FIXTURES {
            let file = parse(name);
            let actual = serde_json::to_value(file.functions()).unwrap();
            let expected_path = fixture_dir().join(format!("{name}.json"));
            let expected: serde_json::Value =
                serde_json::from_str(&fs::read_to_string(&expected_path).unwrap()).unwrap();
            assert_eq!(
                actual,
                expected,
                "{name}: actual\n{}",
                serde_json::to_string_pretty(&actual).unwrap()
            );
        }
    }

    #[test]
    fn several_outcomes_on_one_line_match_in_compilation_order() {
        let file = parse("branches");
        let branches = function(&file, "branches");
        let coalesce = locate(
            branches,
            &[
                outcome(1, EdgeKind::CoalesceFallback, 16),
                outcome(2, EdgeKind::CoalesceValue, 16),
            ],
        );
        let outer = coalesce[0].unwrap();
        assert_eq!(
            outer.construct,
            ConstructKind::Branch(BranchKind::Coalesce),
            "outer kind"
        );
        assert_eq!(
            spans(outer).0,
            "16:10-16:24",
            "the first COALESCE is the outer `??`"
        );
        assert_eq!(
            spans(coalesce[1].unwrap()).0,
            "16:16-16:24",
            "the second COALESCE is the inner `??`"
        );
        let nullsafe = locate(
            branches,
            &[
                outcome(5, EdgeKind::NullsafeNull, 18),
                outcome(6, EdgeKind::NullsafeNull, 18),
            ],
        );
        assert_eq!(
            nullsafe[0].unwrap().construct,
            ConstructKind::Branch(BranchKind::NullsafeProperty),
            "the object's `?->` is compiled first"
        );
        assert_eq!(
            nullsafe[1].unwrap().construct,
            ConstructKind::Branch(BranchKind::NullsafeMethodCall),
            "the call's `?->` is compiled second"
        );
    }

    #[test]
    fn short_circuits_and_conditions_on_one_line_are_told_apart() {
        let file = parse("branches");
        let branches = function(&file, "branches");
        let found = locate(
            branches,
            &[
                outcome(3, EdgeKind::ShortCircuit, 6),
                outcome(4, EdgeKind::IfTrue, 6),
                outcome(7, EdgeKind::Evaluate, 19),
                outcome(8, EdgeKind::Evaluate, 19),
            ],
        );
        let kinds: Vec<ConstructKind> = found
            .iter()
            .map(|result| return result.unwrap().construct)
            .collect();
        assert_eq!(
            kinds,
            vec![
                ConstructKind::Branch(BranchKind::And),
                ConstructKind::Branch(BranchKind::ElseIf),
                ConstructKind::Branch(BranchKind::LogicalAnd),
                ConstructKind::Branch(BranchKind::LogicalOr),
            ],
            "`and` inside the parentheses is compiled before `or`"
        );
    }

    #[test]
    fn multi_line_chains_and_isset_lists_match_each_short_circuit() {
        let source = b"<?php\nfunction f($a, $b, $c, $x) {\n    if ($a\n        && $b\n        && $c) {\n        return isset($x['a'], $x['b'], $x['c']);\n    }\n}\n";
        let file = SourceFile::parse("chains.php".parse().unwrap(), source).unwrap();
        let chains = function(&file, "f");
        let found: Vec<(ConstructKind, String)> = locate(
            chains,
            &[
                outcome(4, EdgeKind::ShortCircuit, 3),
                outcome(6, EdgeKind::ShortCircuit, 4),
                outcome(10, EdgeKind::ShortCircuit, 6),
                outcome(12, EdgeKind::Evaluate, 6),
            ],
        )
        .into_iter()
        .map(|result| {
            let location = result.unwrap();
            return (location.construct, location.span.to_string());
        })
        .collect();
        assert_eq!(
            found,
            vec![
                (
                    ConstructKind::Branch(BranchKind::And),
                    String::from("3:9-4:14")
                ),
                (
                    ConstructKind::Branch(BranchKind::And),
                    String::from("3:9-5:14")
                ),
                (
                    ConstructKind::Branch(BranchKind::Isset),
                    String::from("6:22-6:38")
                ),
                (
                    ConstructKind::Branch(BranchKind::Isset),
                    String::from("6:22-6:47")
                ),
            ],
            "the opcode of a chained `&&` carries the line of the last operand compiled before \
             it, and `isset` with three arguments short-circuits after the first and the second"
        );
    }

    #[test]
    fn nested_multi_line_ternaries_match_by_condition_line() {
        let file = parse("branches");
        let branches = function(&file, "branches");
        let outer = located(branches, outcome(9, EdgeKind::IfTrue, 20));
        let inner = located(branches, outcome(10, EdgeKind::IfFalse, 21));
        assert_eq!(
            spans(outer).0,
            "20:10-22:12",
            "outer ternary spans three lines"
        );
        assert_eq!(spans(inner).0, "21:12-21:22", "inner ternary");
    }

    #[test]
    fn unmatched_outcomes_carry_a_reason() {
        let file = parse("branches");
        let branches = function(&file, "branches");
        let found = locate(
            branches,
            &[
                outcome(1, EdgeKind::CoalesceValue, 16),
                outcome(2, EdgeKind::CoalesceValue, 16),
                outcome(3, EdgeKind::CoalesceValue, 16),
                outcome(4, EdgeKind::Engine, 16),
                outcome(5, EdgeKind::CoalesceValue, 4),
            ],
        );
        assert_eq!(
            found,
            vec![
                Err(Unmatched::Ambiguous {
                    sources: 3,
                    candidates: 2
                }),
                Err(Unmatched::Ambiguous {
                    sources: 3,
                    candidates: 2
                }),
                Err(Unmatched::Ambiguous {
                    sources: 3,
                    candidates: 2
                }),
                Err(Unmatched::NotFromSource),
                Err(Unmatched::NoConstruct),
            ],
            "ambiguity is reported, never guessed"
        );
        let matching = branches.match_outcomes(&[outcome(5, EdgeKind::CoalesceValue, 4)]);
        assert_eq!(
            matching.unmatched().count(),
            1,
            "the unmatched list names the outcome"
        );
    }

    #[test]
    fn match_arms_resolve_to_the_arm_in_source_position() {
        let file = parse("arms");
        let arms = function(&file, "arms");
        let default = located(arms, outcome(0, EdgeKind::MatchArm(1), 4));
        assert_eq!(
            spans(default).1,
            "6:9-6:27",
            "arm 1 is the default arm in the middle"
        );
        let found = locate(
            arms,
            &[
                outcome(0, EdgeKind::MatchArm(5), 4),
                outcome(0, EdgeKind::MatchNoArm, 4),
                outcome(1, EdgeKind::MatchNoArm, 10),
            ],
        );
        assert_eq!(
            found[0],
            Err(Unmatched::ArmOutOfRange { arm: 5, arms: 3 }),
            "an arm past the end is reported"
        );
        assert_eq!(
            found[1],
            Err(Unmatched::KindMismatch {
                construct: ConstructKind::Match
            }),
            "a match with a default arm cannot miss"
        );
        assert_eq!(spans(found[2].unwrap()).1, "9:10-12:6", "no arm matched");
    }

    fn cfg_golden(name: &str) -> (SourceFile, Vec<OutcomeRef>, FunctionKey) {
        let path = golden_paths()
            .into_iter()
            .find(|path| return path.file_stem().unwrap() == name)
            .unwrap();
        let golden: serde_json::Value =
            serde_json::from_str(&fs::read_to_string(&path).unwrap()).unwrap();
        let analysis: Analysis = serde_json::from_value(golden["expected"].clone()).unwrap();
        let file = SourceFile::parse(
            golden["input"]["file"].as_str().unwrap().parse().unwrap(),
            golden["source"].as_str().unwrap().as_bytes(),
        )
        .unwrap();
        return (
            file,
            outcome_refs(&analysis.function),
            analysis.function.key().clone(),
        );
    }

    fn no_arm_covers(name: &str) -> serde_json::Value {
        let (file, outcomes, key) = cfg_golden(name);
        let function = file.function(&key).unwrap();
        let matching = function.match_outcomes(&outcomes);
        let no_arm = matching
            .outcomes()
            .iter()
            .find(|matched| return matched.outcome.kind == EdgeKind::MatchNoArm)
            .unwrap();
        let construct = function.construct(&no_arm.location.unwrap()).unwrap();
        return serde_json::to_value(construct.covers()).unwrap();
    }

    fn match_covers(file: &SourceFile, key: &str) -> serde_json::Value {
        let found = function(file, key)
            .constructs()
            .iter()
            .find(|construct| return construct.kind() == ConstructKind::Match)
            .unwrap();
        return serde_json::to_value(found.covers()).unwrap();
    }

    #[test]
    fn a_match_over_this_inside_an_enum_names_the_cases_its_arms_cover() {
        assert_eq!(
            no_arm_covers("enum_method"),
            serde_json::json!({"name": "Suit", "cases": ["Hearts", "Spades"]}),
            "the compiled MatchNoArm leads to the match over `$this`"
        );
        assert_eq!(
            no_arm_covers("match_chain_no_default"),
            serde_json::Value::Null,
            "a match over an untyped expression covers no enum"
        );
        let (file, ..) = cfg_golden("enum_method");
        let declared = file.enums();
        assert_eq!(
            serde_json::to_value(declared).unwrap(),
            serde_json::json!([{"name": "Suit", "cases": ["Hearts", "Spades"]}]),
            "the file declares the enum with its cases"
        );
        let covers = file
            .functions()
            .iter()
            .flat_map(|function| return function.constructs())
            .find_map(Construct::covers)
            .unwrap();
        assert!(covers.covers(&declared[0]), "every case has an arm");
    }

    #[test]
    fn typed_parameters_properties_and_annotated_variables_name_their_enum() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

final class Label
{
    private Kind $kind;
    private ?Kind $maybe;

    public function __construct(private Kind $promoted) {}

    public function parameter(Kind $suit): string
    {
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function property(): string
    {
        return match ($this->kind) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function promoted(): string
    {
        return match ($this->promoted) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function annotated(): string
    {
        /** @var Kind $local */
        $local = $this->pick();
        return match ($local) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function partial(Kind $suit): string
    {
        return match ($suit) { Kind::Hearts => 'h' };
    }

    public function reassigned(Kind $suit): string
    {
        $suit = $this->pick();
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function passed(Kind $suit): string
    {
        $this->inspect($suit);
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function nullable(): string
    {
        return match ($this->maybe) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function defaulted(Kind $suit): string
    {
        return match ($suit) { Kind::Hearts => 'h', default => 's' };
    }

    public function untyped($suit): string
    {
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function mixed(Kind $suit): string
    {
        return match ($suit) { Kind::Hearts => 'h', \App\Other::Spades => 's' };
    }
}
";
        let file = SourceFile::parse("label.php".parse().unwrap(), source).unwrap();
        let both = serde_json::json!({"name": "App\\Kinds\\Suit", "cases": ["Hearts", "Spades"]});
        for method in ["parameter", "property", "promoted", "annotated"] {
            assert_eq!(
                match_covers(&file, &format!("App\\Cards\\Label::{method}")),
                both.clone(),
                "{method}: the subject is a single enum and the arms name its cases"
            );
        }
        assert_eq!(
            match_covers(&file, "App\\Cards\\Label::partial"),
            serde_json::json!({"name": "App\\Kinds\\Suit", "cases": ["Hearts"]}),
            "a missing case is kept for the gate to compare with the declaration"
        );
        for method in [
            "reassigned",
            "passed",
            "nullable",
            "defaulted",
            "untyped",
            "mixed",
        ] {
            assert_eq!(
                match_covers(&file, &format!("App\\Cards\\Label::{method}")),
                serde_json::Value::Null,
                "{method}: the subject's enum is not proven"
            );
        }
    }

    #[test]
    fn a_native_from_call_names_its_enum() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

enum Suit: string
{
    case Hearts = 'hearts';
    case Spades = 'spades';

    public function copied(): string
    {
        return match (self::from($this->value)) { Suit::Hearts => 'h', Suit::Spades => 's' };
    }
}

final class Deck
{
    public function picked(string $value): string
    {
        return match (Suit::FROM($value)) { Suit::Hearts => 'h', Suit::Spades => 's' };
    }

    public function partial(string $value): string
    {
        return match ((Kind::from($value))) { Kind::Hearts => 'h' };
    }
}
";
        let file = SourceFile::parse("suit.php".parse().unwrap(), source).unwrap();
        let both = serde_json::json!({"name": "App\\Cards\\Suit", "cases": ["Hearts", "Spades"]});
        for key in ["App\\Cards\\Suit::copied", "App\\Cards\\Deck::picked"] {
            assert_eq!(
                match_covers(&file, key),
                both.clone(),
                "{key}: `from()` returns `static` and the arms name its cases"
            );
        }
        assert_eq!(
            match_covers(&file, "App\\Cards\\Deck::partial"),
            serde_json::json!({"name": "App\\Kinds\\Suit", "cases": ["Hearts"]}),
            "a missing case is kept for the gate to compare with the declaration"
        );
    }

    #[test]
    fn a_try_from_call_states_no_enum_on_its_own() {
        let source = br"<?php
namespace App\Cards;

enum Suit: string
{
    case Hearts = 'hearts';
    case Spades = 'spades';
}

function tried(string $value): string
{
    return match (Suit::tryFrom($value)) { Suit::Hearts => 'h', Suit::Spades => 's' };
}
";
        let file = SourceFile::parse("try.php".parse().unwrap(), source).unwrap();
        assert_eq!(
            match_covers(&file, "App\\Cards\\tried"),
            serde_json::Value::Null,
            "`tryFrom()` returns `?static`, so the no-arm outcome is still taken"
        );
    }

    #[test]
    fn a_static_call_typed_by_a_method_tag_names_its_enum() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

/**
 * @method static Kind pick()
 * @method Kind draw()
 * @method static int peek()
 * @phpstan-method static Kind peek()
 */
final class Deck
{
    use Draws;

    public function picked(): string
    {
        return match (Deck::pick()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function drawn(): string
    {
        return match (self::draw()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function peeked(): string
    {
        return match (self::peek()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }
}

/**
 * @method static Kind deal()
 */
trait Draws
{
    public function dealt(): string
    {
        return match (self::deal()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }
}

/**
 * @method static Card dealt()
 */
enum Card: string
{
    case Hearts = 'hearts';
    case Spades = 'spades';
}

function dealt(): string
{
    return match (Card::dealt()) { Card::Hearts => 'h', Card::Spades => 's' };
}
";
        let file = SourceFile::parse("deck.php".parse().unwrap(), source).unwrap();
        let suit = serde_json::json!({"name": "App\\Kinds\\Suit", "cases": ["Hearts", "Spades"]});
        for key in [
            "App\\Cards\\Deck::picked",
            "App\\Cards\\Deck::drawn",
            "App\\Cards\\Deck::peeked",
            "App\\Cards\\Draws::dealt",
        ] {
            assert_eq!(
                match_covers(&file, key),
                suit.clone(),
                "{key}: the tag declares the enum and the arms name its cases"
            );
        }
        assert_eq!(
            match_covers(&file, "App\\Cards\\dealt"),
            serde_json::json!({"name": "App\\Cards\\Card", "cases": ["Hearts", "Spades"]}),
            "an enum's tag names the enum itself"
        );
    }

    #[test]
    fn a_method_tag_states_no_enum_it_cannot_prove() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

/**
 * @method static Kind pick()
 */
final class Overridden
{
    public static function pick(): array
    {
        return [];
    }

    public function picked(): string
    {
        return match (self::pick()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }
}

/**
 * @method static mixed size()
 * @method static Kind|null maybe()
 * @method static Kind[] all()
 */
final class Vague
{
    public function sized(): string
    {
        return match (self::size()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function maybe(): string
    {
        return match (self::maybe()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function all(): string
    {
        return match (self::all()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }
}
";
        let file = SourceFile::parse("vague.php".parse().unwrap(), source).unwrap();
        assert_eq!(
            match_covers(&file, "App\\Cards\\Overridden::picked"),
            serde_json::Value::Null,
            "the declared method wins over the tag"
        );
        for method in ["sized", "maybe", "all"] {
            assert_eq!(
                match_covers(&file, &format!("App\\Cards\\Vague::{method}")),
                serde_json::Value::Null,
                "{method}: a vague tag proves no enum"
            );
        }
    }

    #[test]
    fn a_builtin_type_word_in_a_tag_names_no_class() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

/**
 * @method static mixed size()
 * @method static Mixed other()
 * @method static int count()
 * @method static Kind pick()
 */
final class Vague
{
    public function sized(): string
    {
        return match (self::size()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function othered(): string
    {
        return match (self::other()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function counted(): string
    {
        return match (self::count()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function picked(): string
    {
        return match (self::pick()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function annotated(): string
    {
        /** @var mixed $local */
        $local = $this->input();
        return match ($local) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    private function input()
    {
        return null;
    }
}
";
        let file = SourceFile::parse("builtins.php".parse().unwrap(), source).unwrap();
        let returned: Vec<String> = file
            .returns()
            .iter()
            .map(|(method, class)| return format!("{class}::{}", method.method()))
            .collect();
        assert_eq!(
            returned,
            vec![String::from("App\\Kinds\\Suit::pick")],
            "only the tag naming a real class records a return"
        );
        for method in ["sized", "othered", "counted", "annotated"] {
            assert_eq!(
                match_covers(&file, &format!("App\\Cards\\Vague::{method}")),
                serde_json::Value::Null,
                "{method}: a builtin type word proves no enum"
            );
        }
        assert_eq!(
            match_covers(&file, "App\\Cards\\Vague::picked"),
            serde_json::json!({"name": "App\\Kinds\\Suit", "cases": ["Hearts", "Spades"]}),
            "a real class name still resolves"
        );
    }

    #[test]
    fn a_tag_naming_a_class_resolves_it_and_a_pseudo_type_does_not() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

/**
 * @method static Kind imported()
 * @method static \App\Kinds\Suit rooted()
 * @method static Shapes\Circle prefixed()
 * @method static self selfish()
 * @method static static staticky()
 * @method static parent parental()
 */
final class Deck
{
    public Kind $suit;

    public function imports(): string
    {
        return match (self::imported()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function throughSelf(): string
    {
        /** @var self $other */
        $other = $this->peer();

        return match ($other->suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    private function peer()
    {
        return $this;
    }

    public function roots(): string
    {
        return match (self::rooted()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function prefixes(): string
    {
        return match (self::prefixed()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function selves(): string
    {
        return match (self::selfish()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function statics(): string
    {
        return match (self::staticky()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function parents(): string
    {
        return match (self::parental()) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }
}
";
        let file = SourceFile::parse("boundary.php".parse().unwrap(), source).unwrap();
        let returned: Vec<String> = file
            .returns()
            .iter()
            .map(|(method, class)| return format!("{class}::{}", method.method()))
            .collect();
        assert_eq!(
            returned,
            vec![
                String::from("App\\Kinds\\Suit::imported"),
                String::from("App\\Cards\\Shapes\\Circle::prefixed"),
                String::from("App\\Kinds\\Suit::rooted"),
            ],
            "an imported, a rooted and a namespace-prefixed name resolve; a pseudo-type records nothing"
        );
        let suit = serde_json::json!({"name": "App\\Kinds\\Suit", "cases": ["Hearts", "Spades"]});
        for method in ["imports", "roots", "throughSelf"] {
            assert_eq!(
                match_covers(&file, &format!("App\\Cards\\Deck::{method}")),
                suit.clone(),
                "{method}: the tag names the enum"
            );
        }
        for method in ["prefixes", "selves", "statics", "parents"] {
            assert_eq!(
                match_covers(&file, &format!("App\\Cards\\Deck::{method}")),
                serde_json::Value::Null,
                "{method}: no class proves the enum"
            );
        }
    }

    #[test]
    fn a_property_fetch_on_a_typed_variable_names_its_object_property_enum() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

final readonly class Section
{
    public function __construct(public Kind $topic) {}
}

function describe(Section $section): string
{
    return match ($section->topic) { Kind::Hearts => 'h', Kind::Spades => 's' };
}

final class Reader
{
    public function parameter(Section $section): string
    {
        return match ($section->topic) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function annotated(): string
    {
        /** @var Section $section */
        $section = $this->pick();
        return match ($section->topic) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function reassigned(Section $section): string
    {
        $section = $this->pick();
        return match ($section->topic) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function passed(Section $section): string
    {
        $this->inspect($section);
        return match ($section->topic) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function untyped($section): string
    {
        return match ($section->topic) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function elsewhere(Elsewhere $section): string
    {
        return match ($section->topic) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    private function pick(): Section
    {
        return $this->pick();
    }

    private function inspect(Section $section): void {}
}
";
        let file = SourceFile::parse("section.php".parse().unwrap(), source).unwrap();
        let both = serde_json::json!({"name": "App\\Kinds\\Suit", "cases": ["Hearts", "Spades"]});
        for key in [
            "App\\Cards\\describe",
            "App\\Cards\\Reader::parameter",
            "App\\Cards\\Reader::annotated",
        ] {
            assert_eq!(
                match_covers(&file, key),
                both.clone(),
                "{key}: the object's declared class types the property as the enum"
            );
        }
        for key in [
            "App\\Cards\\Reader::reassigned",
            "App\\Cards\\Reader::passed",
            "App\\Cards\\Reader::untyped",
            "App\\Cards\\Reader::elsewhere",
        ] {
            assert_eq!(
                match_covers(&file, key),
                serde_json::Value::Null,
                "{key}: the object's class is not proven"
            );
        }
    }

    #[test]
    fn a_parameter_referenced_anywhere_in_its_function_names_no_enum() {
        let source = br"<?php
namespace App\Cards;

use App\Kinds\Suit as Kind;

final class Label
{
    public function aliased(Kind $suit): string
    {
        $alias = &$suit;
        $alias = null;
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function listed(Kind $suit): string
    {
        $aliases = [&$suit];
        $aliases[0] = null;
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function iterated(Kind $suit, array $suits): string
    {
        foreach ($suits as &$suit) {
        }
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function globalised(Kind $suit): string
    {
        global $suit;
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function statically(Kind $suit): string
    {
        static $suit;
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function destructured(Kind $suit, array $pair): string
    {
        [&$suit] = $pair;
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }

    public function unpacked(Kind $suit, array $pair): string
    {
        list(, &$suit) = $pair;
        return match ($suit) { Kind::Hearts => 'h', Kind::Spades => 's' };
    }
}
";
        let file = SourceFile::parse("label.php".parse().unwrap(), source).unwrap();
        for method in [
            "aliased",
            "listed",
            "iterated",
            "globalised",
            "statically",
            "destructured",
            "unpacked",
        ] {
            assert_eq!(
                match_covers(&file, &format!("App\\Cards\\Label::{method}")),
                serde_json::Value::Null,
                "{method}: a reference lets the subject leave its enum"
            );
        }
    }

    #[test]
    fn arms_cover_a_declaration_only_when_they_name_each_of_its_cases() {
        let enums = b"<?php\nnamespace App\\Kinds;\nenum Suit { case Hearts; case Spades; }\nenum Grown { case Hearts; case Spades; case Clubs; }\nfunction pick(Suit $s, Grown $g) {\n    return [\n        match ($s) { Suit::Hearts => 1, Suit::Spades => 2 },\n        match ($g) { Grown::Hearts => 1, Grown::Spades => 2 },\n    ];\n}\n";
        let file = SourceFile::parse("enums.php".parse().unwrap(), enums).unwrap();
        let declared = file.enums();
        let arms: Vec<_> = function(&file, "App\\Kinds\\pick")
            .constructs()
            .iter()
            .filter_map(Construct::covers)
            .collect();
        assert_eq!(arms.len(), 2, "both matches name one enum");
        assert!(arms[0].covers(&declared[0]), "Suit is covered");
        assert!(!arms[1].covers(&declared[1]), "Grown gained Clubs");
        assert!(
            !arms[0].covers(&declared[1]),
            "another enum is never covered"
        );
    }

    fn loop_markers<'f>(file: &'f SourceFile, key: &str) -> Vec<Option<&'f str>> {
        return function(file, key)
            .constructs()
            .iter()
            .filter(|construct| return matches!(construct.kind(), ConstructKind::Loop(_)))
            .map(Construct::marker)
            .collect();
    }

    #[test]
    fn opcov_markers_mark_the_loop_starting_on_their_line() {
        let source = b"<?php
function f(array $rows, array $other): void
{
    foreach ($rows as $row) { // opcov: non-empty rows come from a fixed table
    }
    // opcov: non-empty nothing here
    foreach ($other as $o) { // opcov: non-empty
    }
    foreach ($other as $o) {} foreach ($rows as $r) {} // opcov: non-empty two loops
    $x = 1; # opcov: nonempty typo
}
";
        let file = SourceFile::parse("markers.php".parse().unwrap(), source).unwrap();
        assert_eq!(
            loop_markers(&file, "f"),
            vec![Some("rows come from a fixed table"), None, None, None],
            "only the marker with a reason on a single loop's line counts"
        );
        let stray: Vec<(u32, MarkerProblem)> = file
            .stray_markers()
            .iter()
            .map(|marker| return (marker.line.get(), marker.problem.clone()))
            .collect();
        assert_eq!(
            stray,
            vec![
                (6, MarkerProblem::NoLoop),
                (7, MarkerProblem::NoReason),
                (9, MarkerProblem::SeveralLoops(2)),
                (
                    10,
                    MarkerProblem::UnknownDirective(String::from("nonempty typo"))
                ),
            ],
            "every marker that acknowledges no loop is reported"
        );
    }

    #[test]
    fn switch_cases_resolve_through_shared_bodies_and_engine_quirks() {
        let file = parse("arms");
        let arms = function(&file, "arms");
        let shared = located(arms, outcome(2, EdgeKind::SwitchCase(0), 15));
        assert_eq!(spans(shared).1, "14:9-17:19", "cases 1 and 2 share a body");
        let fallthrough = located(arms, outcome(3, EdgeKind::SwitchCase(1), 19));
        assert_eq!(
            spans(fallthrough).1,
            "18:9-20:22",
            "default falls into case 3"
        );
        let end = located(arms, outcome(4, EdgeKind::SwitchCase(2), 21));
        assert_eq!(
            spans(end).1,
            "21:9-21:16",
            "the empty last case jumps to the end"
        );
        let default = located(arms, outcome(5, EdgeKind::SwitchDefault, 21));
        assert_eq!(spans(default).1, "18:9-18:17", "the default clause");
        let true_case = located(arms, outcome(6, EdgeKind::MatchArm(0), 24));
        assert_eq!(
            spans(true_case).1,
            "24:9-26:19",
            "switch (true) classified as a match chain"
        );
        let true_end = located(arms, outcome(7, EdgeKind::MatchArm(1), 24));
        assert_eq!(
            spans(true_end).1,
            "23:5-27:6",
            "no case of switch (true) matched"
        );
        let false_cases = locate(
            arms,
            &[
                outcome(8, EdgeKind::IfFalse, 29),
                outcome(9, EdgeKind::IfFalse, 32),
            ],
        );
        assert_eq!(
            false_cases
                .iter()
                .map(|result| return spans(result.unwrap()).1)
                .collect::<Vec<_>>(),
            vec!["29:9-31:19".to_owned(), "32:9-33:22".to_owned()],
            "switch (false) compiles like if/else and maps to its cases"
        );
        let wrong = locate(arms, &[outcome(10, EdgeKind::MatchArm(0), 14)]);
        assert_eq!(
            wrong[0],
            Err(Unmatched::KindMismatch {
                construct: ConstructKind::Switch
            }),
            "only switch (true) becomes a match chain"
        );
    }

    #[test]
    fn loops_catches_and_finally_paths_match() {
        let file = parse("loops");
        let loops = function(&file, "loops");
        let found = locate(
            loops,
            &[
                outcome(1, EdgeKind::LoopBack, 4),
                outcome(2, EdgeKind::LoopExit, 8),
                outcome(3, EdgeKind::LoopBack, 10),
                outcome(4, EdgeKind::LoopBack, 15),
                outcome(5, EdgeKind::LoopEnter, 16),
                outcome(6, EdgeKind::LoopBack, 16),
                outcome(7, EdgeKind::Finally, 20),
                outcome(8, EdgeKind::Catch, 21),
                outcome(9, EdgeKind::Catch, 21),
                outcome(10, EdgeKind::Catch, 23),
                outcome(11, EdgeKind::Finally, 25),
            ],
        );
        let kinds: Vec<ConstructKind> = found
            .iter()
            .map(|result| return result.unwrap().construct)
            .collect();
        assert_eq!(
            kinds,
            vec![
                ConstructKind::Loop(LoopKind::For),
                ConstructKind::Loop(LoopKind::For),
                ConstructKind::Loop(LoopKind::While),
                ConstructKind::Loop(LoopKind::DoWhile),
                ConstructKind::Loop(LoopKind::Foreach),
                ConstructKind::Loop(LoopKind::Foreach),
                ConstructKind::Finally,
                ConstructKind::Catch,
                ConstructKind::Catch,
                ConstructKind::Catch,
                ConstructKind::Finally,
            ],
            "every loop shape, catch type and finally path"
        );
        let types: Vec<String> = found[7..10]
            .iter()
            .map(|result| return spans(result.unwrap()).1)
            .collect();
        assert_eq!(
            types,
            vec!["21:14-21:29", "21:32-21:49", "23:14-23:24"],
            "each CATCH maps to its caught type"
        );
    }

    #[test]
    fn a_finally_entered_by_an_exception_matches_its_finally_clause() {
        let file = parse("loops");
        let loops = function(&file, "loops");
        let location = located(loops, outcome(40, EdgeKind::FinallyException, 26));
        assert_eq!(location.construct, ConstructKind::Finally, "the construct");
        assert_eq!(
            spans(location).1,
            "25:7-27:6",
            "the outcome spans the finally clause"
        );
    }

    #[test]
    fn outcomes_of_one_line_are_told_apart_by_their_site() {
        let file = parse("branches");
        let branches = function(&file, "branches");
        let found = locate(
            branches,
            &[
                outcome(40, EdgeKind::CoalesceValue, 16),
                outcome(40, EdgeKind::CoalesceFallback, 16),
                outcome(43, EdgeKind::CoalesceValue, 16),
                outcome(43, EdgeKind::CoalesceFallback, 16),
            ],
        );
        let spans: Vec<String> = found
            .iter()
            .map(|result| return result.unwrap().span.to_string())
            .collect();
        assert_eq!(
            spans[0], spans[1],
            "both outcomes of the first site share a construct"
        );
        assert_eq!(
            spans[2], spans[3],
            "both outcomes of the second site share a construct"
        );
        assert_ne!(spans[0], spans[2], "the two sites are two constructs");
    }

    #[test]
    fn functions_are_keyed_like_the_engine() {
        let file = parse("functions");
        for (key, line) in [
            ("{closure}@functions.php:24-24", "24:29-24:46"),
            ("{closure}@functions.php:24-24#1", "24:69-24:86"),
            ("{closure}@functions.php:25-25", "25:19-25:49"),
            ("{closure}@functions.php:25-25#1", "25:30-25:49"),
            ("{closure}@functions.php:26-28", "26:20-28:10"),
            ("class@anonymous@functions.php:63-63::run", "63:22-63:62"),
            ("class@anonymous@functions.php:63-63#1::run", "63:88-63:123"),
        ] {
            assert_eq!(
                function(&file, key).span().to_string(),
                line,
                "{key} is the one at {line}: arrow functions and closures share one key kind, \
                 ranked by source position among the same line span"
            );
        }
        let arrow: FunctionKey = "{closure}@functions.php:24-24#2".parse().unwrap();
        assert_eq!(
            file.function(&arrow),
            Err(LookupError::NotFound { key: arrow.clone() }),
            "only two closures share line 24"
        );
        let missing: FunctionKey = "App\\Models\\User::missing".parse().unwrap();
        assert_eq!(
            file.function(&missing),
            Err(LookupError::NotFound {
                key: missing.clone()
            }),
            "unknown functions are reported"
        );
        let inner = function(&file, "{closure}@functions.php:25-25#1");
        let coalesce = located(inner, outcome(0, EdgeKind::CoalesceFallback, 25));
        assert_eq!(
            spans(coalesce).0,
            "25:41-25:49",
            "the nested arrow function owns the `??`"
        );
        let color = function(&file, "App\\Models\\Suit::color");
        assert_eq!(
            color.span().start().line().get(),
            52,
            "enum methods are keyed under the enum"
        );
    }

    #[test]
    fn same_span_declarations_are_keyed_like_the_engine_ranks_them() {
        let path = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../tests/phpt/keys/fixtures/ordinals.php");
        let source = fs::read(&path).unwrap();
        let file = SourceFile::parse("ordinals.php".parse().unwrap(), &source).unwrap();
        let mut keys: Vec<FunctionKey> = file
            .functions()
            .iter()
            .map(|function| return function.key().clone())
            .collect();
        keys.sort();
        let keys: Vec<String> = keys.iter().map(ToString::to_string).collect();
        assert_eq!(
            keys,
            [
                "{main}@ordinals.php",
                "holder",
                "class@anonymous@ordinals.php:6-6::run",
                "class@anonymous@ordinals.php:6-6#1::run",
                "class@anonymous@ordinals.php:7-7::make",
                "class@anonymous@ordinals.php:7-7#1::run",
                "{closure}@ordinals.php:2-2",
                "{closure}@ordinals.php:2-2#1",
                "{closure}@ordinals.php:3-3",
                "{closure}@ordinals.php:3-3#1",
                "{closure}@ordinals.php:4-4",
                "{closure}@ordinals.php:4-4#1",
                "{closure}@ordinals.php:5-5",
                "{closure}@ordinals.php:5-5#1",
                "{closure}@ordinals.php:8-8",
                "{closure}@ordinals.php:8-8#1",
            ],
            "the keys tests/phpt/keys/ordinals.phpt expects from the engine"
        );
        assert_eq!(
            function(&file, "{closure}@ordinals.php:4-4")
                .span()
                .to_string(),
            "4:11-4:30",
            "the outer arrow function ranks first"
        );
    }

    fn keys_fixture(name: &str) -> (Vec<u8>, SourceFile) {
        let path = Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../tests/phpt/keys/fixtures")
            .join(name);
        let source = fs::read(&path).unwrap();
        let file = SourceFile::parse(name.parse().unwrap(), &source).unwrap();
        return (source, file);
    }

    fn text_at(source: &[u8], function: &FunctionSource) -> String {
        let start = function.span().start();
        let line = source
            .split(|&byte| return byte == b'\n')
            .nth(usize::try_from(start.line().get().checked_sub(1).unwrap()).unwrap())
            .unwrap();
        let column = usize::try_from(start.column().get().checked_sub(1).unwrap()).unwrap();
        return String::from_utf8(line[column..].to_vec()).unwrap();
    }

    #[test]
    fn closures_sharing_a_span_across_declarations_are_keyed_like_the_engine_ranks_them() {
        let (source, file) = keys_fixture("roots.php");
        for (key, text) in [
            ("{closure}@roots.php:2-2", "fn () => 2;"),
            ("{closure}@roots.php:2-2#1", "fn () => 1;"),
            ("{closure}@roots.php:3-3", "fn () => 4;"),
            ("{closure}@roots.php:3-3#1", "fn () => 3;"),
            ("{closure}@roots.php:4-4", "fn () => 6;"),
            ("{closure}@roots.php:4-4#1", "fn () => 5;"),
            ("{closure}@roots.php:5-5", "fn () => 9;"),
            ("{closure}@roots.php:5-5#1", "fn () => 7;"),
            ("{closure}@roots.php:5-5#2", "fn () => 8;"),
            ("{closure}@roots.php:6-6", "fn () => 10;"),
            ("{closure}@roots.php:6-6#1", "fn () => 11;"),
            ("{closure}@roots.php:7-7", "fn () => 13;"),
            ("{closure}@roots.php:7-7#1", "fn () => 12;"),
            ("{closure}@roots.php:8-8", "fn () => 15;"),
            ("{closure}@roots.php:8-8#1", "fn () => 14;"),
            ("{closure}@roots.php:9-9", "fn () => 17;"),
            ("{closure}@roots.php:9-9#1", "fn () => 16)"),
            ("{closure}@roots.php:10-10", "function () { [$d"),
            ("{closure}@roots.php:10-10#1", "fn () => 19]"),
            ("{closure}@roots.php:10-10#2", "fn () => 18)"),
            ("{closure}@roots.php:11-11", "fn () => [fn () => 20"),
            ("{closure}@roots.php:11-11#1", "fn () => 20,"),
            (
                "{closure}@roots.php:11-11#2",
                "function () { return fn () => 21",
            ),
            ("{closure}@roots.php:11-11#3", "fn () => 21;"),
        ] {
            let found = text_at(&source, function(&file, key));
            assert!(
                found.starts_with(text),
                "{key} is the closure tests/phpt/keys/roots.phpt runs as it: expected `{text}`, \
                 found `{found}`"
            );
        }
        let closures = file
            .functions()
            .iter()
            .filter(|function| return matches!(function.key(), FunctionKey::Closure { .. }))
            .count();
        assert_eq!(closures, 24, "every closure of the fixture is keyed once");
    }

    #[test]
    fn closures_in_constant_expressions_rank_after_the_closures_compiled_with_the_file() {
        let (source, file) = keys_fixture("deferred.php");
        for (key, text) in [
            ("{closure}@deferred.php:2-2", "fn () => 'compiled'"),
            (
                "{closure}@deferred.php:2-2#1",
                "static function () { return 'deferred'; }",
            ),
        ] {
            let found = text_at(&source, function(&file, key));
            assert!(
                found.starts_with(text),
                "{key} is the closure tests/phpt/keys/deferred.phpt runs as it: expected \
                 `{text}`, found `{found}`"
            );
        }
    }

    #[test]
    fn multibyte_and_heredoc_text_keeps_byte_columns() {
        let file = parse("columns");
        let columns = function(&file, "columns");
        let found = locate(
            columns,
            &[
                outcome(0, EdgeKind::CoalesceValue, 6),
                outcome(1, EdgeKind::CoalesceValue, 10),
                outcome(2, EdgeKind::CoalesceValue, 10),
                outcome(3, EdgeKind::CoalesceValue, 11),
            ],
        );
        let located: Vec<String> = found
            .iter()
            .map(|result| return spans(result.unwrap()).0)
            .collect();
        assert_eq!(
            located,
            vec!["6:15-6:26", "10:21-10:31", "10:36-10:45", "11:12-11:37"],
            "columns count bytes after heredocs, multibyte strings and the pipe operator"
        );
    }

    #[test]
    fn parse_failures_name_the_file_and_position() {
        let error =
            SourceFile::parse("broken.php".parse().unwrap(), b"<?php\nif ($a {\n").unwrap_err();
        assert_eq!(
            error.path().as_str(),
            "broken.php",
            "the error names the file"
        );
        let SyntaxErrorKind::Parse { position, .. } = error.kind() else {
            panic!("expected a parse error, got {error}");
        };
        assert_eq!(position.line().get(), 2, "the error names the line");
    }

    #[test]
    fn names_that_are_not_utf8_are_keyed_in_the_canonical_encoding() {
        let source = b"<?php\nnamespace Caf\xe9;\nfunction \xe9t\xe9() {}\nclass Ma\xefs {\n    public function r\xe9sum\xe9() {}\n    public int $\xe9 { get => 1; }\n}\n$f = fn () => 1;\n";
        let path = FilePath::from_bytes(b"/srv/\xe9%.php").unwrap();
        let file = SourceFile::parse(path, source).unwrap();
        let keys: Vec<String> = file
            .functions()
            .iter()
            .map(|function| return function.key().to_string())
            .collect();
        assert_eq!(
            keys,
            [
                "{main}@/srv/%E9%25.php",
                "Caf%E9\\%E9t%E9",
                "Caf%E9\\Ma%EFs::r%E9sum%E9",
                "Caf%E9\\Ma%EFs::$%E9::get",
                "{closure}@/srv/%E9%25.php:8-8",
            ],
            "every name keeps its bytes"
        );
    }

    #[test]
    fn unknown_property_hooks_are_rejected() {
        let source = b"<?php\nclass A {\n    public int $x {\n        reset => 1;\n    }\n}\n";
        let result = SourceFile::parse("hook.php".parse().unwrap(), source);
        if let Err(error) = result {
            assert!(
                matches!(
                    error.kind(),
                    SyntaxErrorKind::UnknownPropertyHook { .. } | SyntaxErrorKind::Parse { .. }
                ),
                "unexpected error {error}"
            );
            return;
        }
        panic!("a hook named `reset` must not be keyed");
    }

    fn golden_paths() -> Vec<PathBuf> {
        let directory =
            Path::new(env!("CARGO_MANIFEST_DIR")).join("../opcov-core/tests/golden/cfg");
        let mut paths: Vec<PathBuf> = fs::read_dir(&directory)
            .unwrap()
            .map(|entry| return entry.unwrap().path())
            .filter(|path| {
                return path
                    .extension()
                    .is_some_and(|extension| return extension == "json");
            })
            .collect();
        paths.sort();
        return paths;
    }

    const fn compatible(edge: EdgeKind, construct: ConstructKind) -> bool {
        return match edge {
            EdgeKind::IfTrue | EdgeKind::IfFalse => matches!(
                construct,
                ConstructKind::Branch(BranchKind::If | BranchKind::ElseIf | BranchKind::Ternary)
                    | ConstructKind::Switch
            ),
            EdgeKind::ShortCircuit | EdgeKind::Evaluate => matches!(
                construct,
                ConstructKind::Branch(
                    BranchKind::And
                        | BranchKind::Or
                        | BranchKind::LogicalAnd
                        | BranchKind::LogicalOr
                        | BranchKind::Isset
                )
            ),
            EdgeKind::CoalesceValue | EdgeKind::CoalesceFallback => matches!(
                construct,
                ConstructKind::Branch(BranchKind::Coalesce | BranchKind::CoalesceAssign)
            ),
            EdgeKind::TernaryValue | EdgeKind::TernaryFallback => {
                matches!(construct, ConstructKind::Branch(BranchKind::ShortTernary))
            }
            EdgeKind::NullsafeNull | EdgeKind::NullsafeValue => matches!(
                construct,
                ConstructKind::Branch(
                    BranchKind::NullsafeProperty | BranchKind::NullsafeMethodCall
                )
            ),
            EdgeKind::MatchArm(_) | EdgeKind::MatchNoArm => {
                matches!(construct, ConstructKind::Match | ConstructKind::Switch)
            }
            EdgeKind::SwitchCase(_) | EdgeKind::SwitchDefault => {
                matches!(construct, ConstructKind::Switch)
            }
            EdgeKind::LoopEnter | EdgeKind::LoopSkip | EdgeKind::LoopBack | EdgeKind::LoopExit => {
                matches!(construct, ConstructKind::Loop(_))
            }
            EdgeKind::Catch => matches!(construct, ConstructKind::Catch),
            EdgeKind::Finally | EdgeKind::FinallyException => {
                matches!(construct, ConstructKind::Finally)
            }
            EdgeKind::Flow | EdgeKind::Engine | EdgeKind::Jump => false,
        };
    }

    fn expected_loops(name: &str) -> Vec<LoopKind> {
        return match name {
            "do_while" => vec![LoopKind::DoWhile],
            "for" | "for_try_catch" => vec![LoopKind::For],
            "nested_loops_break" | "break_continue_n" => {
                vec![LoopKind::Foreach, LoopKind::While]
            }
            "nested_loops_try_catch" => vec![LoopKind::Foreach, LoopKind::For],
            "foreach"
            | "foreach_by_ref"
            | "generator"
            | "foreach_iterator"
            | "foreach_generator"
            | "foreach_try_catch_finally" => vec![LoopKind::Foreach],
            "while" | "while_try_catch" | "while_true_try_catch" => vec![LoopKind::While],
            _ => Vec::new(),
        };
    }

    #[test]
    fn every_outcome_of_the_cfg_goldens_carries_a_construct_and_span() {
        let paths = golden_paths();
        assert!(!paths.is_empty(), "the CFG goldens are present");
        for path in paths {
            let golden: serde_json::Value =
                serde_json::from_str(&fs::read_to_string(&path).unwrap()).unwrap();
            let file_name = path.file_name().unwrap().to_str().unwrap();
            let name = file_name.split('.').next().unwrap().to_owned();
            let source = golden["source"].as_str().unwrap();
            let file_path = golden["input"]["file"].as_str().unwrap();
            let analysis: Analysis = serde_json::from_value(golden["expected"].clone()).unwrap();
            let file = SourceFile::parse(file_path.parse().unwrap(), source.as_bytes()).unwrap();
            let cfg = &analysis.function;
            let function = file.function(cfg.key()).unwrap();
            let outcomes = outcome_refs(cfg);
            let matching = function.match_outcomes(&outcomes);
            for matched in matching.outcomes() {
                let location = matched.location.unwrap_or_else(|reason| {
                    panic!("{name}: {:?} unmatched: {reason}", matched.outcome)
                });
                assert!(
                    compatible(matched.outcome.kind, location.construct),
                    "{name}: {:?} matched a {:?}",
                    matched.outcome,
                    location.construct
                );
                assert!(
                    location.span.contains_line(matched.outcome.line),
                    "{name}: {:?} lies outside {}",
                    matched.outcome,
                    location.span
                );
            }
            let plan = Plan::of(cfg);
            let loops: Vec<LoopKind> = plan
                .loops()
                .iter()
                .map(|planned| return matching.loop_kind(&plan, planned).unwrap())
                .collect();
            assert_eq!(loops, expected_loops(&name), "{name}: loop kinds");
        }
    }

    #[test]
    fn a_declaration_line_is_the_first_line_after_any_attributes() {
        let source = br"<?php
#[Route('/a')]
#[IsGranted('ROLE_A')]
function helper(): void {}

final class Handler
{
    #[Get('/b')]
    #[Response]
    private function list(): void {}

    public function closure(): callable
    {
        return #[Pure]
            #[Count] function (): void {};
    }
}
";
        let file = SourceFile::parse("attributes.php".parse().unwrap(), source).unwrap();
        let span = |key: &str| return function(&file, key).span();
        let declaration = |key: &str| return function(&file, key).declaration();
        assert_eq!(
            span("helper").start().line(),
            line(2),
            "the span starts at the first attribute"
        );
        assert_eq!(
            declaration("helper"),
            line(4),
            "the declaration starts at `function`"
        );
        assert_eq!(
            span("Handler::list").start().line(),
            line(8),
            "the method's span starts at the first attribute"
        );
        assert_eq!(
            declaration("Handler::list"),
            line(10),
            "the method's declaration starts at its modifier"
        );
        let closure = file
            .functions()
            .iter()
            .find(|function| return matches!(function.key(), FunctionKey::Closure { .. }))
            .unwrap();
        assert_eq!(
            closure.declaration(),
            line(15),
            "the closure's declaration starts at `function`, not its attribute"
        );
        assert_eq!(
            closure.span().start().line(),
            line(14),
            "the closure's span still carries its attribute"
        );
    }
}
