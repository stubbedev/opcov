<?php

namespace Illuminate\Database\Query;

use Illuminate\Support\Traits\Macroable;

class Builder
{
    use Macroable {
        __call as macroCall;
    }

    /** @return $this */
    public function where(string $column, mixed $value = null)
    {
        return $this;
    }

    public function __call(string $method, array $parameters): mixed
    {
        return $this->macroCall($method, $parameters);
    }
}
