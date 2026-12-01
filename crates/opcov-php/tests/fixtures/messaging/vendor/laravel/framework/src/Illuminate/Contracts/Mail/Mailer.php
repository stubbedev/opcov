<?php

namespace Illuminate\Contracts\Mail;

interface Mailer
{
    public function to($users);

    public function send($view, array $data = [], $callback = null);
}
