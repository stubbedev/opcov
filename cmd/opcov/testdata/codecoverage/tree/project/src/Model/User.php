<?php

declare(strict_types=1);

namespace App\Model;

/**
 * A user.
 */
final class User
{
    use HasName;

    public function __construct(private string $name, private int $age)
    {
    }

    public function isAdult(): bool
    {
        if ($this->age >= 18) {
            return true;
        }
        return false;
    }

    protected function greeting(string $prefix = 'Hi'): string
    {
        return match (true) {
            $this->age < 13 => $prefix . ' kid',
            default => $prefix . ' ' . $this->name,
        };
    }
}
