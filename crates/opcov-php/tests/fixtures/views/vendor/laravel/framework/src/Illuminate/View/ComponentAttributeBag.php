<?php

namespace Illuminate\View;

class ComponentAttributeBag
{
    public function __construct(array $attributes = [])
    {
    }

    /**
     * @return array
     */
    public function all()
    {
        return [];
    }

    /**
     * @param  mixed|array  $keys
     * @return static
     */
    public function except($keys)
    {
        return $this;
    }
}
