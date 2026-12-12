#[cfg(test)]
#[path = "support/fixture.rs"]
mod fixture;

#[cfg(test)]
#[path = "support/conventions.rs"]
mod conventions;

#[cfg(test)]
mod prefilter {
    use opcov_php::{Index, Project, Request, Search};

    use crate::conventions::conventions_copy;

    const FILES: [(&str, &str); 13] = [
        (
            "app/Pre/Subjects.php",
            "<?php

namespace App\\Pre;

use Illuminate\\Database\\Eloquent\\Model;

class Target
{
    public const KIND = 'target';

    public static int $shared = 0;

    public int $value = 0;

    public function run(): void
    {
    }

    public static function build(): void
    {
    }
}

class Child extends Target
{
}

class Unrelated
{
    public function run(): void
    {
    }
}

final class Items implements \\IteratorAggregate, \\Countable, \\ArrayAccess
{
    public function getIterator(): \\ArrayIterator
    {
        return new \\ArrayIterator([]);
    }

    public function count(): int
    {
        return 0;
    }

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

    public function __debugInfo(): array
    {
        return [];
    }

    public static function __set_state(array $properties): object
    {
        return new self();
    }
}

final class Rule
{
    public function validate(): bool
    {
        return true;
    }
}

final class Account extends Model
{
    public function toArray()
    {
        return parent::toArray();
    }
}
",
        ),
        (
            "app/Pre/Uses/OwnDynamic.php",
            "<?php

namespace App\\Pre\\Uses;

use App\\Pre\\Target;

final class OwnDynamic extends Target
{
    public function go(string $method, string $property, string $constant): void
    {
        $this->$method();
        $this->$property = 1;
        static::$method();
        self::{$constant};
        parent::$$property = 2;
    }
}
",
        ),
        (
            "app/Pre/Uses/ForeignDynamic.php",
            "<?php

namespace App\\Pre\\Uses;

use App\\Pre\\Unrelated;

final class ForeignDynamic
{
    public function go(string $method, string $property, array $rows): void
    {
        $this->$method();
        $this->{$property} = 1;
        Unrelated::$method();
        call_user_func([$this, $method]);
        call_user_func([Unrelated::class, $method]);
        [$first, $second] = explode(',', $method);
        foreach ($rows as [$left, $right]) {
        }
    }
}
",
        ),
        (
            "app/Pre/Uses/OpenDynamic.php",
            "<?php

namespace App\\Pre\\Uses;

final class OpenDynamic
{
    public function go(object $receiver, string $method, string $class): void
    {
        $receiver->$method();
        $class::$method();
        $pair = [$receiver, $method];
        call_user_func($pair);
    }
}
",
        ),
        (
            "app/Pre/Uses/TraitDynamic.php",
            "<?php

namespace App\\Pre\\Uses;

trait TraitDynamic
{
    public function go(string $method): void
    {
        $this->$method();
    }
}

final class UsesTraitDynamic extends \\App\\Pre\\Target
{
    use TraitDynamic;
}
",
        ),
        (
            "app/Pre/Uses/OpenLiteral.php",
            "<?php

namespace App\\Pre\\Uses;

final class OpenLiteral
{
    public function go(object $receiver, string $class): void
    {
        $receiver->{'other'}();
        $receiver->{('other')}();
        $receiver->{('other')};
        $class::{'OTHER'};
        $class::{('OTHER')};
    }
}
",
        ),
        (
            "app/Pre/Uses/Plain.php",
            "<?php

namespace App\\Pre\\Uses;

final class Plain
{
    public function go(array $values): int
    {
        return array_sum($values);
    }
}
",
        ),
        (
            "app/Pre/Uses/Iterates.php",
            "<?php

namespace App\\Pre\\Uses;

use App\\Pre\\Items;

final class Iterates
{
    public function go(Items $items): int
    {
        foreach ($items as $item) {
        }
        $items['key'] = 1;
        return count($items) + sizeof([...$items]);
    }
}
",
        ),
        (
            "app/Pre/Uses/Lifecycle.php",
            "<?php

namespace App\\Pre\\Uses;

use App\\Pre\\Resource;

final class Lifecycle
{
    public function go(Resource $resource, string $data): void
    {
        $copy = clone $resource;
        serialize($resource);
        unserialize($data);
        var_export($resource);
        var_dump($resource);
    }
}
",
        ),
        (
            "app/Pre/Uses/Creates.php",
            "<?php

namespace App\\Pre\\Uses;

use App\\Pre\\Resource;

final class Creates
{
    public function go(): Resource
    {
        return new Resource();
    }
}
",
        ),
        (
            "app/Pre/Uses/Registers.php",
            "<?php

namespace App\\Pre\\Uses;

use App\\Pre\\Rule;
use Illuminate\\Validation\\Factory;

final class Registers
{
    public function go(Factory $validator): void
    {
        $validator->extend('rule', Rule::class);
    }
}
",
        ),
        (
            "app/Pre/Uses/Responds.php",
            "<?php

namespace App\\Pre\\Uses;

use App\\Pre\\Account;
use Illuminate\\Routing\\ResponseFactory;

final class Responds
{
    private function go(ResponseFactory $responses, Account $account): void
    {
        $responses->json($account);
    }
}
",
        ),
        (
            "app/Pre/Uses/Elsewhere.php",
            "<?php

namespace App\\Pre\\Uses;

final class Elsewhere
{
    private function go(array $values): array
    {
        return array_values($values);
    }
}
",
        ),
    ];

    const TARGETS: [&str; 16] = [
        "method App\\Pre\\Target::run",
        "method App\\Pre\\Target::build",
        "property App\\Pre\\Target::value",
        "property App\\Pre\\Target::shared",
        "method App\\Pre\\Unrelated::run",
        "method App\\Pre\\Items::getIterator",
        "method App\\Pre\\Items::count",
        "method App\\Pre\\Items::offsetSet",
        "method App\\Pre\\Resource::__clone",
        "method App\\Pre\\Resource::__destruct",
        "method App\\Pre\\Resource::__serialize",
        "method App\\Pre\\Resource::__unserialize",
        "method App\\Pre\\Resource::__set_state",
        "method App\\Pre\\Resource::__debugInfo",
        "method App\\Pre\\Rule::validate",
        "method App\\Pre\\Account::toArray",
    ];

    fn index(name: &str) -> Index {
        let root = conventions_copy(name, &FILES);
        return Index::build(&Project::open(&root).unwrap()).unwrap();
    }

    fn request(target: &str) -> Request {
        return Request {
            targets: vec![target.parse().unwrap()],
            within: vec!["app/Pre/Uses".to_owned()],
        };
    }

    fn search(cold: &Index, warm: &Index, target: &str) -> (Search, Search) {
        let request = request(target);
        return (cold.uses(&request), warm.uses(&request));
    }

    #[test]
    fn the_prefilter_finds_every_use_that_analysing_every_file_finds() {
        let warm = index("prefilter-warm");
        warm.warm();
        for (position, target) in TARGETS.iter().enumerate() {
            let cold = index(&format!("prefilter-cold-{position}"));
            let (narrowed, complete) = search(&cold, &warm, target);
            assert_eq!(
                narrowed.uses, complete.uses,
                "{target}: the files the prefilter admits hold every use found by analysing all of them"
            );
            assert!(
                !narrowed.uses.is_empty(),
                "{target}: the fixture uses every target at least once"
            );
        }
    }

    #[test]
    fn a_dynamic_name_on_an_unrelated_receiver_or_a_destructured_pair_is_not_analysed() {
        let index = index("prefilter-narrowed");
        let search = index.uses(&request("method App\\Pre\\Target::run"));
        assert_eq!(
            search.analysed, 3,
            "of the twelve files only the one naming members on a related receiver, the one naming them on an \
             unknown receiver and the trait are analysed: a literal member or constant name in braces, \
             parenthesised or not, names no other member"
        );
        assert_eq!(
            search
                .uses
                .iter()
                .map(|found| return found.path.as_str())
                .collect::<std::collections::BTreeSet<_>>(),
            [
                "app/Pre/Uses/OpenDynamic.php",
                "app/Pre/Uses/OwnDynamic.php",
                "app/Pre/Uses/TraitDynamic.php",
            ]
            .into_iter()
            .collect(),
            "only an own or related receiver, an unknown one or a trait's $this reaches Target::run by a dynamic name"
        );
    }
}
