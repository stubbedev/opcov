<?php

namespace Illuminate\Contracts\Container;

interface Container
{
    public function make(string $abstract, array $parameters = []): mixed;
}
