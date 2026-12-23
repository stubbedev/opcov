<?php

namespace App\Logins;

abstract class LoginService
{
    abstract public function handleLogin(): void;
}
