<?php
function f(array $rows, array $other): void
{
    foreach ($rows as $row) { // opcov: non-empty rows come from a fixed table
    }
    // opcov: non-empty nothing here
    foreach ($other as $o) { // opcov: non-empty
    }
    foreach ($other as $o) {} foreach ($rows as $r) {} // opcov: non-empty two loops
    $x = 1; # opcov: nonempty typo
}
