<?php

namespace App\Facts;

use App\Models\File;

final class Plucked
{
    /** @return list<int> */
    public function clientIdsWithEligibleFiles(): array
    {
        $eligibleClientIds = [];
        $pluckedIds = File::query()->pluck('files.client_id');
        foreach ($pluckedIds as $clientId) {
            if (is_numeric($clientId)) {
                $eligibleClientIds[] = (int) $clientId;
            }
        }
        foreach (File::query()->pluck('folder_id') as $folderId) {
            if (is_numeric($folderId)) {
                $eligibleClientIds[] = (int) $folderId;
            }
        }
        foreach (File::query()->pluck('name') as $name) {
            if (is_numeric($name)) {
                $eligibleClientIds[] = (int) $name;
            }
        }
        foreach (File::query()->pluck('clients.client_id') as $joined) {
            if (is_numeric($joined)) {
                $eligibleClientIds[] = (int) $joined;
            }
        }
        return $eligibleClientIds;
    }
}
