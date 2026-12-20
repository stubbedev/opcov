<?php declare(strict_types=1);

namespace App\Model;

use Other\Thing as Alias;
use Other\{Foo, Bar\Baz};

interface Shape
{
    public function area(): float;
}

abstract class Base extends Root implements Shape
{
    abstract protected function make(?Alias $a, Foo|Baz|null $b, Foo&Baz $c, (Foo&Baz)|null $d): static;

    public function &refs(int &$a, string ...$rest): ?self
    {
        return $this;
    }

    private function special(self $a, parent $b, ?parent $c, SELF|INT $d, \Fully\Qualified $e, namespace\Rel $f, Sub\Qual $g, ?\Fully\Q $h, ?Sub\Q $i, ?namespace\R $j): mixed
    {
        return $a ?: $b;
    }

    public static function iter(iterable $i, callable $c, array $a, object $o, false|null $f, ?object $x = null): Array
    {
        return [];
    }
}

function topLevel(?Alias $a, Foo|Baz|null $b, Foo&Baz $c, (Foo&Baz)|null $d, \X\Y $x, namespace\R $r, Sub\Q|int $q): ?Foo
{
    return null;
}

function &byRef(): Foo|Bar\Baz|\Fq|namespace\Rel {}

function noTypes($a, $b = 1, ...$c) {}
