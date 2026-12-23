<?php

namespace Illuminate\Foundation\Exceptions;

use Illuminate\Contracts\Container\Container;
use Throwable;

class Handler
{
    /**
     * @var array
     */
    protected $reportCallbacks = [];

    /**
     * @var array
     */
    protected $renderCallbacks = [];

    public function __construct(protected Container $container)
    {
        $this->register();
    }

    /**
     * @return void
     */
    public function register()
    {
    }

    /**
     * @param  callable  $reportUsing
     * @return $this
     */
    public function reportable(callable $reportUsing)
    {
        $this->reportCallbacks[] = $reportUsing;

        return $this;
    }

    /**
     * @param  callable  $renderUsing
     * @return $this
     */
    public function renderable(callable $renderUsing)
    {
        $this->renderCallbacks[] = $renderUsing;

        return $this;
    }

    /**
     * @return void
     */
    public function report(Throwable $e)
    {
    }

    /**
     * @param  \Illuminate\Http\Request  $request
     * @return mixed
     */
    public function render($request, Throwable $e)
    {
        return null;
    }
}
