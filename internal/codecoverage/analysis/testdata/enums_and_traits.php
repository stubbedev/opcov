<?php
namespace E;

enum Suit: string implements \JsonSerializable
{
    use Helper;

    case Hearts = 'H';
    case Spades = 'S';

    const Wild = self::Spades;

    public function color(): string
    {
        return match ($this) {
            self::Hearts => 'Red',
            self::Spades, => 'Black',
            default => 'none',
        };
    }

    public function jsonSerialize(): mixed { return $this->value; }
}

trait Helper
{
    public function a() { return $this->b() && $this->c() || $x and $y or $z; }
    protected function b() { foreach ([] as $x) { while (false) {} } for (;;) { break; } do {} while (0); }
    private function c() { try { } catch (\A | \B $e) { } catch (\C) { } finally { } }
    abstract public function d();
    public static function e() { return $a ? $b : ($c ?: $d) ?? $e; }
}

trait Second { use Helper { a as protected aa; Helper::b insteadof Other; } }

final class UsesTraits
{
    use Helper, Second;

    public function f($x)
    {
        switch ($x) {
            case 1:
            case 2:
                return 1;
            default:
                return 2;
        }
        if ($x) {} elseif ($y) {} else if ($z) {} else {}
        $f = function () { if (1) {} };
        $g = fn() => $a && $b;
        $h = new class { public function m() { if (1) {} } };
    }
}
