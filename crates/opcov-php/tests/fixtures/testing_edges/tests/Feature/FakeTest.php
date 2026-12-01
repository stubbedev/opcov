<?php

namespace Tests\Feature;

use App\Events\OrderShipped;
use App\Jobs\ShipOrder;
use App\Mail\ShipmentMail;
use App\Notifications\Shipped;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Mail;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Facades\Queue;
use Tests\TestCase;

class FakeTest extends TestCase
{
    public function test_fakes_only_name_classes(): void
    {
        Event::fake();
        Bus::fake();
        Queue::fake();
        Mail::fake();
        Notification::fake();
        Event::assertDispatched(OrderShipped::class, fn (OrderShipped $event) => true);
        Bus::assertDispatched(ShipOrder::class);
        Queue::assertPushed(ShipOrder::class);
        Mail::assertSent(ShipmentMail::class);
        Notification::assertSentTo(new \stdClass(), Shipped::class);
    }
}
