<?php

namespace App\Disablers;

use Acme\Kit\RawModel;
use Illuminate\Database\Eloquent\Model;

final class HydratedRawModel extends Model
{
    use RawModel;

    public static function restore(array $rows): mixed
    {
        return static::hydrate($rows);
    }
}
