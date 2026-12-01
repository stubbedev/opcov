<?php

namespace App\Opaque;

final class SendConfigured extends SendOpaque
{
    public function __construct(private string $configured)
    {
    }

    public function mailClass(): string
    {
        return $this->configured;
    }
}
