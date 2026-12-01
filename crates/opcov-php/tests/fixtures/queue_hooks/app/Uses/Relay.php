<?php

namespace App\Uses;

class Relay
{
    public function through(array $stops): static
    {
        return $this;
    }
}
