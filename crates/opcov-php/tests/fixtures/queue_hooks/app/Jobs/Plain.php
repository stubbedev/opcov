<?php

namespace App\Jobs;

class Plain
{
    public function handle(): void
    {
    }
}

class PlainInvoked
{
    public function __invoke(): void
    {
    }
}

class Unscheduled
{
    public function handle(): void
    {
    }
}
