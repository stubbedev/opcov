<?php

use App\Services\Ledger;
use Illuminate\Support\Facades\Broadcast;

Broadcast::channel('orders.{id}', fn (object $user, int $id) => Ledger::owns($user, $id));
