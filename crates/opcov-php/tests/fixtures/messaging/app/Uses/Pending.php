<?php

namespace App\Uses;

use App\Events\ShipmentMoved;
use Illuminate\Broadcasting\PendingBroadcast;

final class Pending
{
    public function run(PendingBroadcast $pending, $thing, $anyone, $other): void
    {
        broadcast(new ShipmentMoved())->toOthers();
        broadcast(new ShipmentMoved())->via('pusher');
        ShipmentMoved::broadcast()->toOthers();
        $pending->toOthers();
        $thing->toOthers();
        $thing->send($anyone, $other);
        $thing->to($anyone);
    }
}
