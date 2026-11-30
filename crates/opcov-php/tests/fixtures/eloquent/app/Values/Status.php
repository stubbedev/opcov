<?php

namespace App\Values;

enum Status: string
{
    case Draft = 'draft';

    public function label(): string
    {
        return $this->value;
    }
}
