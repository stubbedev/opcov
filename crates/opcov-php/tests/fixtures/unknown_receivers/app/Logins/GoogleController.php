<?php

namespace App\Logins;

final class GoogleController extends ProviderController
{
    public function __construct(GoogleLoginService $loginService)
    {
        $this->loginService = $loginService;
    }

    public function validateProviderLogin(): void
    {
        $this->loginService->handleLogin();
    }
}
