<?php

namespace App\Uses;

use App\Events\OrderUpdated;
use App\Events\StockReserved;
use App\Mail\OrderShipped;
use App\Models\Customer;
use App\Models\Order;
use App\Models\Track;
use App\Models\User;
use App\Notifications\InvoicePaid;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Facades\Notification;

final class Sends
{
    /**
     * @param  Collection<int, User>  $users
     */
    public function run(User $user, Customer $customer, Collection $users, Order $order, Track $track, $anyone): void
    {
        Mail::to($user)->send(new OrderShipped());
        $user->notify(new InvoicePaid());
        Notification::send($users, new InvoicePaid());
        Notification::send([$customer], new InvoicePaid());
        Notification::send($anyone, new InvoicePaid());
        OrderUpdated::dispatch();
        broadcast(new StockReserved());
        Mail::to($customer);
        $order->save();
        $track->delete();
        $track->restore();
    }
}
