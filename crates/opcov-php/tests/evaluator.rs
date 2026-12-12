#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod evaluator {
    use opcov_php::{Index, Project, Request, Resolution};

    use crate::fixture::fixture_copy;

    const EVENTS: (&str, &str) = (
        "app/Flow/Events.php",
        "<?php

namespace App\\Flow;

class First
{
}

class Second
{
}

class Third
{
}

final class Audit
{
    public function handle(object $event): void {}
}

final class Creates
{
    public function first(): void { new First(); }
    public function second(): void { new Second(); }
    public function third(): void { new Third(); }
}
",
    );

    const PROVIDERS: (&str, &str) = (
        "bootstrap/providers.php",
        "<?php

return [
    App\\Providers\\AppServiceProvider::class,
    App\\Flow\\Wiring::class,
];
",
    );

    fn heard(name: &str, body: &str) -> Vec<u32> {
        let wiring = format!(
            "<?php

namespace App\\Flow;

use Illuminate\\Foundation\\Support\\Providers\\EventServiceProvider;
use Illuminate\\Support\\Facades\\Event;

final class Wiring extends EventServiceProvider
{{
{body}
}}
"
        );
        let root = fixture_copy("project", name);
        for (path, source) in [EVENTS, PROVIDERS, ("app/Flow/Wiring.php", wiring.as_str())] {
            let path = root.join(path);
            std::fs::create_dir_all(path.parent().unwrap()).unwrap();
            std::fs::write(path, source).unwrap();
        }
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        let request = Request {
            targets: vec!["method App\\Flow\\Audit::handle".parse().unwrap()],
            within: vec!["app/Flow/Events.php".to_owned()],
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .filter(|found| return found.resolution == Resolution::Typed)
            .map(|found| return found.line)
            .collect();
    }

    const FIRST: u32 = 24;
    const SECOND: u32 = 25;
    const THIRD: u32 = 26;

    #[test]
    fn a_reassignment_replaces_the_earlier_value() {
        assert_eq!(
            heard(
                "evaluator-reassignment",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [First::class];
        $events = [Second::class];
        Event::listen($events, Audit::class);
    }",
            ),
            [SECOND],
            "only the value assigned last reaches the call after it"
        );
    }

    #[test]
    fn a_self_referential_merge_in_straight_line_code_keeps_both_values() {
        assert_eq!(
            heard(
                "evaluator-merge",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [First::class];
        $events = array_merge($events, [Second::class]);
        Event::listen($events, Audit::class);
    }",
            ),
            [FIRST, SECOND],
            "the merge reads the value before it and replaces it with the merged array"
        );
    }

    #[test]
    fn branches_join_where_they_merge() {
        assert_eq!(
            heard(
                "evaluator-branch",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [First::class];
        if (app()->isLocal()) {
            $events = array_merge($events, [Second::class]);
        } else {
            $events = [Third::class];
        }
        Event::listen($events, Audit::class);
    }",
            ),
            [FIRST, SECOND, THIRD],
            "each arm starts from the value before the if, and the call after it sees every arm's result"
        );
        assert_eq!(
            heard(
                "evaluator-branch-replaced",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [First::class];
        if (app()->isLocal()) {
            $events = [Second::class];
        } else {
            $events = [Third::class];
        }
        Event::listen($events, Audit::class);
    }",
            ),
            [SECOND, THIRD],
            "an if with an else replaces the earlier value on every path"
        );
    }

    #[test]
    fn a_self_referential_update_in_a_loop_settles() {
        assert_eq!(
            heard(
                "evaluator-loop",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [];
        foreach ([First::class, Second::class] as $event) {
            $events = array_merge($events, [$event]);
        }
        Event::listen($events, Audit::class);
    }",
            ),
            [FIRST, SECOND],
            "the loop body runs until the merged array stops growing"
        );
        assert_eq!(
            heard(
                "evaluator-loop-property",
                "    protected $listen = [];

    public function register(): void
    {
        parent::register();
        foreach ([Second::class, Third::class] as $event) {
            $this->listen[$event][] = Audit::class;
        }
    }",
            ),
            [SECOND, THIRD],
            "an element appended to a property in a loop keeps every iteration's element"
        );
    }

    #[test]
    fn a_listen_property_reassigned_in_register_replaces_its_default() {
        assert_eq!(
            heard(
                "evaluator-listen-reassigned",
                "    protected $listen = [First::class => [Audit::class]];

    public function register(): void
    {
        parent::register();
        $this->listen = [Second::class => [Audit::class]];
    }",
            ),
            [SECOND],
            "register() runs before the booting callback reads $listen, so the reassignment replaces the default"
        );
    }

    #[test]
    fn a_return_or_throw_leaves_its_branch_out_of_the_code_after_it() {
        assert_eq!(
            heard(
                "evaluator-return",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [First::class];
        if (app()->isLocal()) {
            $events = [Second::class];
            return;
        }
        if (app()->runningUnitTests()) {
            $events = [Third::class];
            throw new \\RuntimeException();
        }
        Event::listen($events, Audit::class);
    }",
            ),
            [FIRST],
            "the values assigned before a return or a throw never reach the call after the if"
        );
    }

    #[test]
    fn every_return_of_a_helper_joins_into_its_result() {
        assert_eq!(
            heard(
                "evaluator-returns",
                "    protected $listen = [];

    public function boot(): void
    {
        Event::listen($this->events(), Audit::class);
    }

    private function events(): array
    {
        if (app()->isLocal()) {
            return [First::class];
        }
        return [Second::class];
    }",
            ),
            [FIRST, SECOND],
            "an early return and the last return are both results of the call"
        );
    }

    #[test]
    fn break_and_continue_leave_to_their_loop() {
        assert_eq!(
            heard(
                "evaluator-break",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [First::class];
        foreach ([1] as $outer) {
            foreach ([2] as $inner) {
                $events = [Second::class];
                break 2;
            }
            $events = [Third::class];
        }
        Event::listen($events, Audit::class);
    }",
            ),
            [SECOND],
            "break 2 leaves both loops, so the code after the inner loop never runs; a loop over a non-empty array \
             always runs, so the value before it is gone"
        );
        assert_eq!(
            heard(
                "evaluator-continue",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [];
        foreach ([First::class] as $event) {
            $events = [$event];
            continue;
            $events = [Third::class];
        }
        Event::listen($events, Audit::class);
    }",
            ),
            [FIRST],
            "continue goes back to the loop head, so the code after it in the body never runs"
        );
    }

    #[test]
    fn writes_inside_one_expression_follow_php_order() {
        assert_eq!(
            heard(
                "evaluator-nested",
                "    protected $listen = [];

    public function boot(): void
    {
        $events = [First::class];
        if ($events = [Second::class]) {
            Event::listen(($chosen = $events) ? $chosen : [], Audit::class);
        }
    }",
            ),
            [SECOND],
            "an assignment in a condition and one nested in an argument happen before the code that reads them"
        );
        assert_eq!(
            heard(
                "evaluator-swap",
                "    protected $listen = [];

    public function boot(): void
    {
        [$first, $second] = [[First::class], [Second::class]];
        [$first, $second] = [$second, $first];
        Event::listen($first, Audit::class);
    }",
            ),
            [SECOND],
            "a list() assignment reads its whole right side before it assigns any target"
        );
    }

    #[test]
    fn a_helper_sees_and_returns_the_property_state_at_its_call() {
        assert_eq!(
            heard(
                "evaluator-helper-state",
                "    protected $listen = [First::class => [Audit::class]];

    public function register(): void
    {
        parent::register();
        $this->listen = [];
        $this->shipping();
        $this->listen[Third::class] = $this->listen[Second::class];
    }

    private function shipping(): void
    {
        $this->listen[Second::class] = [Audit::class];
    }",
            ),
            [SECOND, THIRD],
            "the helper starts from the emptied $listen and its write is what register() reads after the call"
        );
    }
}
