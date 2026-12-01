<?php

namespace App\Console\Commands;

use Illuminate\Console\Command;
use Illuminate\Contracts\Console\Isolatable;
use Illuminate\Contracts\Console\PromptsForMissingInput;

class Lifecycle extends Command implements Isolatable, PromptsForMissingInput
{
    protected $signature = 'app:lifecycle {user}';

    public function handle(): int
    {
        return 0;
    }

    public function __invoke(): int
    {
        return 0;
    }

    public function isHidden(): bool
    {
        return true;
    }

    protected function initialize($input, $output): void
    {
    }

    protected function interact($input, $output): void
    {
    }

    public function isolatableId(): string
    {
        return 'user';
    }

    public function isolationLockExpiresAt(): int
    {
        return 60;
    }

    protected function promptForMissingArgumentsUsing(): array
    {
        return [];
    }

    protected function afterPromptingForMissingArguments($input, $output): void
    {
    }

    public function summary(): string
    {
        return '';
    }
}
