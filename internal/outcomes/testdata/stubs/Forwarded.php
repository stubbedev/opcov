<?php

namespace App\Overlaid;

use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Collection;

class Forwarded extends \Illuminate\Database\Eloquent\Model
{
    public function scopeRecent($query): mixed
    {
        return new Handing();
    }

    public function scopeOlder(Builder $query): Builder
    {
        return $query;
    }

    public static function assigned(bool $flag): void
    {
        $query = self::query();
        $query->older()->chunk(10, function (Collection $rows): void {
            foreach ($rows as $assignedRow) {
            }
        });
        $either = self::query();
        if ($flag) {
            $either = $either->recent();
        }
        $either->chunk(10, function (Collection $rows): void {
            foreach ($rows as $eitherRow) {
            }
        });
        Builder::macro('handed', static fn (): Handing => new Handing());
        self::query()->handed()->chunk(10, function (Collection $rows): void {
            foreach ($rows as $macroRow) {
            }
        });
        $referenced = self::query()->whereUnseen('a');
        $hand = function () use (&$referenced): void {
            $referenced = new Handing();
        };
        $hand();
        $referenced->chunk(10, function (Collection $rows): void {
            foreach ($rows as $referencedRow) {
            }
        });
    }

    public static function chunks(string $method): void
    {
        self::query()->whereUnseen('a')->chunk(10, function (Collection $rows): void {
            foreach ($rows as $forwardedRow) {
            }
        });
        self::query()->recent()->chunk(10, function (Collection $rows): void {
            foreach ($rows as $scopedRow) {
            }
        });
        self::recent()->chunk(10, function (Collection $rows): void {
            foreach ($rows as $staticallyScopedRow) {
            }
        });
        self::whereUnseen('a')->chunk(10, function (Collection $rows): void {
            foreach ($rows as $staticallyForwardedRow) {
            }
        });
        self::query()->$method()->chunk(10, function (Collection $rows): void {
            foreach ($rows as $dynamicRow) {
            }
        });
    }
}

final class Handing
{
    public function chunk(int $size, callable $callback): void
    {
        $callback(new Collection([]));
    }
}
