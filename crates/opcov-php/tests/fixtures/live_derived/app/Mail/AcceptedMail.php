<?php

namespace App\Mail;

final class AcceptedMail
{
    public static function create(int $id): self
    {
        return new self();
    }
}
