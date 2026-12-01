<?php

namespace Illuminate\Contracts\Mail;

interface Mailable
{
    public function send($mailer);

    public function queue($queue);
}
