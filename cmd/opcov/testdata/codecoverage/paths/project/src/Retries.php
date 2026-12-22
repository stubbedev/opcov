<?php

namespace App;

trait Retries
{
    public function retry(callable $work, int $times): bool
    {
        do {
            try {
                return $work($times) || $times === 0;
            } catch (\RuntimeException $failure) {
                $last = $failure->getCode() ?: 1;
            }
        } while (--$times > 0);
        return $last === 2;
    }
}

final class Job
{
    use Retries;
}

function pick(int $kind): string
{
    return match ($kind) {
        1 => 'one',
        2, 3 => 'some',
        default => 'many',
    };
}
