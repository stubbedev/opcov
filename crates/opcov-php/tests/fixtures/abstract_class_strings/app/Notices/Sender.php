<?php

namespace App\Notices;

final class Sender
{
    public function send(Notice $notice, int $id): object
    {
        $mailClass = $notice->mailClass();
        return new $mailClass($id);
    }
}
