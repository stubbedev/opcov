<?php

namespace App;

use Acme\Kit\Shelf;
use Illuminate\Support\Collection;

final class Stored
{
    /**
     * @param array<string, CleanType> $map
     */
    public function pushed(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $types->push($map[$key]);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function put(array $map, string $key): void
    {
        $types = new Collection(['admin' => CleanType::ADMIN]);
        $types->put($key, $map[$key]);
        foreach ($types as $type) {
            echo $type?->value;
        }
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function offsetSet(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $types->offsetSet(null, $map[$key]);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function appended(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $types[] = $map[$key];
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function added(array $map, string $key): void
    {
        $types = new Shelf([CleanType::ADMIN]);
        $types->add($map[$key]);
        foreach ($types as $type) {
            echo $type?->value;
        }
    }

    public function pushedCase(): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $types->push(CleanType::SHARED);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function held(array $map, string $key): bool
    {
        $types = new Shelf([CleanType::ADMIN]);
        $held = $types->holds($map[$key]);
        foreach ($types as $type) {
            echo $type?->value;
        }

        return $held;
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function transformed(array $map): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $types->transform(fn ($kind) => $map[$kind->value]);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function transformedShelf(array $map): void
    {
        $types = new Shelf([CleanType::ADMIN]);
        $types->transform(fn ($kind) => $map[$kind->value]);
        foreach ($types as $type) {
            echo $type?->value;
        }
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function pushedHolder(array $map, string $key): void
    {
        $holders = new Collection([new Holder(CleanType::ADMIN)]);
        $holders->push(new Holder($map[$key]));
        $holders->each(fn ($holder) => $holder?->promoted());
    }
}
