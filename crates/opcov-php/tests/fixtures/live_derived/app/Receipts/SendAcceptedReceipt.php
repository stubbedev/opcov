<?php

namespace App\Receipts;

use App\Mail\AcceptedMail;

final class SendAcceptedReceipt extends SendReceipt
{
    public function mailClass(): string
    {
        return AcceptedMail::class;
    }
}
