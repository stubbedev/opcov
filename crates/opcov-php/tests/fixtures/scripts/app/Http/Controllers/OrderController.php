<?php

namespace App\Http\Controllers;

final class OrderController
{
    public function index(): array
    {
        return [];
    }

    public function show(int $order): array
    {
        return [$order];
    }
}
