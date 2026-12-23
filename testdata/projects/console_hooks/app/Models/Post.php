<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Prunable;

class Post extends Model
{
    use Prunable;

    public function prunable()
    {
        return static::query();
    }

    protected function pruning(): void
    {
    }
}
