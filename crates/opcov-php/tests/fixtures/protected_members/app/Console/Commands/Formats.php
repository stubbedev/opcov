<?php

namespace App\Console\Commands;

trait Formats
{
    protected function pad(string $text): string
    {
        return str_pad($text, 10);
    }
}
