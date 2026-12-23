<?php

namespace Illuminate\Mail;

use Illuminate\Contracts\Mail\Mailable as MailableContract;

class PendingMail
{
    public function to($users)
    {
        return $this;
    }

    public function send(MailableContract $mailable)
    {
        return null;
    }
}
