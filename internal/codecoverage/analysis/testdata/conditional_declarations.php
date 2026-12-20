<?php
namespace N1;

if (!function_exists('N1\cond')) {
    function cond() {}
}

if (!class_exists('Dup')) {
    class Dup { public function a() {} }
} else {
    class Dup { public function b() {} }
}

function outer() {
    function inner() {
        class InFunction {}
    }
    return function () {
        function inClosure() {}
    };
}

namespace N2;

class Dup {}

function outer() {}

namespace N1;

function cond() {}
