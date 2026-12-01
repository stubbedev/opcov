<?php

if (! function_exists('action')) {
    /**
     * @param  string|array  $name
     * @param  mixed  $parameters
     * @param  bool  $absolute
     */
    function action($name, $parameters = [], $absolute = true): string
    {
        return '';
    }
}

if (! function_exists('route')) {
    /**
     * @param  \BackedEnum|string  $name
     * @param  mixed  $parameters
     * @param  bool  $absolute
     */
    function route($name, $parameters = [], $absolute = true): string
    {
        return '';
    }
}

if (! function_exists('url')) {
    /**
     * @param  string|null  $path
     * @param  mixed  $parameters
     * @param  bool|null  $secure
     */
    function url($path = null, $parameters = [], $secure = null): string
    {
        return '';
    }
}
