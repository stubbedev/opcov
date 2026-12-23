<?php

namespace App\Policies;

class ReportPolicy
{
    public function before($user, string $ability)
    {
        return null;
    }

    public function export($user)
    {
        return true;
    }

    public function download($user)
    {
        return true;
    }

    public function view($user)
    {
        return true;
    }

    public function __invoke($user)
    {
        return true;
    }
}
