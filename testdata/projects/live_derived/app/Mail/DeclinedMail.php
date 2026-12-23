<?php

namespace App\Mail;

final class DeclinedMail
{
    public static function create(int $id): self
    {
        return new self();
    }
}
