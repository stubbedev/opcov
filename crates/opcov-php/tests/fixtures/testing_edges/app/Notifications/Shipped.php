<?php

namespace App\Notifications;

class Shipped
{
    public function via(object $notifiable): array
    {
        return ['mail'];
    }

    public function toMail(object $notifiable): void
    {
    }
}
