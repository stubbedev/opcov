<?php

namespace App\Support;

class Invoker
{
    public function run(): array
    {
        $split = function ($name, $params = []) {
            return [$name, $params];
        };
        [$name, $params] = $split('counter', ['count' => 1]);
        $format = Money::format(...);
        $format(2.5);
        $arrow = fn (int $value): int => $value * 2;

        return [$name, $params, $arrow(3)];
    }
}
