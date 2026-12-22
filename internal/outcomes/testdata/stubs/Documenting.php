<?php

namespace App\Overlaid;

use App\Models\File;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Collection;

final class Documenting
{
    public static function narrowed(DocumentedBuilder $query): void
    {
        $query->whereBoth('a')->chunk(10, function (Collection $rows): void {
            foreach ($rows as $narrowedRow) {
            }
        });
        $query->whereDocumented('a')->chunk(10, function (Collection $rows): void {
            foreach ($rows as $keptRow) {
            }
        });
    }

    public static function chunks(): void
    {
        File::query()->whereDocumented('a')->chunk(10, function (Collection $rows): void {
            foreach ($rows as $documentedRow) {
            }
        });
        File::query()->whereDeclared('a')->chunk(10, function (Collection $rows): void {
            foreach ($rows as $declaredRow) {
            }
        });
        File::query()->whereBoth('a')->chunk(10, function (Collection $rows): void {
            foreach ($rows as $bothRow) {
            }
        });
    }
}

class DeclaringBuilder extends Builder
{
    public function whereDeclared(string $column): mixed
    {
        return new Handing();
    }

    public function whereBoth(string $column): mixed
    {
        return new Handing();
    }
}

/**
 * @method $this whereDocumented(string $column)
 * @method $this whereBoth(string $column)
 */
final class DocumentedBuilder extends DeclaringBuilder
{
}
