<?php

namespace App;

final class Provenance
{
    public function __construct(private ?CleanType $status)
    {
    }

    public function status(): ?CleanType
    {
        return $this->status;
    }

    public function label(): ?string
    {
        return match ($this->status()) {
            CleanType::ADMIN => 'admin',
            CleanType::NORMAL => 'normal',
            CleanType::SHARED => 'shared',
            null => null,
        };
    }
}
