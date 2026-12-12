#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
mod callables {
    use opcov_php::{Index, Project, Request, Resolution, Unknown};

    use crate::fixture::fixture_copy;

    const ROUTER: (&str, &str) = (
        "vendor/laravel/framework/src/Illuminate/Routing/Router.php",
        "<?php

namespace Illuminate\\Routing;

class Router
{
    /**
     * @param  string  $uri
     * @param  array|string|callable|null  $action
     * @return void
     */
    public function get($uri, $action = null)
    {
    }

    /**
     * @param  array  $methods
     * @param  string  $uri
     * @return void
     */
    public function only($methods, $uri)
    {
    }
}
",
    );

    const ROUTE: (&str, &str) = (
        "vendor/laravel/framework/src/Illuminate/Support/Facades/Route.php",
        "<?php

namespace Illuminate\\Support\\Facades;

/**
 * @method static void get(string $uri, array|string|callable|null $action = null)
 */
class Route extends Facade
{
}
",
    );

    const SERVICE: (&str, &str) = (
        "app/Calls/Service.php",
        "<?php

namespace App\\Calls;

class Service
{
    public function run(): void
    {
    }

    public static function build(): void
    {
    }

    public function check(): void
    {
    }

    public function __invoke(): void
    {
    }

    public function other(): void
    {
    }
}

function helper(): void
{
}
",
    );

    fn index(name: &str, files: &[(&str, &str)]) -> Index {
        let root = fixture_copy("project", name);
        for (path, source) in files.iter().chain([&ROUTER, &ROUTE, &SERVICE]) {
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
            within: vec!["app/Calls".to_owned()],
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

    fn by_name(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::ByName);
    }

    fn unknown_receiver(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Unresolved(Unknown::Receiver));
    }

    fn unknown_name(text: &str) -> (String, Resolution) {
        return (text.to_owned(), Resolution::Unresolved(Unknown::Name));
    }

    #[test]
    fn a_first_class_callable_is_the_call_it_names() {
        let index = index(
            "callables-first-class",
            &[(
                "app/Calls/FirstClass.php",
                "<?php

namespace App\\Calls;

final class FirstClass
{
    public function run(Service $service): array
    {
        return [$service->run(...), Service::build(...), helper(...)];
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Calls\\Service::run",
                    "method App\\Calls\\Service::build",
                    "function App\\Calls\\helper",
                ]
            ),
            [
                typed("app/Calls/FirstClass.php:9 function App\\Calls\\helper"),
                typed("app/Calls/FirstClass.php:9 method App\\Calls\\Service::build"),
                typed("app/Calls/FirstClass.php:9 method App\\Calls\\Service::run"),
            ],
            "$o->m(...), C::m(...) and f(...) resolve exactly as the calls they stand for"
        );
    }

    #[test]
    fn an_array_callable_in_a_callable_parameter_is_a_use_of_the_method_it_names() {
        let index = index(
            "callables-array",
            &[(
                "app/Calls/Arrays.php",
                "<?php

namespace App\\Calls;

class Arrays
{
    public function run(Service $service, array $items): void
    {
        array_map([$service, 'run'], $items);
        usort($items, [Service::class, 'build']);
        call_user_func([static::class, 'own']);
        \\Closure::fromCallable([$this, 'own']);
        is_callable([$service, 'check']);
        in_array([$service, 'other'], $items);
        $this->takes(['App\\Calls\\Service', 'other']);
    }

    public static function own(): void
    {
    }

    private function takes(array $pair): void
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
                    "method App\\Calls\\Service::run",
                    "method App\\Calls\\Service::build",
                    "method App\\Calls\\Service::check",
                    "method App\\Calls\\Service::other",
                    "method App\\Calls\\Arrays::own",
                ]
            ),
            [
                typed("app/Calls/Arrays.php:9 method App\\Calls\\Service::run"),
                typed("app/Calls/Arrays.php:10 method App\\Calls\\Service::build"),
                typed("app/Calls/Arrays.php:11 method App\\Calls\\Arrays::own"),
                typed("app/Calls/Arrays.php:12 method App\\Calls\\Arrays::own"),
                typed("app/Calls/Arrays.php:13 method App\\Calls\\Service::check"),
            ],
            "array_map, usort, call_user_func, Closure::fromCallable and is_callable take a callable, so [object, 'm'], \
             [C::class, 'm'] and [static::class, 'm'] are uses; in_array and an array parameter do not, so neither pair is"
        );
    }

    #[test]
    fn a_string_callable_is_a_use_where_php_or_laravel_takes_a_callable() {
        let index = index(
            "callables-string",
            &[(
                "app/Calls/Strings.php",
                "<?php

namespace App\\Calls;

use Illuminate\\Routing\\Router;
use Illuminate\\Support\\Facades\\Route;

final class Strings
{
    public function run(Router $router, array $items): void
    {
        call_user_func('App\\Calls\\Service::build');
        array_map('App\\Calls\\helper', $items);
        $router->get('/run', 'App\\Calls\\Service@run');
        Route::get('/check', [Service::class, 'check']);
        $router->only(['App\\Calls\\Service', 'other'], '/');
        strlen('App\\Calls\\Service::other');
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Calls\\Service::run",
                    "method App\\Calls\\Service::build",
                    "method App\\Calls\\Service::check",
                    "method App\\Calls\\Service::other",
                    "function App\\Calls\\helper",
                ]
            ),
            [
                typed("app/Calls/Strings.php:12 method App\\Calls\\Service::build"),
                typed("app/Calls/Strings.php:13 function App\\Calls\\helper"),
                typed("app/Calls/Strings.php:14 method App\\Calls\\Service::run"),
                typed("app/Calls/Strings.php:15 method App\\Calls\\Service::check"),
            ],
            "'C::m' and a function name are PHP callables, 'C@m' is Laravel's, and the router's docblock and the facade's \
             @method say callable; an array or string parameter takes neither"
        );
    }

    #[test]
    fn a_callable_returned_or_stored_where_the_declaration_says_callable_is_a_use() {
        let index = index(
            "callables-positions",
            &[(
                "app/Calls/Positions.php",
                "<?php

namespace App\\Calls;

final class Positions
{
    /** @var callable */
    private $handler;

    private array $pair;

    public function handler(Service $service): callable
    {
        return [$service, 'run'];
    }

    public function store(Service $service): void
    {
        $this->handler = [$service, 'check'];
        $this->pair = [$service, 'other'];
    }

    public function untyped(Service $service)
    {
        return [$service, 'build'];
    }

    public function listed(Service $service): array
    {
        return [$service, 'other'];
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Calls\\Service::run",
                    "method App\\Calls\\Service::build",
                    "method App\\Calls\\Service::check",
                    "method App\\Calls\\Service::other",
                ]
            ),
            [
                typed("app/Calls/Positions.php:14 method App\\Calls\\Service::run"),
                typed("app/Calls/Positions.php:19 method App\\Calls\\Service::check"),
                by_name("app/Calls/Positions.php:25 method App\\Calls\\Service::build"),
            ],
            "a callable return type and a property documented callable take it; an undeclared return may be a callable, \
             so it is a use by name; an array return and an array property are not callable positions"
        );
    }

    #[test]
    fn a_method_name_the_source_does_not_spell_is_a_use_of_every_method_by_name() {
        let index = index(
            "callables-dynamic",
            &[(
                "app/Calls/Dynamic.php",
                "<?php

namespace App\\Calls;

final class Dynamic
{
    public function run(Service $service, string $name, mixed $anything): void
    {
        call_user_func([$service, $name]);
        $service->$name();
        $method = 'check';
        $service->$method();
        $anything->$name();
    }
}
",
            )],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Calls\\Service::run",
                    "method App\\Calls\\Service::check",
                ]
            ),
            [
                unknown_name("app/Calls/Dynamic.php:9 method App\\Calls\\Service::check"),
                unknown_name("app/Calls/Dynamic.php:9 method App\\Calls\\Service::run"),
                unknown_name("app/Calls/Dynamic.php:10 method App\\Calls\\Service::check"),
                unknown_name("app/Calls/Dynamic.php:10 method App\\Calls\\Service::run"),
                typed("app/Calls/Dynamic.php:12 method App\\Calls\\Service::check"),
                unknown_name("app/Calls/Dynamic.php:13 method App\\Calls\\Service::check"),
                unknown_name("app/Calls/Dynamic.php:13 method App\\Calls\\Service::run"),
            ],
            "a string name may be any method of the typed receiver, a name narrowed to a literal is that method, \
             and an unknown receiver with an unknown name may be any method"
        );
    }

    #[test]
    fn invoking_an_object_is_a_use_of_its_invoke() {
        let index = index(
            "callables-invoke",
            &[(
                "app/Calls/Invokes.php",
                "<?php

namespace App\\Calls;

final class Invokes
{
    public function run(Service $service, array $items, $untyped, string $text): void
    {
        $service();
        array_map(new Service(), $items);
        $untyped();
        strlen($service::class);
        $text();
    }
}
",
            )],
        );
        assert_eq!(
            uses(&index, &["method App\\Calls\\Service::__invoke"]),
            [
                typed("app/Calls/Invokes.php:9 method App\\Calls\\Service::__invoke"),
                typed("app/Calls/Invokes.php:10 method App\\Calls\\Service::__invoke"),
                unknown_receiver("app/Calls/Invokes.php:11 method App\\Calls\\Service::__invoke"),
            ],
            "$object() and an object in a callable parameter call __invoke; an untyped value may be any invokable; \
             a string names a function, not __invoke"
        );
    }

    #[test]
    fn converting_an_object_to_a_string_or_json_calls_its_magic_method() {
        let index = index(
            "callables-conversions",
            &[
                (
                    "app/Calls/Money.php",
                    "<?php

namespace App\\Calls;

final class Money implements \\JsonSerializable
{
    public function __toString(): string
    {
        return '';
    }

    public function jsonSerialize(): mixed
    {
        return [];
    }
}
",
                ),
                (
                    "app/Calls/Converts.php",
                    "<?php

namespace App\\Calls;

final class Converts
{
    public function run(Money $money, int $count, $untyped): string
    {
        echo $money;
        $text = (string) $money . \"{$money}\";
        $text .= $money;
        json_encode(['price' => $money]);
        $plain = (string) $count . $count;
        return $plain . (string) $untyped;
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Calls\\Money::__toString",
                    "method App\\Calls\\Money::jsonSerialize",
                ]
            ),
            [
                typed("app/Calls/Converts.php:9 method App\\Calls\\Money::__toString"),
                typed("app/Calls/Converts.php:10 method App\\Calls\\Money::__toString"),
                typed("app/Calls/Converts.php:11 method App\\Calls\\Money::__toString"),
                typed("app/Calls/Converts.php:12 method App\\Calls\\Money::jsonSerialize"),
                unknown_receiver("app/Calls/Converts.php:14 method App\\Calls\\Money::__toString"),
            ],
            "echo, a string cast, interpolation, concatenation and .= convert the object; json_encode serializes it \
             inside an array; an int converts through no method and an untyped value may be any stringable object"
        );
    }

    #[test]
    fn an_undeclared_member_is_a_use_of_the_magic_method_that_serves_it() {
        let index = index(
            "callables-magic",
            &[
                (
                    "app/Calls/Bag.php",
                    "<?php

namespace App\\Calls;

class Bag
{
    public int $declared = 0;

    private int $hidden = 0;

    public function __get(string $name): mixed
    {
        return null;
    }

    public function __set(string $name, mixed $value): void
    {
    }

    public function __isset(string $name): bool
    {
        return false;
    }

    public function __unset(string $name): void
    {
    }

    public function __call(string $name, array $arguments): mixed
    {
        return null;
    }

    public static function __callStatic(string $name, array $arguments): mixed
    {
        return null;
    }

    public function real(): void
    {
        $this->hidden = $this->missing();
    }
}
",
                ),
                (
                    "app/Calls/Magic.php",
                    "<?php

namespace App\\Calls;

final class Magic
{
    public function run(Bag $bag): void
    {
        $read = $bag->loose;
        $bag->loose = $bag->declared;
        isset($bag->loose);
        unset($bag->loose);
        $bag->hidden = 1;
        $bag->absent();
        $bag->real();
        Bag::absent();
        $bag->declared++;
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(
                &index,
                &[
                    "method App\\Calls\\Bag::__get",
                    "method App\\Calls\\Bag::__set",
                    "method App\\Calls\\Bag::__isset",
                    "method App\\Calls\\Bag::__unset",
                    "method App\\Calls\\Bag::__call",
                    "method App\\Calls\\Bag::__callStatic",
                ]
            ),
            [
                typed("app/Calls/Bag.php:41 method App\\Calls\\Bag::__call"),
                typed("app/Calls/Magic.php:9 method App\\Calls\\Bag::__get"),
                typed("app/Calls/Magic.php:10 method App\\Calls\\Bag::__set"),
                typed("app/Calls/Magic.php:11 method App\\Calls\\Bag::__isset"),
                typed("app/Calls/Magic.php:12 method App\\Calls\\Bag::__unset"),
                typed("app/Calls/Magic.php:13 method App\\Calls\\Bag::__set"),
                typed("app/Calls/Magic.php:14 method App\\Calls\\Bag::__call"),
                typed("app/Calls/Magic.php:16 method App\\Calls\\Bag::__callStatic"),
            ],
            "reading, writing, isset and unset of an undeclared or inaccessible property and calling an undeclared method \
             reach the magic method; declared visible members do not"
        );
    }

    #[test]
    fn a_pair_through_a_trait_a_mixin_or_of_closures_is_no_use_where_the_parameter_takes_none() {
        let index = index(
            "callables-not-callable",
            &[(
                "app/Calls/Paths.php",
                "<?php

namespace App\\Calls;

trait Unlinks
{
    public function clean(string $first, string $second): void
    {
        $this->unlink([$first, $second]);
    }
}

class Inner
{
    public function accept(array $values): void
    {
    }
}

/** @mixin Inner */
class Wrapper
{
    public function __call(string $name, array $arguments): mixed
    {
        return null;
    }
}

final class Paths
{
    use Unlinks;

    public function unlink(array $paths): void
    {
    }

    public function run(Wrapper $wrapper, string $first, string $second, array $items): void
    {
        $wrapper->accept([$first, $second]);
        usort($items, [static fn (): int => 0, static fn (): int => 1]);
    }
}
",
            )],
        );
        assert_eq!(
            uses(&index, &["method App\\Calls\\Service::run"]),
            [],
            "the trait's $this is each using class, whose parameter is an array; a @mixin declares the forwarded method's \
             array parameter; two closures name no method"
        );
    }

    #[test]
    fn an_untyped_value_given_where_the_parameter_is_mixed_is_no_callable() {
        let index = index(
            "callables-mixed",
            &[
                (
                    "vendor/laravel/framework/src/Illuminate/Auth/Access/Gate.php",
                    "<?php

namespace Illuminate\\Auth\\Access;

class Gate
{
    /**
     * @param  iterable|\\UnitEnum|string  $ability
     * @param  array|mixed  $arguments
     * @return bool
     */
    public function allows($ability, $arguments = [])
    {
        return true;
    }
}
",
                ),
                (
                    "vendor/laravel/framework/src/Illuminate/Support/Facades/Gate.php",
                    "<?php

namespace Illuminate\\Support\\Facades;

/**
 * @method static bool allows(iterable|\\UnitEnum|string $ability, array|mixed $arguments = [])
 *
 * @see \\Illuminate\\Auth\\Access\\Gate
 */
class Gate extends Facade
{
}
",
                ),
                (
                    "app/Calls/Mixed.php",
                    "<?php

namespace App\\Calls;

use Illuminate\\Auth\\Access\\Gate as Access;
use Illuminate\\Support\\Facades\\Gate;

final class Mixed
{
    public function run(Access $gate, $unknown, mixed $anything): void
    {
        Gate::allows('update', $unknown);
        $gate->allows('update', $unknown);
        $this->takes($anything);
    }

    private function takes(mixed $value): void
    {
    }
}
",
                ),
            ],
        );
        assert_eq!(
            uses(&index, &["method App\\Calls\\Service::__invoke"]),
            [],
            "a parameter declared or documented mixed takes any value without calling it, so an untyped argument \
             there is no invocation"
        );
    }
}
