<?php

namespace App;

use Illuminate\Support\Collection;

final class Shared
{
    /**
     * @var Collection<int, CleanType>
     */
    private Collection $held;

    /**
     * @param array<string, CleanType> $map
     */
    public function pushedThenWalked(array $map, string $key): void
    {
        $pile = new Pile([CleanType::ADMIN]);
        $pile->push($map[$key]);
        $pile->walked();
    }

    public function nativeParameter(Pile $pile): void
    {
        $pile->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function filledByCallee(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $this->fill($types, $map, $key);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function filledByConstructor(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        (new Filler($types))->fill($map, $key);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function stashed(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $this->held = $types;
        $this->stash($map, $key);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function chained(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $types->push(CleanType::SHARED)->push($map[$key]);
        $types->each(fn ($type) => $type?->value);
    }

    public function kept(): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $types->push(CleanType::SHARED);
        $all = iterator_to_array($types);
        $types->each(fn ($type) => $type?->value);
        echo count($all);
    }

    /**
     * @return array{Collection<int, CleanType>, callable}
     */
    public function returnedWithReader(): array
    {
        $types = new Collection([CleanType::ADMIN]);
        $read = fn () => $types->each(fn ($type) => $type?->value);

        return [$types, $read];
    }

    /**
     * @return Collection<int, CleanType>
     */
    public function returnedAfterReading(): Collection
    {
        $types = new Collection([CleanType::ADMIN]);
        $types->each(fn ($type) => $type?->value);

        return $types;
    }

    /**
     * @return \Generator<int, Collection<int, CleanType>>
     */
    public function yielded(): \Generator
    {
        $types = new Collection([CleanType::ADMIN]);
        yield $types;
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param array<string, CleanType> $map
     */
    public function compacted(array $map, string $key): void
    {
        $types = new Collection([CleanType::ADMIN]);
        $this->fillAll(compact('types'), $map, $key);
        $types->each(fn ($type) => $type?->value);
    }

    /**
     * @param Collection<int, CleanType> $types
     * @param array<string, CleanType> $map
     */
    private function fill(Collection $types, array $map, string $key): void
    {
        $types->push($map[$key]);
    }

    /**
     * @param array<string, CleanType> $map
     */
    private function stash(array $map, string $key): void
    {
        $this->held->push($map[$key]);
    }

    /**
     * @param array<string, Collection<int, CleanType>> $all
     * @param array<string, CleanType> $map
     */
    private function fillAll(array $all, array $map, string $key): void
    {
        foreach ($all as $types) {
            $types->push($map[$key]);
        }
    }
}
