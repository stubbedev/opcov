<?php

use App\Broadcasting\OrderChannel;
use Illuminate\Support\Facades\Broadcast;

Broadcast::channel('shipments.{order}', OrderChannel::class);
