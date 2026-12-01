<?php

namespace Spatie\LaravelData\Support\Creation;

class CreationContext
{
    public function __construct(public string $dataClass)
    {
    }
}
