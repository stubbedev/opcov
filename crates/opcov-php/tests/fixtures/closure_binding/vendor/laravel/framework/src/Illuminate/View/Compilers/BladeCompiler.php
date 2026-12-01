<?php

namespace Illuminate\View\Compilers;

class BladeCompiler
{
    /**
     * @var array
     */
    protected $customDirectives = [];

    /**
     * @var array
     */
    protected $conditions = [];

    /**
     * @param  string  $name
     * @param  callable  $handler
     * @param  bool  $bind
     * @return void
     */
    public function directive($name, callable $handler, bool $bind = false)
    {
        $this->customDirectives[$name] = $bind ? $handler->bindTo($this, BladeCompiler::class) : $handler;
    }

    /**
     * @param  string  $name
     * @param  callable  $callback
     * @return void
     */
    public function if($name, callable $callback)
    {
        $this->conditions[$name] = $callback;
    }

    /**
     * @param  string  $expression
     * @return string
     */
    protected function stripParentheses($expression)
    {
        return $expression;
    }
}
