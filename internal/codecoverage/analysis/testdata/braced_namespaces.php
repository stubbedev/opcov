<?php
declare(strict_types=1);
namespace A {
    class X {}
    // end of A
}
namespace {
    class Y {}
    function g(\A\X $x, X $y): \A\X {}
    // end of global
}
// eof
