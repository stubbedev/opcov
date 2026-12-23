<?php

namespace App\Http;

use App\Attributes\CurrentTenant;
use App\Services\Tenant;

class Tenancy
{
    public function __construct(#[CurrentTenant] private readonly Tenant $tenant)
    {
    }

    public function run(): void
    {
        $this->tenant->identify();
    }
}
