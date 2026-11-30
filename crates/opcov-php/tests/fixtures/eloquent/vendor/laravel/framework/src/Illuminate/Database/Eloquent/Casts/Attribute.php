<?php

namespace Illuminate\Database\Eloquent\Casts;

class Attribute
{
    /** @var callable|null */
    public $get;

    /** @var callable|null */
    public $set;

    public function __construct(?callable $get = null, ?callable $set = null)
    {
        $this->get = $get;
        $this->set = $set;
    }

    public static function make(?callable $get = null, ?callable $set = null): static
    {
        return new static($get, $set);
    }
}
