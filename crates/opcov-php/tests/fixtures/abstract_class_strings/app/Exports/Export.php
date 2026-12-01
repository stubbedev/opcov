<?php

namespace App\Exports;

use App\Mail\DefaultMail;

abstract class Export
{
    public function mailClass(): string
    {
        return DefaultMail::class;
    }

    public function send(int $id): object
    {
        $mailClass = $this->mailClass();
        return new $mailClass($id);
    }
}
