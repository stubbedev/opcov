<?php

namespace App\Model;

trait HasName
{
    public function name(): string
    {
        return $this->name;
    }
}
