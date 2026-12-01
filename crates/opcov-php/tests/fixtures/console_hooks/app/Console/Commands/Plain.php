<?php

namespace App\Console\Commands;

use Illuminate\Console\Command;

class Plain extends Command
{
    protected $signature = 'app:plain';

    public function handle(): int
    {
        return 0;
    }

    public function isolatableId(): string
    {
        return 'never';
    }

    protected function promptForMissingArgumentsUsing(): array
    {
        return [];
    }
}
