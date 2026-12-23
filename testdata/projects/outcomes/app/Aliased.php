<?php

namespace App;

use Illuminate\Support\Collection;

final class Aliased
{
    /**
     * @param array<string, CleanType> $map
     */
    public function aliased(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $alias = $types;
        $alias->push($map[$key]);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function listed(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $all = [$types];
        $all[0]->push($map[$key]);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function returnedByPush(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $alias = $types->push(CleanType::SHARED);
        $alias->push($map[$key]);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function iteratedAlias(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        foreach ([$types] as $alias) {
            $alias->push($map[$key]);
        }
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function handedToCallback(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        array_map(function ($alias) use ($map, $key): void {
            $alias->push($map[$key]);
        }, [$types]);
        $types->each(fn ($type) => $type?->value);
    }
}
