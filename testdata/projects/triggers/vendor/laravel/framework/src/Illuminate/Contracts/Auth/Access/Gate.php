<?php

namespace Illuminate\Contracts\Auth\Access;

interface Gate
{
    public function allows($ability, $arguments = []);
}
