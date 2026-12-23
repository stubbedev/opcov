<?php

namespace Illuminate\Database\Eloquent\Factories;

use Closure;

abstract class Factory
{
    /**
     * @var array
     */
    protected $states = [];

    /**
     * @return array
     */
    abstract public function definition();

    /**
     * @param  (callable(array<string, mixed>): array<string, mixed>)|array<string, mixed>  $state
     * @return static
     */
    public function state($state)
    {
        $this->states[] = $state;

        return $this;
    }

    /**
     * @return array
     */
    protected function getRawAttributes()
    {
        $attributes = $this->definition();
        foreach ($this->states as $state) {
            if ($state instanceof Closure) {
                $state = $state->bindTo($this);
            }
            $attributes = array_merge($attributes, $state($attributes));
        }

        return $attributes;
    }

    /**
     * @return string
     */
    protected function modelName()
    {
        return '';
    }
}
