<?php

namespace Illuminate\Mail;

use Illuminate\Contracts\Mail\Mailable as MailableContract;

class Mailable implements MailableContract
{
    public function send($mailer)
    {
        return null;
    }

    public function queue($queue)
    {
        return null;
    }
}
