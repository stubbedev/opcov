<?php

namespace App\Identities;

final class GoogleIdentity extends IdentityProvider
{
    public function login(): void
    {
        $this->validateLogin();
    }

    protected function logoutUrl(): string
    {
        return 'google';
    }
}
