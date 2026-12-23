<?php

namespace App\Identities;

final class OneLoginIdentity extends IdentityProvider
{
    public function relogin(): void
    {
        $this->validateLogin();
    }

    protected function logoutUrl(): string
    {
        return 'one-login';
    }
}
