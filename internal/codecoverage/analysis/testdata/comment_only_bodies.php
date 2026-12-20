<?php
function a() {
    // only a comment
}
function b() {
    foo();
    // trailing comment
}
class C {
    public $x {
        set {
            // nop in hook
        }
    }
    // end of class
}
switch ($x) {
    case 1:
        // c
    default:
        foo();
        // d
}
if ($a):
    // e
elseif ($b):
    // f
else:
    // g
endif;
while ($a) /* h */;
