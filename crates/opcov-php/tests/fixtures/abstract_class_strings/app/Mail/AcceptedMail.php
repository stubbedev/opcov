<?php

namespace App\Mail;

final class AcceptedMail
{
    public function __construct(public int $id)
    {
    }
}
