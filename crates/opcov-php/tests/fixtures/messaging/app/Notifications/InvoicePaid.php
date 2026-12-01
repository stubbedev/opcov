<?php

namespace App\Notifications;

use Illuminate\Notifications\Notification;

class InvoicePaid extends Notification
{
    public function via($notifiable)
    {
        return ['mail', 'slack'];
    }

    public function toMail($notifiable)
    {
        return null;
    }

    public function toArray($notifiable)
    {
        return [];
    }

    public function toSlack($notifiable)
    {
        return null;
    }

    public function shouldSend($notifiable, string $channel)
    {
        return true;
    }

    protected function toInternal($notifiable)
    {
        return null;
    }

    public function total()
    {
        return 0;
    }

    public function topic()
    {
        return '';
    }
}
