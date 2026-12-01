<?php

namespace App\Opaque;

abstract class SendOpaque
{
    abstract public function mailClass(): string;

    public function send(int $id): object
    {
        $mailClass = $this->mailClass();
        return new $mailClass($id);
    }
}
