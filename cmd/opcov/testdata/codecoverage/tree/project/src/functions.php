<?php

function app_sum(array $values): int
{
    $total = 0;
    foreach ($values as $value) {
        $total += $value;
    }
    return $total;
}

function app_map(array $values): array
{
    return array_map(static function (int $v): int {
        return $v * 2;
    }, $values);
}
