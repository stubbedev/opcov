<?php

namespace App\Uses;

use App\Models\Subscriber;
use Illuminate\Contracts\Mail\Mailer;
use Illuminate\Support\Facades\Mail;

final class Calls
{
    public function run(Subscriber $subscriber, Mailer $mailer, Mail $facade, $anything): void
    {
        Mail::to($subscriber);
        $mailer->to($subscriber);
        $anything->to($subscriber);
        $anything::to($subscriber);
        $facade->to($subscriber);
    }
}
