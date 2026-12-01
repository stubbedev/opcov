<?php

namespace App\Listeners;

use App\Events\OrderShipped;

class SendShipmentNotice
{
    public function handle(OrderShipped $event): void
    {
    }
}
