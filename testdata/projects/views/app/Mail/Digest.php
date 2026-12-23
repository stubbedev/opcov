<?php

namespace App\Mail;

use App\Models\Post;
use Illuminate\Mail\Mailable;

class Digest extends Mailable
{
    public function __construct(public Post $post)
    {
    }

    public function build()
    {
        return $this->view('emails.digest');
    }
}
