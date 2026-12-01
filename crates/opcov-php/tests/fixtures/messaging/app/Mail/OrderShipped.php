<?php

namespace App\Mail;

use Illuminate\Mail\Mailable;

class OrderShipped extends Mailable
{
    public function build()
    {
        return $this;
    }

    public function envelope()
    {
        return null;
    }

    protected function content()
    {
        return null;
    }

    private function attachments()
    {
        return [];
    }

    protected function failed($exception)
    {
    }

    public function backoff()
    {
        return 5;
    }

    public function summary()
    {
        return '';
    }
}
