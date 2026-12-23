<?php

namespace App;

final class Users
{
    public function isSsoUser(?bool $isSsoUser): string
    {
        return match ($isSsoUser) {
            null => 'all',
            true => 'sso',
            false => 'local',
        };
    }

    public function ofCleanType(?CleanType $cleanType): string
    {
        return match ($cleanType) {
            null => 'all',
            CleanType::ADMIN => 'admins',
            CleanType::NORMAL => 'normal',
            CleanType::SHARED => 'shared',
        };
    }

    public function missingNull(?bool $flag): string
    {
        return match ($flag) {
            true => 'on',
            false => 'off',
        };
    }

    public function narrowed(?CleanType $cleanType): string
    {
        if ($cleanType === null || $cleanType === CleanType::SHARED) {
            return 'none';
        }

        return match ($cleanType) {
            CleanType::ADMIN => 'admins',
            CleanType::NORMAL => 'normal',
        };
    }

    public function declaredOnly(?CleanType $cleanType): string
    {
        return match ($cleanType) {
            CleanType::ADMIN => 'admins',
            CleanType::NORMAL => 'normal',
        };
    }

    public function literals(int $mode): string
    {
        $mode = $mode > 0 ? 1 : 2;

        return match ($mode) {
            1 => 'one',
            2 => 'two',
        };
    }

    public function open(int $mode): string
    {
        return match ($mode) {
            1 => 'one',
            2 => 'two',
        };
    }

    public function fromString(string $value): string
    {
        return match (CleanType::from($value)) {
            CleanType::ADMIN, CleanType::NORMAL => 'user',
            CleanType::SHARED => 'shared',
        };
    }

    public function tryFromString(string $value): string
    {
        return match (CleanType::tryFrom($value)) {
            CleanType::ADMIN, CleanType::NORMAL => 'user',
            CleanType::SHARED => 'shared',
        };
    }
}
