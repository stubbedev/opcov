<?php
/* file header */

// before namespace
namespace C;

// before use
use A\B;

foo(/* in args */ $a, $b /* before paren */);
$x = [
    1, // after item
    2,
    // before bracket
];
$y = match ($a) {
    1 => 2, // after arm
    // before brace
};
$z = $a /* before op */ + $b;
$w = $a
    // before arrow
    ->b();
if ($a) // before brace
{
    // only comment
}
else // before else block
{
}
if ($a) {
} // before else
else {
}
try {
} // before catch
catch (E $e) {
} // before finally
finally {
}
function f(/* before param */ $a /* after param */): /* before type */ int
{
    return 1; /* after return */
}
class K
{
    // before const
    const A = 1; // after const
    /** doc */
    public /* between modifiers */ static /* again */ function m() /* before body */
    {
        $a = function () /* before use */ use ($b) /* before brace */ {
        };
    }
    // before close
}
$anon = new class(/* in anon args */ $a) extends B { /* in body */ };
$s = <<<EOT
  heredoc /* not a comment */
  EOT;
echo "string {$a /* inner */}";
for (/* init */ $i = 0; /* cond */ $i < 1; /* loop */ $i++) /* body */ ;
while (0) /* while body */ ;
; /* after empty */
/* before empty */ ;
label: // after label
goto label;
// last
