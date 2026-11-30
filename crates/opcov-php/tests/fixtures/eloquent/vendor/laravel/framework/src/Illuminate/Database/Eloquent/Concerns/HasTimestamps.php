<?php

namespace Illuminate\Database\Eloquent\Concerns;

trait HasTimestamps
{
    /** @var bool */
    public $timestamps = true;

    /** @return string|null */
    public function getCreatedAtColumn()
    {
        return static::CREATED_AT;
    }

    /** @return string|null */
    public function getUpdatedAtColumn()
    {
        return static::UPDATED_AT;
    }
}
