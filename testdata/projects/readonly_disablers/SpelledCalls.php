<?php

namespace App\Disablers;

use Closure;

final class SpelledCalls
{
    /**
     * @param list<int> $values
     */
    public function handle(array $values, Closure $next): mixed
    {
        $double = fn (int $value): int => $value * 2;
        $doubled = array_map($double(...), $values);
        $sum = function () use ($double, $doubled): int {
            return $double(array_sum($doubled));
        };
        $total = (fn (): int => $double($sum()))();

        return $next($this->{'label'}($total));
    }

    private function label(int $total): string
    {
        return (string) $total;
    }
}
