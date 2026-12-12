<?php

namespace App\Facts;

use App\Models\File;
use Illuminate\Database\Eloquent\Builder;

final class Plucked
{
    /** @return list<int> */
    public function clientIdsWithEligibleFiles(): array
    {
        $eligibleClientIds = [];
        $pluckedIds = File::query()->where('client_id', '>', 0)->orderBy('id')->pluck('files.client_id');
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

    /** @return list<int> */
    public function owned(): array
    {
        $ids = [];
        foreach (File::query()->pluck('owner_id') as $ownerId) {
            if (is_numeric($ownerId)) {
                $ids[] = (int) $ownerId;
            }
        }
        return $ids;
    }

    /** @return list<int> */
    public function selected(): array
    {
        $ids = [];
        foreach (File::query()->select(['id', 'files.client_id'])->pluck('client_id') as $asIs) {
            if (is_numeric($asIs)) {
                $ids[] = (int) $asIs;
            }
        }
        foreach (File::query()->selectRaw('name as client_id')->pluck('client_id') as $rawAlias) {
            if (is_numeric($rawAlias)) {
                $ids[] = (int) $rawAlias;
            }
        }
        foreach (File::query()->select('name as client_id')->pluck('client_id') as $alias) {
            if (is_numeric($alias)) {
                $ids[] = (int) $alias;
            }
        }
        foreach (File::query()->select('client_id')->addSelect('folder_id as client_id')->pluck('client_id') as $added) {
            if (is_numeric($added)) {
                $ids[] = (int) $added;
            }
        }
        foreach (File::query()->select('name')->pluck('client_id') as $unselected) {
            if (is_numeric($unselected)) {
                $ids[] = (int) $unselected;
            }
        }
        foreach (File::query()->select(['clients.client_id'])->pluck('client_id') as $otherTable) {
            if (is_numeric($otherTable)) {
                $ids[] = (int) $otherTable;
            }
        }
        return $ids;
    }

    /**
     * @param Builder<File> $query
     * @return list<int>
     */
    public function unseenQuery(Builder $query): array
    {
        $ids = [];
        foreach ($query->pluck('client_id') as $fromVariable) {
            if (is_numeric($fromVariable)) {
                $ids[] = (int) $fromVariable;
            }
        }
        foreach (Files::query()->pluck('client_id') as $fromRepository) {
            if (is_numeric($fromRepository)) {
                $ids[] = (int) $fromRepository;
            }
        }
        return $ids;
    }
}

final class Files
{
    /** @return Builder<File> */
    public static function query(): Builder
    {
        return File::query()->selectRaw('name as client_id');
    }
}
