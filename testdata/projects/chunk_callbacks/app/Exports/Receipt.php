<?php

namespace App\Exports;

use Illuminate\Database\Eloquent\Model;

final class Receipt extends Model
{
    protected $casts = [
        'tags' => 'array',
    ];
}
