<?php

namespace App\Receipts;

abstract class SendReceipt
{
    abstract public function mailClass(): string;

    public function send(int $id): object
    {
        $mailClass = $this->mailClass();
        return new $mailClass($id);
    }
}
