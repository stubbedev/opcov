<?php

namespace App\Receipts;

use App\Mail\DeclinedMail;

final class SendDeclinedReceipt extends SendReceipt
{
    public function mailClass(): string
    {
        return DeclinedMail::class;
    }
}
