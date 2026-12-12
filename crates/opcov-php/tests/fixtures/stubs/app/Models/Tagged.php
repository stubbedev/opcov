<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;

final class Tagged extends Model
{
    /** @var array<string, string> */
    protected $casts = ['tags' => 'array'];
}
