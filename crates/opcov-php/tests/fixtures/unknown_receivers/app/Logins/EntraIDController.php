<?php

namespace App\Logins;

final class EntraIDController extends ProviderController
{
    public function __construct(EntraIDLoginService $loginService)
    {
        $this->loginService = $loginService;
    }

    public function validateProviderLogin(): void
    {
        $this->loginService->handleLogin();
    }
}
