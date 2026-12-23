<?php

namespace App\Mail;

final class DeclinedMail
{
    public function __construct(public int $id)
    {
    }
}
