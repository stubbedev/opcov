<?php

namespace App\Values;

enum Label: string
{
    case News = 'news';

    public function tone(): string
    {
        return $this->value;
    }
}
