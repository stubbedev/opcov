<?php

namespace App\Models;

use App\Models\Concerns\Tracked;
use Illuminate\Database\Eloquent\Model;

class Task extends Model
{
    use Tracked;

    protected static function booted(): void
    {
        static::created(function ($task) {
            $task->owner();
        });
        static::saving(fn ($task) => $task->owner());
        static::withoutEvents(function ($ignored = null) {
            return $ignored?->owner();
        });
    }

    public function owner()
    {
        return $this->belongsTo(Owner::class);
    }
}
