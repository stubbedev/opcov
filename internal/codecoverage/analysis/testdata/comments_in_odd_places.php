<?php
namespace T;
use PHPUnit\Framework\Attributes\CodeCoverageIgnore;
use A\{ /* in group */ B, /* c2 */ C };
$a = new /* between new and class */ class(/* anon arg */ $x, /* anon arg 2 */ $y) extends /* ext */ P implements /* impl */ Q { /* body */ };
$b = new class(/* only arg */) {};
$f = strlen(/* fcc */ ...);
$g = static /* s */ fn /* fn */ () => /* body */ 1;
list(/* l1 */ $p, /* l2 */ $q) = $r;
[/* s1 */ 'k' /* s2 */ => /* s3 */ $v] = $w;
function dnf((/* d1 */ A & /* d2 */ B) | /* d3 */ null $x): /* r */ ?int {}
#[ /* attr comment */ CodeCoverageIgnore]
function attributeWithComment() {}
#[/** @codeCoverageIgnore */ Other]
function docInAttribute() {}
if ($a) {
} /* c */ else /* c */ if ($b) /* c */ {
}
class Dup {}
class Other1 { public function m() { function nf() { class Nested { public function n() {} } } } }
class Dup { public function second() {} }
interface WithDoc {
    /** @codeCoverageIgnore */
    public function m();
}
enum En {
    #[CodeCoverageIgnore]
    case A;
    /** @deprecated */
    case B;
}
class Hk {
    public int $h {
        #[CodeCoverageIgnore]
        get {
            return 1;
        }
    }
    public function p(#[CodeCoverageIgnore] $a = [
        1,
    ]) {}
}
$c = function () use (/* u */ $a, &$b) /* after */ : /* rt */ int { return 1; };
echo 1 /* e1 */, /* e2 */ 2;
declare(/* d */ ticks /* t */ = /* v */ 1);
$x = $y?->z(/* n */ name: /* v */ 1)::$w[/* dim */ 0];
