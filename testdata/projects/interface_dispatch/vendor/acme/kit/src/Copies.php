<?php

namespace Acme\Kit;

trait Copies
{
    public function __clone()
    {
        foreach (get_object_vars($this) as $name => $value) {
            $this->$name = clone $value;
        }
    }
}
