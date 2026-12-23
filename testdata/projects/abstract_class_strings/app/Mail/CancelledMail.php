<?php

namespace App\Mail;

final class CancelledMail
{
    public function __construct(public int $id)
    {
    }
}
