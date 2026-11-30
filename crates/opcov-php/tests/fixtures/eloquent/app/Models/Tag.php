<?php

namespace App\Models;

use Illuminate\Database\Eloquent\HasBuilder;
use Illuminate\Database\Eloquent\HasCollection;
use Illuminate\Database\Eloquent\Model;

class Tag extends Model
{
    /** @use HasBuilder<TagBuilder> */
    use HasBuilder;

    /** @use HasCollection<TagCollection> */
    use HasCollection;

    public $timestamps = false;
}
