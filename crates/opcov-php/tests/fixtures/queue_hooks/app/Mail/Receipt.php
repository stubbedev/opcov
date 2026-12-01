<?php

namespace App\Mail;

use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Mail\Mailable;

class Receipt extends Mailable implements ShouldQueue
{
    public function displayName(): string
    {
        return 'receipt';
    }

    public function tries(): int
    {
        return 1;
    }

    public function queue(): string
    {
        return 'mail';
    }
}
