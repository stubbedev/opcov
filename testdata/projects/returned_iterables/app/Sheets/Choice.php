<?php

namespace App\Sheets;

enum Choice: string
{
    case NONE = 'none';
    case GENERATED = 'generated';
    case MANIPULATED = 'manipulated';

    /** @return list<self> */
    public static function manualChoices(): array
    {
        return [self::NONE, self::GENERATED, self::MANIPULATED];
    }
}
