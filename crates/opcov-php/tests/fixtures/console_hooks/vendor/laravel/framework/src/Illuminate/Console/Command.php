<?php

namespace Illuminate\Console;

abstract class Command
{
    public function call(string $command, array $arguments = []): int
    {
        return 0;
    }

    public function isHidden(): bool
    {
        return false;
    }

    protected function initialize($input, $output): void
    {
    }

    protected function interact($input, $output): void
    {
    }
}
