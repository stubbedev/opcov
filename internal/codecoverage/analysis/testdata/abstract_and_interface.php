<?php
abstract class Abs { abstract public function a(): void; public function b(): void {} }
interface Ifc { const X = 1; public function m(int $a): string; public static function n(); }
final class Impl extends Abs implements Ifc {
    public function a(): void {}
    public function m(int $a): string { return $a > 1 ? 'a' : ($a < 0 ? 'b' : 'c'); }
    public static function n() {}
    var $legacy;
    public function __get($n) { return $this->$n ?? ${'x'} ?? $$n; }
    function noVisibility() {}
    static function staticNoVisibility() {}
    final protected static function fps() {}
}
function g() { static $x = 0; global $y; unset($y); isset($x) && empty($y); list($a, $b) = [1, 2]; [$c, [$d]] = [3, [4]]; }
$x = new Impl;
__halt_compiler();
this is raw data /* not a comment */
