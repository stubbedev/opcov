<?php
function f($a, $b) {
    if (($a)) {}
    if ( ( ($a) ) ) {}
    if (((($a) && $b))) {
    } elseif ( /* c */ (($b))) {}
    if (($a) && ($b)) {}
    if ($a): elseif (($b)): endif;
}
