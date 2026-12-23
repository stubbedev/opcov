<?php

namespace App\Opaque;

use App\Mail\DeclinedMail;

final class SendKnown extends SendOpaque
{
    public function mailClass(): string
    {
        return DeclinedMail::class;
    }
}
