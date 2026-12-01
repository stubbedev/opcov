<?php

namespace Illuminate\Container;

use ArrayAccess;
use Closure;
use Illuminate\Contracts\Container\Container as ContainerContract;

class Container implements ArrayAccess, ContainerContract
{
    /**
     * @var static
     */
    protected static $instance;

    /**
     * @param  array|string  $concrete
     * @return \Illuminate\Contracts\Container\ContextualBindingBuilder
     */
    public function when($concrete)
    {
        return new ContextualBindingBuilder($this, $concrete);
    }

    /**
     * @return void
     */
    public function whenHasAttribute(string $attribute, Closure $handler)
    {
    }

    public function has(string $id): bool
    {
        return false;
    }

    public function bind($abstract, $concrete = null, $shared = false)
    {
    }

    public function bindIf($abstract, $concrete = null, $shared = false)
    {
    }

    public function singleton($abstract, $concrete = null)
    {
    }

    public function singletonIf($abstract, $concrete = null)
    {
    }

    public function scoped($abstract, $concrete = null)
    {
    }

    public function scopedIf($abstract, $concrete = null)
    {
    }

    public function extend($abstract, Closure $closure)
    {
    }

    public function instance($abstract, $instance)
    {
        return $instance;
    }

    public function tag($abstracts, $tags)
    {
    }

    public function tagged($tag)
    {
        return [];
    }

    public function alias($abstract, $alias)
    {
    }

    /**
     * @template TClass of object
     *
     * @param  string|class-string<TClass>|callable  $abstract
     * @return ($abstract is class-string<TClass> ? TClass : mixed)
     */
    public function makeWith($abstract, array $parameters = [])
    {
        return $this->make($abstract, $parameters);
    }

    /**
     * @template TClass of object
     *
     * @param  string|class-string<TClass>  $abstract
     * @return ($abstract is class-string<TClass> ? TClass : mixed)
     */
    public function make($abstract, array $parameters = [])
    {
        return null;
    }

    /**
     * @template TClass of object
     *
     * @param  string|class-string<TClass>  $id
     * @return ($id is class-string<TClass> ? TClass : mixed)
     */
    public function get(string $id)
    {
        return $this->make($id);
    }

    /**
     * @return static
     */
    public static function getInstance()
    {
        return static::$instance ??= new static;
    }

    /**
     * @param  string  $offset
     */
    public function offsetExists($offset): bool
    {
        return false;
    }

    /**
     * @param  string  $offset
     */
    public function offsetGet($offset): mixed
    {
        return $this->make($offset);
    }

    /**
     * @param  string  $offset
     * @param  mixed  $value
     */
    public function offsetSet($offset, $value): void
    {
    }

    /**
     * @param  string  $offset
     */
    public function offsetUnset($offset): void
    {
    }
}
