<?php

namespace App\Disablers;

final class SpelledHandlers
{
    /**
     * @param list<string> $values
     */
    public function install(array $values): void
    {
        set_error_handler($this->report(...));
        register_shutdown_function(static fn (): null => null);
        usort($values, 'strcmp');
        array_udiff($values, $values, 'strcmp');
        array_uintersect_uassoc($values, $values, 'strcmp', $this->compare(...));
        spl_autoload_register(null);
    }

    private function report(int $level, string $message): bool
    {
        return $level > 0 && $message !== '';
    }

    private function compare(string $left, string $right): int
    {
        return $left <=> $right;
    }
}
