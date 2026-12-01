#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
#[path = "support/conventions.rs"]
mod conventions;

#[cfg(test)]
mod implicit {
    use opcov_php::{Index, Project, Request, Resolution, Unknown};

    use crate::fixture::project_copy;

    const SUBJECTS: (&str, &str) = (
        "app/Implicit/Subjects.php",
        "<?php

namespace App\\Implicit;

final class Bag implements \\ArrayAccess
{
    public function offsetExists(mixed $offset): bool
    {
        return false;
    }

    public function offsetGet(mixed $offset): mixed
    {
        return null;
    }

    public function offsetSet(mixed $offset, mixed $value): void
    {
    }

    public function offsetUnset(mixed $offset): void
    {
    }
}

final class Cursor implements \\Iterator
{
    public function current(): mixed
    {
        return null;
    }

    public function key(): mixed
    {
        return null;
    }

    public function next(): void
    {
    }

    public function rewind(): void
    {
    }

    public function valid(): bool
    {
        return false;
    }
}

final class Items implements \\IteratorAggregate, \\Countable
{
    public function getIterator(): Cursor
    {
        return new Cursor();
    }

    public function count(): int
    {
        return 0;
    }

    public function next(): void
    {
    }
}

class Resource
{
    public function __clone()
    {
    }

    public function __destruct()
    {
    }

    public function __serialize(): array
    {
        return [];
    }

    public function __unserialize(array $data): void
    {
    }

    public function __sleep(): array
    {
        return [];
    }

    public function __wakeup(): void
    {
    }

    public static function __set_state(array $properties): object
    {
        return new self();
    }

    public function __debugInfo(): array
    {
        return [];
    }
}

final class Legacy
{
    public function __sleep(): array
    {
        return [];
    }

    public function __wakeup(): void
    {
    }
}

final class Money implements \\Stringable
{
    public function __toString(): string
    {
        return '';
    }
}

class Base
{
    public static function base(): void
    {
    }
}

function helper(): void
{
}
",
    );

    fn index(name: &str, files: &[(&str, &str)]) -> Index {
        let root = project_copy(name);
        for (path, source) in files.iter().chain([&SUBJECTS]) {
            let path = root.join(path);
            std::fs::create_dir_all(path.parent().unwrap()).unwrap();
            std::fs::write(path, source).unwrap();
        }
        return Index::build(&Project::open(&root).unwrap()).unwrap();
    }

    fn uses(index: &Index, targets: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec!["app/Implicit/Uses".to_owned()],
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return (
                    format!("{}:{} {}", found.path, found.line, found.target),
                    found.resolution,
                );
            })
            .collect();
    }

    fn typed(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Typed);
    }

    fn unknown_receiver(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Unresolved(Unknown::Receiver));
    }

    #[test]
    fn subscripting_an_array_access_object_calls_its_offset_methods() {
        let index = index(
            "implicit-offsets",
            &[(
                "app/Implicit/Uses/Offsets.php",
                "<?php

namespace App\\Implicit\\Uses;

use App\\Implicit\\Bag;

final class Offsets
{
    public function run(Bag $bag, array $plain, $untyped): void
    {
        $read = $bag['a'];
        $bag['a'] = 1;
        $bag[] = 2;
        isset($bag['a']);
        $fallback = $bag['a'] ?? 3;
        empty($bag['a']);
        unset($bag['a']);
        $bag['a'] .= 'x';
        [$first, $second] = $bag;
        $plain['a'] = $plain['b'];
        $loose = $untyped['a'];
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Implicit\\Bag::offsetGet",
                    "method App\\Implicit\\Bag::offsetSet",
                    "method App\\Implicit\\Bag::offsetExists",
                    "method App\\Implicit\\Bag::offsetUnset",
                ]
            ),
            [
                typed("app/Implicit/Uses/Offsets.php:11 method App\\Implicit\\Bag::offsetGet"),
                typed("app/Implicit/Uses/Offsets.php:12 method App\\Implicit\\Bag::offsetSet"),
                typed("app/Implicit/Uses/Offsets.php:13 method App\\Implicit\\Bag::offsetSet"),
                typed("app/Implicit/Uses/Offsets.php:14 method App\\Implicit\\Bag::offsetExists"),
                typed("app/Implicit/Uses/Offsets.php:15 method App\\Implicit\\Bag::offsetExists"),
                typed("app/Implicit/Uses/Offsets.php:15 method App\\Implicit\\Bag::offsetGet"),
                typed("app/Implicit/Uses/Offsets.php:16 method App\\Implicit\\Bag::offsetExists"),
                typed("app/Implicit/Uses/Offsets.php:16 method App\\Implicit\\Bag::offsetGet"),
                typed("app/Implicit/Uses/Offsets.php:17 method App\\Implicit\\Bag::offsetUnset"),
                typed("app/Implicit/Uses/Offsets.php:18 method App\\Implicit\\Bag::offsetGet"),
                typed("app/Implicit/Uses/Offsets.php:18 method App\\Implicit\\Bag::offsetSet"),
                typed("app/Implicit/Uses/Offsets.php:19 method App\\Implicit\\Bag::offsetGet"),
                unknown_receiver(
                    "app/Implicit/Uses/Offsets.php:21 method App\\Implicit\\Bag::offsetGet"
                ),
            ],
            "a read, a write, an append, isset, ??, empty, unset, a compound assignment and list() destructuring \
             reach the offset methods PHP calls for each; a plain array reaches none and an untyped value may be \
             any ArrayAccess"
        );
    }

    #[test]
    fn iterating_an_object_calls_its_iterator_methods() {
        let index = index(
            "implicit-iteration",
            &[(
                "app/Implicit/Uses/Iterates.php",
                "<?php

namespace App\\Implicit\\Uses;

use App\\Implicit\\Cursor;
use App\\Implicit\\Items;

final class Iterates
{
    public function run(Items $items, Cursor $cursor): \\Generator
    {
        foreach ($items as $item) {
        }
        foreach ($cursor as $key => $value) {
        }
        iterator_to_array($cursor, false);
        iterator_count($cursor);
        $this->spread(...$cursor);
        yield from $cursor;
    }

    private function spread(mixed ...$values): void
    {
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Implicit\\Items::getIterator",
                    "method App\\Implicit\\Items::next",
                    "method App\\Implicit\\Cursor::current",
                    "method App\\Implicit\\Cursor::key",
                    "method App\\Implicit\\Cursor::next",
                ]
            ),
            [
                typed("app/Implicit/Uses/Iterates.php:12 method App\\Implicit\\Cursor::current"),
                typed("app/Implicit/Uses/Iterates.php:12 method App\\Implicit\\Cursor::next"),
                typed("app/Implicit/Uses/Iterates.php:12 method App\\Implicit\\Items::getIterator"),
                typed("app/Implicit/Uses/Iterates.php:14 method App\\Implicit\\Cursor::current"),
                typed("app/Implicit/Uses/Iterates.php:14 method App\\Implicit\\Cursor::key"),
                typed("app/Implicit/Uses/Iterates.php:14 method App\\Implicit\\Cursor::next"),
                typed("app/Implicit/Uses/Iterates.php:16 method App\\Implicit\\Cursor::current"),
                typed("app/Implicit/Uses/Iterates.php:16 method App\\Implicit\\Cursor::next"),
                typed("app/Implicit/Uses/Iterates.php:17 method App\\Implicit\\Cursor::next"),
                typed("app/Implicit/Uses/Iterates.php:18 method App\\Implicit\\Cursor::current"),
                typed("app/Implicit/Uses/Iterates.php:18 method App\\Implicit\\Cursor::key"),
                typed("app/Implicit/Uses/Iterates.php:18 method App\\Implicit\\Cursor::next"),
                typed("app/Implicit/Uses/Iterates.php:19 method App\\Implicit\\Cursor::current"),
                typed("app/Implicit/Uses/Iterates.php:19 method App\\Implicit\\Cursor::key"),
                typed("app/Implicit/Uses/Iterates.php:19 method App\\Implicit\\Cursor::next"),
            ],
            "foreach over an IteratorAggregate calls getIterator and then the returned iterator, never the aggregate's \
             own next(); key() runs only where a key is taken; iterator_count only advances; spread and yield from \
             take keys and values"
        );
    }

    #[test]
    fn counting_cloning_creating_and_serializing_call_their_magic_methods() {
        let index = index(
            "implicit-lifecycle",
            &[(
                "app/Implicit/Uses/Lifecycle.php",
                "<?php

namespace App\\Implicit\\Uses;

use App\\Implicit\\Items;
use App\\Implicit\\Legacy;
use App\\Implicit\\Resource;

final class Lifecycle
{
    public function run(Items $items, Resource $resource, Legacy $legacy, string $data): void
    {
        count($items);
        sizeof($items);
        $copy = clone $resource;
        $made = new Resource();
        serialize([$resource, $legacy]);
        unserialize($data, ['allowed_classes' => [Legacy::class]]);
        unserialize($data);
        var_export($resource);
        var_dump($items, $resource);
        print_r($resource);
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Implicit\\Items::count",
                    "method App\\Implicit\\Resource::__clone",
                    "method App\\Implicit\\Resource::__destruct",
                    "method App\\Implicit\\Resource::__serialize",
                    "method App\\Implicit\\Resource::__sleep",
                    "method App\\Implicit\\Resource::__unserialize",
                    "method App\\Implicit\\Legacy::__sleep",
                    "method App\\Implicit\\Legacy::__wakeup",
                    "method App\\Implicit\\Resource::__set_state",
                    "method App\\Implicit\\Resource::__debugInfo",
                ]
            ),
            [
                typed("app/Implicit/Uses/Lifecycle.php:13 method App\\Implicit\\Items::count"),
                typed("app/Implicit/Uses/Lifecycle.php:14 method App\\Implicit\\Items::count"),
                typed("app/Implicit/Uses/Lifecycle.php:15 method App\\Implicit\\Resource::__clone"),
                typed(
                    "app/Implicit/Uses/Lifecycle.php:15 method App\\Implicit\\Resource::__destruct"
                ),
                typed(
                    "app/Implicit/Uses/Lifecycle.php:16 method App\\Implicit\\Resource::__destruct"
                ),
                typed("app/Implicit/Uses/Lifecycle.php:17 method App\\Implicit\\Legacy::__sleep"),
                typed(
                    "app/Implicit/Uses/Lifecycle.php:17 method App\\Implicit\\Resource::__serialize"
                ),
                unknown_receiver(
                    "app/Implicit/Uses/Lifecycle.php:17 method App\\Implicit\\Resource::__sleep"
                ),
                typed("app/Implicit/Uses/Lifecycle.php:18 method App\\Implicit\\Legacy::__wakeup"),
                unknown_receiver(
                    "app/Implicit/Uses/Lifecycle.php:19 method App\\Implicit\\Legacy::__wakeup"
                ),
                unknown_receiver(
                    "app/Implicit/Uses/Lifecycle.php:19 method App\\Implicit\\Resource::__destruct"
                ),
                unknown_receiver(
                    "app/Implicit/Uses/Lifecycle.php:19 method App\\Implicit\\Resource::__unserialize"
                ),
                typed(
                    "app/Implicit/Uses/Lifecycle.php:20 method App\\Implicit\\Resource::__set_state"
                ),
                typed(
                    "app/Implicit/Uses/Lifecycle.php:21 method App\\Implicit\\Resource::__debugInfo"
                ),
                typed(
                    "app/Implicit/Uses/Lifecycle.php:22 method App\\Implicit\\Resource::__debugInfo"
                ),
            ],
            "count and sizeof call Countable::count; clone runs __clone and the copy's __destruct; new runs the \
             destructor; serialize prefers __serialize over __sleep inside arrays, and the untyped array \
             __serialize returns may hold any object, which serializes through __sleep by name; unserialize \
             creates only the \
             allowed classes, and without options any class; var_export names __set_state; var_dump and print_r \
             call __debugInfo"
        );
    }

    #[test]
    fn an_object_given_where_a_string_is_declared_is_converted_outside_strict_mode() {
        let index = index(
            "implicit-coercion",
            &[
                (
                    "app/Implicit/Uses/Coerces.php",
                    "<?php

namespace App\\Implicit\\Uses;

use App\\Implicit\\Money;

final class Coerces
{
    private string $label = '';

    public function run(Money $money, $untyped): string
    {
        strlen($money);
        $this->text($money);
        $this->stringable($money);
        $this->label = $money;
        $this->anything($money);
        $this->text($untyped);
        return $money;
    }

    private function text(string $text): void
    {
    }

    private function stringable(\\Stringable|string $text): void
    {
    }

    private function anything(mixed $value): void
    {
    }
}
",
                ),
                (
                    "app/Implicit/Uses/Strict.php",
                    "<?php

declare(strict_types=1);

namespace App\\Implicit\\Uses;

use App\\Implicit\\Money;

final class Strict
{
    private function run(Money $money): string
    {
        strlen($money);
        return $money;
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(&index, &["method App\\Implicit\\Money::__toString"]),
            [
                typed("app/Implicit/Uses/Coerces.php:13 method App\\Implicit\\Money::__toString"),
                typed("app/Implicit/Uses/Coerces.php:14 method App\\Implicit\\Money::__toString"),
                typed("app/Implicit/Uses/Coerces.php:16 method App\\Implicit\\Money::__toString"),
                unknown_receiver(
                    "app/Implicit/Uses/Coerces.php:18 method App\\Implicit\\Money::__toString"
                ),
                typed("app/Implicit/Uses/Coerces.php:19 method App\\Implicit\\Money::__toString"),
            ],
            "a string parameter of a PHP or user function, a string property and a string return convert the \
             object; Stringable accepts it as is and mixed takes anything; an untyped value may be any stringable \
             object; strict_types=1 converts nothing"
        );
    }

    #[test]
    fn relative_string_callables_and_callable_defaults_name_their_methods() {
        let index = index(
            "implicit-relative",
            &[(
                "app/Implicit/Uses/Relative.php",
                "<?php

namespace App\\Implicit\\Uses;

use App\\Implicit\\Base;

final class Relative extends Base
{
    public function run(): void
    {
        call_user_func('self::own');
        call_user_func('parent::base');
        call_user_func(['parent', 'base']);
        call_user_func([self::class, 'own']);
    }

    public static function own(): void
    {
    }

    public function defaults(array|callable $handler = [self::class, 'own'], array $list = [self::class, 'own']): void
    {
    }

    /** @param callable $handler */
    public function documented($handler = 'App\\Implicit\\helper'): void
    {
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Implicit\\Uses\\Relative::own",
                    "method App\\Implicit\\Base::base",
                    "function App\\Implicit\\helper",
                ]
            ),
            [
                typed(
                    "app/Implicit/Uses/Relative.php:11 method App\\Implicit\\Uses\\Relative::own"
                ),
                typed("app/Implicit/Uses/Relative.php:12 method App\\Implicit\\Base::base"),
                typed("app/Implicit/Uses/Relative.php:13 method App\\Implicit\\Base::base"),
                typed(
                    "app/Implicit/Uses/Relative.php:14 method App\\Implicit\\Uses\\Relative::own"
                ),
                typed(
                    "app/Implicit/Uses/Relative.php:21 method App\\Implicit\\Uses\\Relative::own"
                ),
                typed("app/Implicit/Uses/Relative.php:26 function App\\Implicit\\helper"),
            ],
            "'self::m', 'parent::m' and ['parent', 'm'] resolve against the calling class; a default value of a \
             parameter typed or documented callable is a callable, one typed array is not"
        );
    }
}

#[cfg(test)]
mod laravel {
    use opcov_php::{Index, Project, Request, Resolution};

    use crate::conventions::conventions_copy;

    const HANDLERS: (&str, &str) = (
        "app/Implicit/Handlers.php",
        "<?php

namespace App\\Implicit\\Handlers;

use Illuminate\\Contracts\\Support\\Arrayable;
use Illuminate\\Contracts\\Support\\Renderable;
use Illuminate\\Database\\Eloquent\\Model;

final class Show
{
    public function __invoke(): void
    {
    }
}

final class Binder
{
    public function bind(string $value): mixed
    {
        return null;
    }
}

final class Task
{
    public function __invoke(): void
    {
    }

    public function perform(): void
    {
    }
}

final class Policy
{
    public function __invoke(): bool
    {
        return true;
    }
}

final class Rule
{
    public function validate(): bool
    {
        return true;
    }

    public function swap(): string
    {
        return '';
    }
}

final class Composer
{
    public function compose(): void
    {
    }
}

final class Step
{
    public function handle(mixed $passable, \\Closure $next): mixed
    {
        return $next($passable);
    }

    public function process(mixed $passable, \\Closure $next): mixed
    {
        return $next($passable);
    }

    public function __invoke(mixed $passable, \\Closure $next): mixed
    {
        return $next($passable);
    }
}

final class Stage
{
    public function __invoke(mixed $passable, \\Closure $next): mixed
    {
        return $next($passable);
    }
}

final class Handler
{
    public function handle(object $command): void
    {
    }
}

final class User extends Model
{
    public function toArray()
    {
        return parent::toArray();
    }
}

final class Report implements Arrayable
{
    public function toArray()
    {
        return [];
    }
}

final class Page implements Renderable
{
    public function render()
    {
        return '';
    }
}

final class Wallet implements \\JsonSerializable
{
    public function jsonSerialize(): mixed
    {
        return [];
    }
}

final class Money
{
    public function __toString(): string
    {
        return '';
    }
}
",
    );

    fn index(name: &str, file: (&str, &str)) -> Index {
        let root = conventions_copy(name, &[HANDLERS, file]);
        return Index::build(&Project::open(&root).unwrap()).unwrap();
    }

    fn uses(index: &Index, targets: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec!["app/Implicit/Uses".to_owned()],
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return (
                    format!("{}:{} {}", found.path, found.line, found.target),
                    found.resolution,
                );
            })
            .collect();
    }

    fn typed(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Typed);
    }

    const REGISTERS: (&str, &str) = (
        "app/Implicit/Uses/Registers.php",
        "<?php

namespace App\\Implicit\\Uses;

use App\\Implicit\\Handlers\\{Binder, Composer, Handler, Policy, Rule, Show, Step, Task};
use Illuminate\\Auth\\Access\\Gate;
use Illuminate\\Bus\\Dispatcher;
use Illuminate\\Console\\Scheduling\\Schedule;
use Illuminate\\Container\\Container;
use Illuminate\\Pipeline\\Pipeline;
use Illuminate\\Routing\\Router;
use Illuminate\\Validation\\Factory;
use Illuminate\\View\\Factory as Views;

final class Registers
{
    public function run(Router $router, Container $container, Schedule $schedule, Gate $gate, Factory $validator, Views $views, Pipeline $pipeline, Dispatcher $bus): void
    {
        $router->get('/show', Show::class);
        $router->match(['GET'], '/uses', ['uses' => Show::class, 'as' => 'show']);
        $router->bind('thing', Binder::class);
        $container->call(Task::class);
        $container->call(Task::class, [], 'perform');
        $container->call('App\\Implicit\\Handlers\\Task@perform');
        $schedule->call(Task::class);
        $gate->define('edit', Policy::class);
        $validator->extend('rule', Rule::class);
        $validator->replacer('rule', 'App\\Implicit\\Handlers\\Rule@swap');
        $views->composer('page', Composer::class);
        $pipeline->send(1)->through([Step::class, 'App\\Implicit\\Handlers\\Stage:fast'])->then(fn (int $x): int => $x);
        $pipeline->send(1)->through([Step::class])->via('process')->then(fn (int $x): int => $x);
        $bus->pipeThrough([Step::class]);
        $bus->map([Show::class => Handler::class]);
    }
}
",
    );

    #[test]
    fn a_class_string_where_laravel_resolves_a_handler_is_a_use_of_the_method_laravel_calls() {
        let index = index("implicit-invokables", REGISTERS);
        let expected: Vec<(String, Resolution)> = [
            (19, "Show::__invoke"),
            (20, "Show::__invoke"),
            (21, "Binder::bind"),
            (22, "Task::__invoke"),
            (23, "Task::perform"),
            (24, "Task::perform"),
            (25, "Task::__invoke"),
            (26, "Policy::__invoke"),
            (27, "Rule::validate"),
            (28, "Rule::swap"),
            (29, "Composer::compose"),
            (30, "Stage::__invoke"),
            (30, "Step::handle"),
            (31, "Step::process"),
            (32, "Step::handle"),
            (33, "Handler::handle"),
        ]
        .iter()
        .map(|(line, method)| {
            return typed(&format!(
                "app/Implicit/Uses/Registers.php:{line} method App\\Implicit\\Handlers\\{method}"
            ));
        })
        .collect();
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Implicit\\Handlers\\Show::__invoke",
                    "method App\\Implicit\\Handlers\\Binder::bind",
                    "method App\\Implicit\\Handlers\\Task::__invoke",
                    "method App\\Implicit\\Handlers\\Task::perform",
                    "method App\\Implicit\\Handlers\\Policy::__invoke",
                    "method App\\Implicit\\Handlers\\Rule::validate",
                    "method App\\Implicit\\Handlers\\Rule::swap",
                    "method App\\Implicit\\Handlers\\Composer::compose",
                    "method App\\Implicit\\Handlers\\Step::handle",
                    "method App\\Implicit\\Handlers\\Step::process",
                    "method App\\Implicit\\Handlers\\Step::__invoke",
                    "method App\\Implicit\\Handlers\\Stage::__invoke",
                    "method App\\Implicit\\Handlers\\Handler::handle",
                ]
            ),
            expected,
            "a route action, a container or schedule call and a gate ability run C::__invoke; a binder, a validator \
             extension and replacer and a view composer run bind, validate, replace or the named method and compose; \
             a pipe runs the via() method, handle by default, or __invoke when the class lacks it; a mapped command \
             handler runs handle"
        );
    }

    #[test]
    fn a_value_laravel_turns_into_a_response_reaches_the_methods_that_serialize_it() {
        let index = index(
            "implicit-responses",
            (
                "app/Implicit/Uses/Responds.php",
                "<?php

namespace App\\Implicit\\Uses;

use App\\Implicit\\Handlers\\{Money, Page, Report, User, Wallet};
use Illuminate\\Http\\JsonResponse;
use Illuminate\\Routing\\ResponseFactory;
use Illuminate\\Routing\\Router;
use Illuminate\\Support\\Collection;

final class Responds
{
    /** @param Collection<int, User> $users */
    private function run(ResponseFactory $responses, Router $router, User $user, Collection $users, Report $report, Page $page, Wallet $wallet, Money $money): void
    {
        $responses->json($user);
        new JsonResponse($report);
        $responses->json(['wallet' => $wallet, 'report' => $report]);
        $responses->json($users);
        response($page);
        $responses->make($money);
        $user->toJson();
        $users->toArray();
        json_encode($users);
        $router->get('/me', fn () => $user);
    }
}
",
            ),
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Implicit\\Handlers\\User::toArray",
                    "method App\\Implicit\\Handlers\\Report::toArray",
                    "method App\\Implicit\\Handlers\\Page::render",
                    "method App\\Implicit\\Handlers\\Wallet::jsonSerialize",
                    "method App\\Implicit\\Handlers\\Money::__toString",
                ]
            ),
            [
                typed(
                    "app/Implicit/Uses/Responds.php:16 method App\\Implicit\\Handlers\\User::toArray"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:17 method App\\Implicit\\Handlers\\Report::toArray"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:18 method App\\Implicit\\Handlers\\Wallet::jsonSerialize"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:19 method App\\Implicit\\Handlers\\User::toArray"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:20 method App\\Implicit\\Handlers\\Page::render"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:21 method App\\Implicit\\Handlers\\Money::__toString"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:22 method App\\Implicit\\Handlers\\User::toArray"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:23 method App\\Implicit\\Handlers\\User::toArray"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:24 method App\\Implicit\\Handlers\\User::toArray"
                ),
                typed(
                    "app/Implicit/Uses/Responds.php:25 method App\\Implicit\\Handlers\\User::toArray"
                ),
            ],
            "JSON data runs toJson, jsonSerialize or toArray in JsonResponse::setData order and json_encodes array \
             members; a model's toJson reaches its toArray, a collection serializes its items; response content \
             renders a Renderable and converts a stringable; a route closure's model becomes a response"
        );
    }
}

#[cfg(test)]
mod gaps {
    use std::fs;
    use std::path::Path;

    use opcov_php::{Index, Project, Request, Resolution, Unknown};

    use crate::conventions::overlay;
    use crate::fixture::project_copy;

    const DUMPER: (&str, &str) = (
        "vendor/symfony/var-dumper/Resources/functions/dump.php",
        "<?php

if (!function_exists('dump')) {
    function dump(mixed ...$vars): mixed
    {
        return null;
    }
}

if (!function_exists('dd')) {
    function dd(mixed ...$vars): never
    {
        exit(1);
    }
}
",
    );

    const AUTOLOADED: (&str, &str) = (
        "vendor/composer/autoload_files.php",
        "<?php

$vendorDir = dirname(__DIR__);
$baseDir = dirname($vendorDir);

return array(
    'helpers' => $vendorDir . '/laravel/framework/src/Illuminate/helpers.php',
    'events' => $vendorDir . '/laravel/framework/src/Illuminate/Events/functions.php',
    'dumper' => $vendorDir . '/symfony/var-dumper/Resources/functions/dump.php',
);
",
    );

    const RESOURCES: [(&str, &str); 4] = [
        (
            "vendor/laravel/framework/src/Illuminate/Http/Resources/Json/JsonResource.php",
            "<?php

namespace Illuminate\\Http\\Resources\\Json;

class JsonResource implements \\JsonSerializable
{
    public $resource;

    public function __construct($resource)
    {
        $this->resource = $resource;
    }

    /**
     * @param  mixed  $resource
     * @return \\Illuminate\\Http\\Resources\\Json\\AnonymousResourceCollection
     */
    public static function collection($resource)
    {
        return new AnonymousResourceCollection($resource, static::class);
    }

    public function toArray($request)
    {
        return [];
    }

    public function jsonSerialize(): array
    {
        return [];
    }
}
",
        ),
        (
            "vendor/laravel/framework/src/Illuminate/Http/Resources/Json/ResourceCollection.php",
            "<?php

namespace Illuminate\\Http\\Resources\\Json;

class ResourceCollection extends JsonResource
{
    public $collects;
}
",
        ),
        (
            "vendor/laravel/framework/src/Illuminate/Http/Resources/Json/AnonymousResourceCollection.php",
            "<?php

namespace Illuminate\\Http\\Resources\\Json;

class AnonymousResourceCollection extends ResourceCollection
{
    /**
     * @param  mixed  $resource
     * @param  string  $collects
     */
    public function __construct($resource, $collects)
    {
        $this->collects = $collects;
        parent::__construct($resource);
    }
}
",
        ),
        (
            "vendor/laravel/framework/src/Illuminate/Http/Resources/Attributes/Collects.php",
            "<?php

namespace Illuminate\\Http\\Resources\\Attributes;

#[\\Attribute(\\Attribute::TARGET_CLASS)]
class Collects
{
    /**
     * @param  class-string<\\Illuminate\\Http\\Resources\\Json\\JsonResource>  $class
     */
    public function __construct(public string $class)
    {
    }
}
",
        ),
    ];

    const SUBJECTS: (&str, &str) = (
        "app/Gaps/Subjects.php",
        "<?php

namespace App\\Gaps;

use Illuminate\\Http\\Resources\\Attributes\\Collects;
use Illuminate\\Http\\Resources\\Json\\JsonResource;
use Illuminate\\Http\\Resources\\Json\\ResourceCollection;

class Base
{
    public const KIND = 'base';
}

final class Cell implements \\ArrayAccess
{
    public function offsetExists(mixed $offset): bool
    {
        return false;
    }

    public function offsetGet(mixed $offset): mixed
    {
        return null;
    }

    public function offsetSet(mixed $offset, mixed $value): void
    {
    }

    public function offsetUnset(mixed $offset): void
    {
    }
}

final class Inner
{
    public function __serialize(): array
    {
        return [];
    }

    public function __debugInfo(): array
    {
        return [];
    }
}

final class Outer
{
    public function __construct(private Inner $inner)
    {
    }
}

final class Money
{
    public function __toString(): string
    {
        return '';
    }
}

/**
 * @method static void label(string $text)
 */
final class Labels
{
    public static function __callStatic(string $name, array $arguments): mixed
    {
        return null;
    }
}

class UserResource extends JsonResource
{
    public function __construct($resource)
    {
        parent::__construct($resource);
    }

    public function toArray($request)
    {
        return [];
    }
}

final class UserCollection extends ResourceCollection
{
}

final class TeamResource extends JsonResource
{
    public function __construct($resource)
    {
        parent::__construct($resource);
    }

    public function toArray($request)
    {
        return [];
    }
}

#[Collects(TeamResource::class)]
final class Squad extends ResourceCollection
{
}
",
    );

    fn index(name: &str, files: &[(&str, &str)]) -> Index {
        let root = project_copy(name);
        for (path, source) in
            files
                .iter()
                .chain(&RESOURCES)
                .chain([&SUBJECTS, &DUMPER, &AUTOLOADED])
        {
            let path = root.join(path);
            fs::create_dir_all(path.parent().unwrap()).unwrap();
            fs::write(path, source).unwrap();
        }
        return Index::build(&Project::open(&root).unwrap()).unwrap();
    }

    fn uses(index: &Index, within: &str, targets: &[&str]) -> Vec<(String, Resolution)> {
        let request = Request {
            targets: targets
                .iter()
                .map(|target| return target.parse().unwrap())
                .collect(),
            within: vec![within.to_owned()],
        };
        return index
            .uses(&request)
            .uses
            .into_iter()
            .map(|found| {
                return (
                    format!("{}:{} {}", found.path, found.line, found.target),
                    found.resolution,
                );
            })
            .collect();
    }

    fn typed(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Typed);
    }

    fn unknown_receiver(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Unresolved(Unknown::Receiver));
    }

    fn unknown_name(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Unresolved(Unknown::Name));
    }

    #[test]
    fn a_dynamic_constant_name_on_a_subclass_reaches_the_inherited_constant() {
        let index = index(
            "gaps-constants",
            &[(
                "app/Gaps/Uses/Constants.php",
                "<?php

namespace App\\Gaps\\Uses;

use App\\Gaps\\Base;

final class Constants extends Base
{
    public function go(string $name): array
    {
        $dynamic = [self::{$name}, static::{$name}];
        return [self::KIND, $dynamic];
    }
}
",
            )],
        );
        assert_eq!(
            uses(&index, "app/Gaps/Uses", &["constant App\\Gaps\\Base::KIND"]),
            [
                unknown_name("app/Gaps/Uses/Constants.php:11 constant App\\Gaps\\Base::KIND"),
                typed("app/Gaps/Uses/Constants.php:12 constant App\\Gaps\\Base::KIND"),
            ],
            "self::{{$name}} and static::{{$name}} on a subclass may fetch the constant it inherits, as self::KIND does"
        );
    }

    #[test]
    fn destructuring_the_elements_of_a_loop_reads_their_offsets() {
        let index = index(
            "gaps-destructuring",
            &[(
                "app/Gaps/Uses/Rows.php",
                "<?php

namespace App\\Gaps\\Uses;

use App\\Gaps\\Cell;

final class Rows
{
    /**
     * @param list<Cell> $cells
     * @param \\ArrayIterator<int, Cell> $iterated
     * @param list<array{int, int}> $pairs
     */
    public function go(array $cells, \\ArrayIterator $iterated, array $pairs): void
    {
        foreach ($cells as [$first, $second]) {
        }
        foreach ($iterated as $key => ['name' => $name]) {
        }
        foreach ($pairs as [$left, $right]) {
        }
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                "app/Gaps/Uses",
                &["method App\\Gaps\\Cell::offsetGet"]
            ),
            [
                typed("app/Gaps/Uses/Rows.php:16 method App\\Gaps\\Cell::offsetGet"),
                typed("app/Gaps/Uses/Rows.php:18 method App\\Gaps\\Cell::offsetGet"),
            ],
            "list() of each element of an array or a Traversable of ArrayAccess objects calls offsetGet; plain arrays \
             call nothing"
        );
    }

    #[test]
    fn a_pattern_nested_in_a_pattern_reads_the_offsets_of_each_level() {
        let index = index(
            "gaps-nested-patterns",
            &[(
                "app/Gaps/Uses/Grid.php",
                "<?php

namespace App\\Gaps\\Uses;

final class Grid
{
    /**
     * @param list<list<\\App\\Gaps\\Cell>> $grid
     * @param array{key: \\App\\Gaps\\Cell} $keyed
     * @param array{0: \\App\\Gaps\\Cell, 1: int} $pair
     */
    public function go(array $grid, array $keyed, array $pair): void
    {
        foreach ($grid as [[$first], $second]) {
        }
        ['key' => [$value]] = ['key' => $keyed['key']];
        list(list($left), $right) = [$pair[0], 1];
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                "app/Gaps/Uses",
                &["method App\\Gaps\\Cell::offsetGet"]
            ),
            [
                typed("app/Gaps/Uses/Grid.php:14 method App\\Gaps\\Cell::offsetGet"),
                typed("app/Gaps/Uses/Grid.php:16 method App\\Gaps\\Cell::offsetGet"),
                typed("app/Gaps/Uses/Grid.php:17 method App\\Gaps\\Cell::offsetGet"),
            ],
            "a pattern inside a foreach target, a keyed pattern and a nested list() each destructure the value at \
             their offset, which here is an ArrayAccess object"
        );
    }

    #[test]
    fn serializing_a_resource_collection_value_resolves_the_resources_it_collects() {
        let index = index(
            "gaps-resource-values",
            &[(
                "app/Gaps/Uses/Listing.php",
                "<?php

namespace App\\Gaps\\Uses;

use App\\Gaps\\Squad;
use App\\Gaps\\UserCollection;
use Illuminate\\Http\\Resources\\Json\\AnonymousResourceCollection;

final class Listing
{
    private UserCollection $team;

    private function go(Squad $squad, AnonymousResourceCollection $anonymous): void
    {
        $this->team->toArray(null);
        json_encode($squad);
        json_encode($anonymous);
        json_encode($this->users());
    }

    /** @return AnonymousResourceCollection<\\App\\Gaps\\UserResource> */
    private function users(): AnonymousResourceCollection
    {
        return \\App\\Gaps\\UserResource::collection([]);
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                "app/Gaps/Uses",
                &[
                    "method App\\Gaps\\UserResource::toArray",
                    "method App\\Gaps\\TeamResource::toArray",
                    "method App\\Gaps\\UserResource::__construct",
                ]
            ),
            [
                typed("app/Gaps/Uses/Listing.php:15 method App\\Gaps\\UserResource::toArray"),
                typed("app/Gaps/Uses/Listing.php:16 method App\\Gaps\\TeamResource::toArray"),
                unknown_receiver(
                    "app/Gaps/Uses/Listing.php:17 method App\\Gaps\\TeamResource::toArray"
                ),
                unknown_receiver(
                    "app/Gaps/Uses/Listing.php:17 method App\\Gaps\\UserResource::toArray"
                ),
                typed("app/Gaps/Uses/Listing.php:18 method App\\Gaps\\UserResource::toArray"),
                typed("app/Gaps/Uses/Listing.php:24 method App\\Gaps\\UserResource::__construct"),
                typed("app/Gaps/Uses/Listing.php:24 method App\\Gaps\\UserResource::toArray"),
            ],
            "a property or parameter holding a collection named after its resource or marked #[Collects] resolves \
             that resource when serialized, and so does a declared AnonymousResourceCollection<R>; an anonymous \
             collection's resource is otherwise unknown, so it may be any; serializing constructs no resource, \
             UserResource::collection() does"
        );
    }

    #[test]
    fn serializing_and_dumping_reach_the_objects_held_in_properties() {
        let index = index(
            "gaps-nested",
            &[(
                "app/Gaps/Uses/Nested.php",
                "<?php

namespace App\\Gaps\\Uses;

use App\\Gaps\\Outer;

final class Nested
{
    public function go(Outer $outer): void
    {
        serialize($outer);
        var_dump($outer);
        dump($outer);
        dd($outer);
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                "app/Gaps/Uses",
                &[
                    "method App\\Gaps\\Inner::__serialize",
                    "method App\\Gaps\\Inner::__debugInfo",
                ]
            ),
            [
                typed("app/Gaps/Uses/Nested.php:11 method App\\Gaps\\Inner::__serialize"),
                typed("app/Gaps/Uses/Nested.php:12 method App\\Gaps\\Inner::__debugInfo"),
                typed("app/Gaps/Uses/Nested.php:13 method App\\Gaps\\Inner::__debugInfo"),
                typed("app/Gaps/Uses/Nested.php:14 method App\\Gaps\\Inner::__debugInfo"),
            ],
            "serialize follows an object's properties into the objects they hold; var_dump and VarDumper's dump and \
             dd call __debugInfo on every object they reach"
        );
    }

    #[test]
    fn a_string_parameter_documented_by_method_converts_an_object() {
        let index = index(
            "gaps-method-tag",
            &[(
                "app/Gaps/Uses/Tagged.php",
                "<?php

namespace App\\Gaps\\Uses;

use App\\Gaps\\Labels;
use App\\Gaps\\Money;

final class Tagged
{
    private function go(Money $money): void
    {
        Labels::label($money);
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                "app/Gaps/Uses",
                &["method App\\Gaps\\Money::__toString"]
            ),
            [typed(
                "app/Gaps/Uses/Tagged.php:12 method App\\Gaps\\Money::__toString"
            )],
            "a @method string parameter converts the object the call passes outside strict mode"
        );
    }

    #[test]
    fn a_resource_collection_resolves_the_resources_it_collects() {
        let index = index(
            "gaps-resources",
            &[(
                "app/Gaps/Uses/Collections.php",
                "<?php

namespace App\\Gaps\\Uses;

use App\\Gaps\\Squad;
use App\\Gaps\\UserCollection;
use App\\Gaps\\UserResource;

final class Collections
{
    private function go(array $users): void
    {
        UserResource::collection($users);
        new UserCollection($users);
        new Squad($users);
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                "app/Gaps/Uses",
                &[
                    "method App\\Gaps\\UserResource::toArray",
                    "method App\\Gaps\\TeamResource::toArray",
                    "method App\\Gaps\\UserResource::__construct",
                    "method App\\Gaps\\TeamResource::__construct",
                ]
            ),
            [
                typed(
                    "app/Gaps/Uses/Collections.php:13 method App\\Gaps\\UserResource::__construct"
                ),
                typed("app/Gaps/Uses/Collections.php:13 method App\\Gaps\\UserResource::toArray"),
                typed(
                    "app/Gaps/Uses/Collections.php:14 method App\\Gaps\\UserResource::__construct"
                ),
                typed("app/Gaps/Uses/Collections.php:14 method App\\Gaps\\UserResource::toArray"),
                typed(
                    "app/Gaps/Uses/Collections.php:15 method App\\Gaps\\TeamResource::__construct"
                ),
                typed("app/Gaps/Uses/Collections.php:15 method App\\Gaps\\TeamResource::toArray"),
            ],
            "Resource::collection() and a collection named after its resource or marked #[Collects] map every item \
             into the resource, constructing it, and resolves only its array hooks, toArray among them"
        );
    }

    #[test]
    fn middleware_given_to_a_job_held_in_a_variable_runs_with_the_job() {
        let root = Path::new(env!("CARGO_TARGET_TMPDIR"))
            .join(format!("gaps-through-{}", std::process::id()));
        if root.exists() {
            fs::remove_dir_all(&root).unwrap();
        }
        fs::create_dir_all(&root).unwrap();
        overlay(
            &Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/queue_hooks"),
            &root,
        );
        fs::write(
            root.join("app/Uses/Held.php"),
            "<?php

namespace App\\Uses;

use App\\Jobs\\Thru;
use App\\Queue\\Single;

final class Held
{
    public function run(Relay $relay): void
    {
        $job = new Thru();
        $job->through([new Single()]);
        dispatch($job);
        $relay->through([new Single()]);
    }
}
",
        )
        .unwrap();
        let index = Index::build(&Project::open(&root).unwrap()).unwrap();
        assert_eq!(
            uses(
                &index,
                "app/Uses/Held.php",
                &["method App\\Queue\\Single::handle"]
            ),
            [typed(
                "app/Uses/Held.php:13 method App\\Queue\\Single::handle"
            )],
            "through() on a variable typed as a queueable job passes it middleware; on any other receiver it does not"
        );
    }
}
