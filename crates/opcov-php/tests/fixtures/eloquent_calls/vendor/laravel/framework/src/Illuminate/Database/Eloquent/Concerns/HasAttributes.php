<?php

namespace Illuminate\Database\Eloquent\Concerns;

trait HasAttributes
{
    /** @var array<string, string> */
    protected $casts = [];

    /** @var array<int, string> */
    protected $appends = [];

    /** @return mixed */
    public function getAttribute($key)
    {
        return null;
    }

    /** @return mixed */
    public function setAttribute($key, $value)
    {
        return $this;
    }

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
