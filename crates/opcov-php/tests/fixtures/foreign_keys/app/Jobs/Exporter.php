<?php

namespace App\Jobs;

use App\Models\Archive;
use App\Models\Batch;
use App\Models\Category;
use App\Models\Client;
use App\Models\File;
use App\Models\Folder;
use App\Models\Ledger;
use App\Models\Legacy;
use App\Models\Office;
use App\Models\Person;
use App\Models\Provenance;
use App\Models\Region;
use App\Models\Team;
use App\Models\User;
use App\Support\Coerce;
use Illuminate\Support\Collection;

final class Exporter
{
    public function provenance(): void
    {
        Provenance::query()
            ->join('files', 'files.id', '=', 'file_ai_provenance.file_id')
            ->select('file_ai_provenance.file_id', 'files.client_id')
            ->chunkById(500, function (Collection $rows): void {
                $clientIds = Coerce::toIntList($rows->pluck('client_id')->unique()->all());
                foreach (Client::query()->forClients($clientIds)->get() as $client) {
                    $this->send($client);
                }
            }, 'file_ai_provenance.file_id', 'file_id');
    }

    public function owners(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Client::whereIn('id', $files->pluck('client_id')->all())->get() as $owner) {
                $this->send($owner);
            }
        });
    }

    public function renamed(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            $ids = array_values(array_unique(array_map(fn ($id) => (int) $id, $files->pluck('owner_client_id')->all())));
            foreach (Client::query()->whereIn('id', $ids)->cursor() as $renamedOwner) {
                $this->send($renamedOwner);
            }
        });
    }

    public function batches(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Batch::whereIn('id', $files->pluck('batch_id')->all())->get() as $batch) {
                $this->send($batch);
            }
        });
    }

    public function regions(): void
    {
        Office::query()->chunk(100, function (Collection $offices): void {
            foreach (Region::whereIn('id', $offices->pluck('region_id')->all())->get() as $region) {
                $this->send($region);
            }
        });
    }

    public function trashedTeams(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Team::query()->withTrashed()->whereIn('id', $files->pluck('team_id')->all())->get() as $anyTeam) {
                $this->send($anyTeam);
            }
        });
    }

    public function conventions(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Category::whereIn('id', $files->pluck('category_id')->all())->get() as $category) {
                $this->send($category);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Person::whereIn('id', $files->pluck('person_id')->all())->get() as $person) {
                $this->send($person);
            }
        });
        Provenance::query()->chunk(100, function (Collection $provenances): void {
            foreach (File::whereIn('id', $provenances->pluck('file_id')->all())->get() as $provenanceFile) {
                $this->send($provenanceFile);
            }
        });
    }

    public function held(): void
    {
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Folder::whereIn('id', $files->pluck('folder_id')->all())->get() as $folder) {
                $this->send($folder);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (User::whereIn('id', $files->pluck('owner_id')->all())->get() as $user) {
                $this->send($user);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Team::whereIn('id', $files->pluck('team_id')->all())->get() as $team) {
                $this->send($team);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            $clientIds = $files->pluck('client_id')->all();
            foreach (Client::query()->forClients($clientIds)->active()->get() as $activeClient) {
                $this->send($activeClient);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Archive::whereIn('id', $files->pluck('archive_id')->all())->get() as $archive) {
                $this->send($archive);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            $half = Coerce::firstHalf(Coerce::toIntList($files->pluck('client_id')->all()));
            foreach (Client::whereIn('id', $half)->get() as $halfClient) {
                $this->send($halfClient);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (User::whereIn('id', $files->pluck('batch_id')->all())->get() as $misread) {
                $this->send($misread);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (User::whereIn('id', $files->pluck('reviewer_id')->all())->get() as $reviewer) {
                $this->send($reviewer);
            }
        });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Client::whereIn('id', $files->pluck('group_id')->all())->get() as $group) {
                $this->send($group);
            }
        });
        Ledger::query()->chunk(100, function (Collection $ledgers): void {
            foreach (Client::whereIn('id', $ledgers->pluck('client_id')->all())->get() as $ledgerClient) {
                $this->send($ledgerClient);
            }
        });
        Legacy::query()->chunk(100, function (Collection $legacies): void {
            foreach (Client::whereIn('id', $legacies->pluck('client_id')->all())->get() as $legacyClient) {
                $this->send($legacyClient);
            }
        });
        Provenance::query()
            ->leftJoin('files', 'files.id', '=', 'file_ai_provenance.file_id')
            ->select('file_ai_provenance.file_id', 'files.client_id')
            ->chunk(100, function (Collection $rows): void {
                foreach (Client::whereIn('id', $rows->pluck('client_id')->all())->get() as $leftClient) {
                    $this->send($leftClient);
                }
            });
        File::query()->chunk(100, function (Collection $files): void {
            foreach (Client::whereIn('id', [1])->get() as $fixed) {
                $this->send($fixed);
            }
        });
    }

    private function send(mixed $value): void
    {
    }
}
