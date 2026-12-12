<?php

namespace App\Issues;

use App\Models\File;
use Illuminate\Support\Collection;

final class TagBackupSkip
{
    private bool $execute = false;

    public function handle(): int
    {
        $clients = $this->selectedClients();
        if ($clients->isEmpty()) {
            return 1;
        }

        $isExecuting = $this->execute;
        $untagged = 0;
        $alreadyTagged = 0;
        $failedClientIds = [];

        foreach ($clients as $client) {
            $untagged++;
        }

        return 0;
    }

    public function handleWithCalls(): int
    {
        $clients = $this->selectedClients();
        if ($clients->isEmpty()) {
            return 1;
        }

        $isExecuting = (bool) $this->option('execute');
        $untagged = 0;

        foreach ($clients as $calledClient) {
            $untagged++;
        }

        return 0;
    }

    /** @return Collection<int, File> */
    private function selectedClients(): Collection
    {
        return new Collection([]);
    }

    private function option(string $name): mixed
    {
        return $name;
    }
}
