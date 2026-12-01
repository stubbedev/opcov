<?php

namespace App\Mail;

final class ReminderMail
{
    public function __construct(public int $id)
    {
    }
}
