<?php

namespace App\Files;

final class ExtendedCreate
{
    public function __construct(private readonly ExtendedService $service)
    {
    }

    public function handle(): ?string
    {
        return $this->service->createFile('extended');
    }
}
