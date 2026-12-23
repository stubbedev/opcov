<?php

namespace App\Uses;

use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;

class Rows
{
    public function first(): int
    {
        $row = DB::table('files')->select('files.ref as fileId')->first();

        return $row->fileId;
    }

    public function all(): void
    {
        foreach (DB::table('files')->get() as $row) {
            $row->fileId;
        }
        DB::table('files')->chunk(100, function ($rows): void {
            foreach ($rows as $row) {
                $row->account;
            }
        });
    }

    public function hinted(): void
    {
        DB::table('files')->chunkById(100, function (Collection $rows): void {
            foreach ($rows as $row) {
                $row->fileId;
            }
        });
    }

    /** @param object{fileId: int} $shape */
    public function shaped(object $shape): int
    {
        return $shape->fileId;
    }
}
