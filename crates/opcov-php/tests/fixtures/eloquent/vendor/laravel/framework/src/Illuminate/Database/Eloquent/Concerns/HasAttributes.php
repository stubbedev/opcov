<?php

namespace Illuminate\Database\Eloquent\Concerns;

trait HasAttributes
{
    /** @var array<string, string> */
    protected $casts = [];

    /** @return array<string, string> */
    protected function casts()
    {
        return [];
    }

    /**
     * @param  mixed  $value
     * @return \Illuminate\Support\Carbon
     */
    protected function asDate($value)
    {
        return $this->asDateTime($value)->startOfDay();
    }

    /**
     * @param  mixed  $value
     * @return \Illuminate\Support\Carbon
     */
    protected function asDateTime($value)
    {
        return new \Illuminate\Support\Carbon();
    }

    /**
     * @param  mixed  $value
     * @return int
     */
    protected function asTimestamp($value)
    {
        return 0;
    }
}
