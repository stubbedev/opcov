<?php

namespace App\Mail;

use App\Models\Post;
use Illuminate\Mail\Mailable;
use Illuminate\Mail\Mailables\Content;

class Welcome extends Mailable
{
    public function __construct(private Post $post)
    {
    }

    public function content(): Content
    {
        return new Content(view: 'emails.welcome', with: ['post' => $this->post]);
    }
}
