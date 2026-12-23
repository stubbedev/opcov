<?php

namespace App\Notices;

use App\Mail\CancelledMail;

final class Cancellation implements UrgentNotice
{
    public function mailClass(): string
    {
        return CancelledMail::class;
    }
}
