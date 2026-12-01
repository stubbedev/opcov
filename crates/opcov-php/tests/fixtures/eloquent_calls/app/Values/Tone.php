<?php

namespace App\Values;

enum Tone: string
{
    case Warm = 'warm';

    public function label(): string
    {
        return $this->value;
    }
}
