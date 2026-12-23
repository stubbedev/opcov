<?php

namespace App\Uses;

use App\Data\OrderData;
use App\Data\UserData;

class Orders
{
    public function create(): OrderData
    {
        return OrderData::from(['discount' => 100]);
    }

    public function show(OrderData $order): array
    {
        return $order->toArray();
    }

    public function user(): void
    {
        UserData::from(['name' => 'Ann', 'title' => 'Dr']);
    }
}
