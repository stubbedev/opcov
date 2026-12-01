<?php

namespace App\Notifications;

use App\Models\Post;
use Illuminate\Notifications\Messages\MailMessage;

class Published
{
    public function __construct(private Post $post)
    {
    }

    public function toMail(mixed $notifiable): MailMessage
    {
        return (new MailMessage())->markdown('emails.published', ['post' => $this->post]);
    }
}
