<?php

namespace App\Console\Commands;

class DetailedReport extends Report
{
    protected $signature = 'app:detailed-report';

    public function handle(): int
    {
        return strlen($this->description . $this->format() . $this->pad('x')) + static::LIMIT;
    }

    public function compare($other): bool
    {
        return $other->description === $this->summary();
    }
}
