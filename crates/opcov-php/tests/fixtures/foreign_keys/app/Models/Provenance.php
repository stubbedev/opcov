<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;

final class Provenance extends Model
{
    protected $table = 'file_ai_provenance';

    protected $primaryKey = 'file_id';
}
