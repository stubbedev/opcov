<?php
namespace N {
use X\Y as Z;
$o = new #[A] readonly class extends Z {};
enum E: string implements I { use T { a as protected b; T::c insteadof U; } case A = 'a'; const C = 1; }
interface I extends J { public function f(); }
class P { public int $x { get => 1; set { $this->x = $value; } } public function __construct(#[S] private $y = 1) {} }
if ($a): endif;
switch ($a): case 1; endswitch;
}
namespace {
function &h(): ?\N\Z {}
}
