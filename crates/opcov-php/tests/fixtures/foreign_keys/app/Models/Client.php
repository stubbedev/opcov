<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;

final class Client extends Model
{
    public function newEloquentBuilder($query): ClientQueryBuilder
    {
        return new ClientQueryBuilder();
    }
}
