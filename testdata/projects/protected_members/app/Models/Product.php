<?php

namespace App\Models;

class Product
{
    public const LIMIT = 5;

    public string $description = '';

    public function format(): string
    {
        return $this->description;
    }

    public function pad(): string
    {
        return $this->description;
    }
}
