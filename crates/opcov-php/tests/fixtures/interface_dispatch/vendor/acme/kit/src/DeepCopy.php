<?php

namespace Acme\Kit;

abstract class DeepCopy
{
    public function __clone()
    {
        foreach (get_object_vars($this) as $name => $value) {
            $this->$name = clone $value;
        }
    }
}
