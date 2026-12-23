<?php

namespace App\Identities;

final class SharedLogin
{
    public function authenticate(IdentityProvider $provider): void
    {
        $provider->validateLogin();
    }
}
