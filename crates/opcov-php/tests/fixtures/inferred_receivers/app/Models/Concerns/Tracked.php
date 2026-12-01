<?php

namespace App\Models\Concerns;

trait Tracked
{
    public static function bootTracked(): void
    {
        static::created(function ($model) {
            $model->update(['tracked' => true]);
        });
    }
}
