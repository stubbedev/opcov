<?php

namespace App\Receipts;

abstract class SendReceipt
{
    abstract public function mailClass(): string;

    public function send(int $id): object
    {
        $mailClass = $this->mailClass();
        return $mailClass::create($id);
    }
}
