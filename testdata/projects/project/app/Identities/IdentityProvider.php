<?php

namespace App\Identities;

abstract class IdentityProvider
{
    public function validateLogin(): void
    {
        $this->logoutUrl();
    }

    public function recheck(): void
    {
        $this->validateLogin();
    }

    abstract protected function logoutUrl(): string;
}
