<?php
function f($a, $b, $c, $x) {
    if ($a
        && $b
        && $c) {
        return isset($x['a'], $x['b'], $x['c']);
    }
}
