<?php
function a() {
    return 1;
    foo();
    bar();
}
function b($x) {
    if (true) {
        one();
    } elseif ($x) {
        two();
    } else {
        three();
    }
    if (false) {
        four();
    }
    while (false) {
        five();
    }
    for (;false;) {
        six();
    }
    $y = true
        ? 1
        : 2;
    $z = false
        ? 3
        : 4;
}
function c($x) {
    switch ($x) {
        case 1:
            throw new Exception();
        default:
            exit(1);
    }
    unreachable();
}
function d() {
    while (true) {
        work();
    }
    after();
}
function e() {
    goto end;
    skipped();
    end:
    reached();
}
function f($x) {
    if ($x) {
        return 1;
    } else {
        return 2;
    }
    gone();
}
function g($x) {
    return match ($x) {
        1 => throw new A(),
        default => throw new B(),
    };
    nope();
}
function h() {
    do {
        loop();
    } while (true);
    never();
    for (;;) { break; }
    reached();
}
return;
not_dead_at_top_level();
