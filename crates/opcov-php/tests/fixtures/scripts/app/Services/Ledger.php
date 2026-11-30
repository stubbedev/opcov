<?php

namespace App\Services;

final class Ledger
{
    public static function record(string $origin): void
    {
    }

    public static function owns(object $user, int $id): bool
    {
        return $id > 0;
    }

    public static function failure(\Throwable $error): void
    {
    }
}
