<?php

namespace App\Models;

use Illuminate\Database\Eloquent\MassPrunable;
use Illuminate\Database\Eloquent\Model;

class Visit extends Model
{
    use MassPrunable;

    public function prunable()
    {
        return static::query();
    }

    protected function pruning(): void
    {
    }
}
