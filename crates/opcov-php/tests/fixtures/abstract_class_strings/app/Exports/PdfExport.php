<?php

namespace App\Exports;

use App\Mail\PdfMail;

final class PdfExport extends Export
{
    public function mailClass(): string
    {
        return PdfMail::class;
    }
}
