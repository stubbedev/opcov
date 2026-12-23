<?php

namespace App\Notices;

use App\Mail\ReminderMail;

trait RemindsByMail
{
    public function mailClass(): string
    {
        return ReminderMail::class;
    }
}
