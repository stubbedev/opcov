<?php

namespace Illuminate\View;

abstract class Component
{
    /**
     * @return \Illuminate\Contracts\View\View|\Illuminate\Contracts\Support\Htmlable|\Closure|string
     */
    abstract public function render();

    /**
     * @param  array  $data
     * @return static
     */
    public static function resolve($data)
    {
        return new static(...$data);
    }

    /**
     * @return \Illuminate\Contracts\View\View|\Illuminate\Contracts\Support\Htmlable|\Closure|string
     */
    public function resolveView()
    {
        return $this->render();
    }

    /**
     * @return array
     */
    public function data()
    {
        return [];
    }

    /**
     * @param  string  $name
     * @return $this
     */
    public function withName($name)
    {
        return $this;
    }

    /**
     * @param  array  $attributes
     * @return $this
     */
    public function withAttributes(array $attributes)
    {
        return $this;
    }

    /**
     * @return bool
     */
    public function shouldRender()
    {
        return true;
    }

    /**
     * @return array
     */
    public static function ignoredParameterNames()
    {
        return [];
    }
}
