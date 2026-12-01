<?php

namespace Illuminate\View;

class View implements \Illuminate\Contracts\View\View
{
    /**
     * @return string
     */
    public function name()
    {
        return '';
    }

    /**
     * @param  string|array  $key
     * @param  mixed  $value
     * @return $this
     */
    public function with($key, $value = null)
    {
        return $this;
    }

    /**
     * @return string
     */
    public function render(?callable $callback = null)
    {
        return '';
    }
}
